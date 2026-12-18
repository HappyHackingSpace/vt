package template

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/rs/zerolog/log"
)

// upstreamRef records the remote HEAD of the last update.
const upstreamRef = "refs/vt/upstream"

// syncTimeout ends a download that hangs on a bad network.
const syncTimeout = 10 * time.Minute

// syncTemplatesRepo updates the clone at repoPath, or clones the templates
// repository when repoPath is missing or empty. It never deletes files that vt
// did not create.
func syncTemplatesRepo(ctx context.Context, repoPath string) error {
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()

	repo, err := git.PlainOpen(repoPath)
	if err == nil {
		return updateTemplatesRepo(ctx, repo, repoPath)
	}

	entries, err := os.ReadDir(repoPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s is not a git repository, move it away and run the command again", repoPath)
	}

	return cloneTemplatesRepo(ctx, TemplateRemoteRepository, repoPath)
}

// cloneTemplatesRepo clones source to repoPath, which is missing or empty. It
// clones next to repoPath and moves the result, so that an interrupted clone
// never looks like a complete templates repository.
func cloneTemplatesRepo(ctx context.Context, source, repoPath string) error {
	log.Info().Msgf("cloning %s", source)
	partial := repoPath + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return err
	}
	_, err := git.PlainCloneContext(ctx, partial, false, &git.CloneOptions{
		URL:   source,
		Depth: 1,
	})
	if err != nil {
		return errors.Join(err, os.RemoveAll(partial))
	}

	// Remove deletes only an empty directory.
	if err := os.Remove(repoPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(partial, repoPath)
}

// updateTemplatesRepo moves the clone to the HEAD of its origin. It stops when
// that would drop a local commit, an uncommitted change, an untracked file or
// every template.
//
// It does not use Worktree.Pull, which fails with "object not found" when the
// history of a shallow clone has more than one gap.
func updateTemplatesRepo(ctx context.Context, repo *git.Repository, repoPath string) error {
	worktree, err := repo.Worktree()
	if err != nil {
		return err
	}

	status, err := worktree.Status()
	if err != nil {
		return err
	}
	for file, s := range status {
		if s.Worktree != git.Untracked {
			return fmt.Errorf("uncommitted changes in %s (%s), commit or undo them and run the command again", repoPath, file)
		}
	}

	// The origin can be a fork, so name the one that is used.
	remote, err := repo.Remote("origin")
	if err != nil {
		return err
	}
	log.Info().Msgf("updating %s from %s", repoPath, withoutCredentials(remote.Config().URLs[0]))

	err = remote.FetchContext(ctx, &git.FetchOptions{
		RemoteName: "origin",
		RefSpecs: []config.RefSpec{
			"+refs/heads/*:refs/remotes/origin/*",
			"+HEAD:" + upstreamRef,
		},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return err
	}

	upstream, err := repo.Reference(upstreamRef, true)
	if err != nil {
		return err
	}
	head, err := repo.Head()
	unborn := errors.Is(err, plumbing.ErrReferenceNotFound)
	if unborn {
		// An interrupted clone has no commit yet: start its branch at upstream.
		head, err = repo.Reference(plumbing.HEAD, false)
		if err == nil {
			head = plumbing.NewHashReference(head.Target(), upstream.Hash())
		}
	}
	if err != nil {
		return err
	}

	contained, err := hasAncestor(repo, upstream.Hash(), head.Hash())
	if err != nil {
		return err
	}
	if !contained {
		return fmt.Errorf("%s has local commits that are not in its origin, move it away and run the command again", repoPath)
	}

	if err := checkUpdate(repo, repoPath, head.Hash(), upstream.Hash()); err != nil {
		return err
	}

	if unborn {
		if err := repo.Storer.SetReference(head); err != nil {
			return err
		}
	}
	// HardReset would delete untracked files, such as a template in development.
	return worktree.Reset(&git.ResetOptions{Mode: git.MergeReset, Commit: upstream.Hash()})
}

// checkUpdate returns an error when a move from commit head to commit upstream
// would remove every template or replace a file that is not in the repository.
// Status does not show such a file when .gitignore names it.
func checkUpdate(repo *git.Repository, repoPath string, head, upstream plumbing.Hash) error {
	before, err := commitFiles(repo, head)
	if err != nil {
		return err
	}
	after, err := commitFiles(repo, upstream)
	if err != nil {
		return err
	}
	if hasTemplate(before) && !hasTemplate(after) {
		return fmt.Errorf("the newest version has no template, so the templates in %s stay as they are", repoPath)
	}

	index, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	tracked := make(map[string]bool, len(index.Entries))
	for _, entry := range index.Entries {
		tracked[entry.Name] = true
	}
	added := slices.DeleteFunc(slices.Sorted(maps.Keys(after)), func(name string) bool { return tracked[name] })

	file, err := foreignFile(repoPath, added, tracked, func(name string, content []byte) (bool, error) {
		hash := plumbing.ComputeHash(plumbing.BlobObject, content)
		return hash == after[name].Hash || hash == before[name].Hash, nil
	})
	if err != nil {
		return err
	}
	if file != "" {
		return fmt.Errorf("%s is not part of the templates repository and the update would replace it, "+
			"move it away and run the command again", filepath.Join(repoPath, filepath.FromSlash(file)))
	}
	return nil
}

// commitFiles returns the files of a commit by path.
func commitFiles(repo *git.Repository, hash plumbing.Hash) (map[string]object.TreeEntry, error) {
	commit, err := repo.CommitObject(hash)
	if err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}

	files := map[string]object.TreeEntry{}
	walker := object.NewTreeWalker(tree, true, nil)
	defer walker.Close()
	for {
		name, entry, err := walker.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if entry.Mode != filemode.Dir && entry.Mode != filemode.Submodule {
			files[name] = entry
		}
	}
}

func hasTemplate(files map[string]object.TreeEntry) bool {
	for name := range files {
		if path.Base(name) == "index.yaml" {
			return true
		}
	}
	return false
}

// foreignFile returns the first file that is in the way of names and that vt did
// not write, or "". A name is free when nothing is there, when only files of ours
// are there, or when written accepts the content that is there.
func foreignFile(
	root string, names []string, ours map[string]bool, written func(name string, content []byte) (bool, error),
) (string, error) {
	for _, name := range names {
		at, info, err := occupant(root, name)
		switch {
		case err != nil:
			return "", err
		case info == nil:
			continue
		case info.IsDir():
			file, err := foreignFileBelow(root, at, ours)
			if file != "" || err != nil {
				return file, err
			}
			continue
		case at != name: // a file where name needs a directory
			if !ours[at] {
				return at, nil
			}
			continue
		}

		content, err := readEntry(filepath.Join(root, filepath.FromSlash(at)), info)
		if err != nil {
			return "", err
		}
		if ok, err := written(name, content); err != nil || !ok {
			return name, err
		}
	}
	return "", nil
}

// occupant returns what exists at name, or the parent of name that is not a
// directory. The info is nil when name is free.
func occupant(root, name string) (string, fs.FileInfo, error) {
	for end, char := range name + "/" {
		if char != '/' {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name[:end])))
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, nil
		}
		if err != nil || end == len(name) || !info.IsDir() {
			return name[:end], info, err
		}
	}
	return "", nil, nil
}

// foreignFileBelow returns a file below the directory dir that is not one of
// ours, or "". An empty directory is not from git, so it is foreign too.
func foreignFileBelow(root, dir string, ours map[string]bool) (string, error) {
	foreign, empty := "", true
	err := fs.WalkDir(os.DirFS(root), dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		empty = false
		if !ours[name] {
			foreign = name
			return fs.SkipAll
		}
		return nil
	})
	if empty {
		foreign = dir
	}
	return foreign, err
}

// readEntry returns what git stores for a file: its content, or the target of a
// symbolic link.
func readEntry(file string, info fs.FileInfo) ([]byte, error) {
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(file)
		return []byte(target), err
	}
	return os.ReadFile(file) // #nosec G304 -- a path in the templates repository
}

// withoutCredentials removes the user part of a URL, which can hold a token.
func withoutCredentials(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address // the git@host:path form, which holds no secret
	}
	u.User = nil
	return u.String()
}

// hasAncestor reports whether ancestor is commit or one of its ancestors. A
// shallow clone lacks old commits, so a missing commit ends that line of history.
func hasAncestor(repo *git.Repository, commit, ancestor plumbing.Hash) (bool, error) {
	seen := map[plumbing.Hash]bool{commit: true}
	for queue := []plumbing.Hash{commit}; len(queue) > 0; queue = queue[1:] {
		if queue[0] == ancestor {
			return true, nil
		}
		c, err := object.GetCommit(repo.Storer, queue[0])
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, parent := range c.ParentHashes {
			if !seen[parent] {
				seen[parent] = true
				queue = append(queue, parent)
			}
		}
	}
	return false, nil
}
