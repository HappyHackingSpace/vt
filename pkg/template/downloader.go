package template

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/rs/zerolog/log"
)

// upstreamRef records the remote HEAD of the last update.
const upstreamRef = "refs/vt/upstream"

// previousRef records the commit that an update started from. It exists only while
// the update writes files, so finding it means that the update was interrupted.
//
// shortcut: two updates at the same time are not locked out, and the second one
// can undo the first. Add a lock file when a user runs updates in parallel.
const previousRef = "refs/vt/previous"

// installedRef records the last commit of the clone that came from its origin.
// When HEAD is still there, the clone has no local commit, also after the history
// of the origin was rewritten.
const installedRef = "refs/vt/installed"

// syncTimeout ends a download that hangs on a bad network.
const syncTimeout = 10 * time.Minute

// syncTemplatesRepo updates the clone at repoPath, or clones the templates
// repository when repoPath is missing or empty. It never deletes files that vt
// did not create. Its errors hold no credentials.
func syncTemplatesRepo(ctx context.Context, repoPath string) (err error) {
	defer func() {
		if err != nil {
			err = redactedError{err}
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()

	repo, err := git.PlainOpen(repoPath)
	if err == nil {
		return updateTemplatesRepo(ctx, repo, repoPath)
	}
	if _, statErr := os.Lstat(filepath.Join(repoPath, ".git")); statErr == nil {
		return damaged(repoPath, err)
	}

	// On Windows ReadDir says that a file does not exist, and the clone would
	// then replace it.
	if info, err := os.Stat(repoPath); err == nil && !info.IsDir() {
		return fmt.Errorf("%s is not a directory, move it away and run the command again", repoPath)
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
	repo, err := git.PlainCloneContext(ctx, partial, false, &git.CloneOptions{
		URL:   source,
		Depth: 1,
	})
	if err != nil {
		return errors.Join(err, os.RemoveAll(partial))
	}
	head, err := repo.Head()
	if err != nil {
		return err
	}

	// syncTemplatesRepo checked that repoPath is missing or an empty directory,
	// and Remove deletes only an empty directory: a file would go too.
	if err := os.Remove(repoPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(partial, repoPath); err != nil {
		return err
	}
	log.Info().Msgf("downloaded the templates (%s)", shortHash(head.Hash()))
	return nil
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

	if err := undoInterrupted(repo, worktree, repoPath); err != nil {
		return err
	}

	status, err := worktree.Status()
	if err != nil {
		return damaged(repoPath, err)
	}
	modeOnly, err := modeOnlyChanges(repo, repoPath, status)
	if err != nil {
		return damaged(repoPath, err)
	}
	for file, s := range status {
		if s.Worktree != git.Untracked && !modeOnly[file] {
			return fmt.Errorf("uncommitted changes in %s (%s), commit or undo them and run the command again", repoPath, filepath.FromSlash(file))
		}
	}

	// The origin can be a fork, so name the one that is used.
	remote, err := repo.Remote("origin")
	if err != nil {
		return fmt.Errorf("%s has no git remote with the name origin to update from (%w), "+
			"add one, or move the directory away, and run the command again", repoPath, err)
	}
	origin := withoutCredentials(remote.Config().URLs[0])
	log.Info().Msgf("updating %s from %s", repoPath, origin)

	if err := recordInstalled(repo); err != nil {
		return err
	}

	err = remote.FetchContext(ctx, &git.FetchOptions{
		RemoteName: "origin",
		RefSpecs: []config.RefSpec{
			"+refs/heads/*:refs/remotes/origin/*",
			"+HEAD:" + upstreamRef,
		},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return fmt.Errorf("cannot download from %s: %w. The templates on this machine did not change, try again later", origin, err)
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
	if installed, err := repo.Reference(installedRef, false); err == nil && installed.Hash() == head.Hash() {
		contained = true
	}
	if !contained {
		return fmt.Errorf("%s has local commits that are not in its origin, move it away and run the command again", repoPath)
	}

	if err := checkUpdate(repo, repoPath, head.Hash(), upstream.Hash()); err != nil {
		return err
	}

	if unborn {
		// shortcut: an interruption here is not undone, because there is no earlier
		// commit to go back to. Clone again when a user still has such a repository.
		if err := repo.Storer.SetReference(head); err != nil {
			return err
		}
		if err := worktree.Reset(&git.ResetOptions{Mode: git.MergeReset, Commit: upstream.Hash()}); err != nil {
			return err
		}
		log.Info().Msgf("downloaded the templates (%s)", shortHash(upstream.Hash()))
		return nil
	}
	if err := dropExecutableBits(repo, modeOnly); err != nil {
		return err
	}
	if err := moveTo(repo, worktree, repoPath, head.Hash(), upstream.Hash()); err != nil {
		return err
	}

	if head.Hash() == upstream.Hash() {
		log.Info().Msgf("the templates are already up to date (%s)", shortHash(head.Hash()))
	} else {
		log.Info().Msgf("updated the templates from %s to %s", shortHash(head.Hash()), shortHash(upstream.Hash()))
	}
	return nil
}

// recordInstalled sets installedRef when HEAD is a commit of the origin. Call it
// before a fetch, which moves the refs that tell.
func recordInstalled(repo *git.Repository) error {
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil // an interrupted clone
	}
	if err != nil {
		return err
	}
	for _, name := range []plumbing.ReferenceName{
		upstreamRef, plumbing.NewRemoteReferenceName("origin", head.Name().Short()),
	} {
		if known, err := repo.Reference(name, true); err == nil && known.Hash() == head.Hash() {
			return repo.Storer.SetReference(plumbing.NewHashReference(installedRef, head.Hash()))
		}
	}
	return nil
}

// keepsFileModes reports whether the file system keeps the executable bit.
// Windows does not, so there a script that git marks executable looks changed
// right after the clone.
var keepsFileModes = runtime.GOOS != "windows"

// modeOnlyChanges returns the files that differ from HEAD only in the executable
// bit, on a file system that does not keep that bit. go-git compares the mode and
// ignores core.fileMode, so it shows these files as changed. Other content is
// work of the user, also when it is only in the index.
func modeOnlyChanges(repo *git.Repository, repoPath string, status git.Status) (map[string]bool, error) {
	if keepsFileModes {
		return nil, nil
	}
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil // an interrupted clone
	}
	if err != nil {
		return nil, err
	}
	committed, err := commitFiles(repo, head.Hash())
	if err != nil {
		return nil, err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, err
	}

	modeOnly := map[string]bool{}
	for _, entry := range idx.Entries {
		s, changed := status[entry.Name]
		if !changed || s.Worktree == git.Deleted || committed[entry.Name].Mode != filemode.Executable ||
			committed[entry.Name].Hash != entry.Hash {
			continue
		}
		file := filepath.Join(repoPath, filepath.FromSlash(entry.Name))
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		content, err := readEntry(file, info)
		if err != nil {
			return nil, err
		}
		if plumbing.ComputeHash(plumbing.BlobObject, content) == entry.Hash {
			modeOnly[entry.Name] = true
		}
	}
	return modeOnly, nil
}

// dropExecutableBits writes the mode of files to the index as the file system
// sees it. Without this the MergeReset in moveTo stops at them. Call it right
// before moveTo, which writes the index again.
func dropExecutableBits(repo *git.Repository, files map[string]bool) error {
	if len(files) == 0 {
		return nil
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	for _, entry := range idx.Entries {
		if files[entry.Name] {
			entry.Mode = filemode.Regular
		}
	}
	return repo.Storer.SetIndex(idx)
}

// moveTo writes the files of commit next over those of commit previous. When that
// fails it puts previous back.
func moveTo(repo *git.Repository, worktree *git.Worktree, repoPath string, previous, next plumbing.Hash) error {
	if err := repo.Storer.SetReference(plumbing.NewHashReference(previousRef, previous)); err != nil {
		return err
	}
	// HardReset would delete untracked files, such as a template in development.
	if err := worktree.Reset(&git.ResetOptions{Mode: git.MergeReset, Commit: next}); err != nil {
		if undoErr := undo(repo, worktree, repoPath, previous, next); undoErr != nil {
			return fmt.Errorf("cannot write the new templates: %w, and cannot go back to %s: %w", err, shortHash(previous), undoErr)
		}
		return fmt.Errorf("cannot write the new templates, the ones from %s are back: %w", shortHash(previous), err)
	}
	return repo.Storer.RemoveReference(previousRef)
}

// undoInterrupted puts back the files that the last update started from, when
// that update did not finish. It needs no network.
func undoInterrupted(repo *git.Repository, worktree *git.Worktree, repoPath string) error {
	if err := removeEmptyRefs(repoPath); err != nil {
		return err
	}
	marker, err := repo.Reference(previousRef, false)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil
	}
	if err == nil {
		_, err = repo.CommitObject(marker.Hash())
	}
	if err != nil {
		// Without its commit the marker is of no use.
		return repo.Storer.RemoveReference(previousRef)
	}

	upstream, err := repo.Reference(upstreamRef, true)
	if err != nil {
		return damaged(repoPath, err)
	}
	head, err := repo.Head()
	if err == nil && head.Hash() != marker.Hash() && head.Hash() != upstream.Hash() {
		// The user moved the clone to another commit since then.
		return repo.Storer.RemoveReference(previousRef)
	}

	log.Warn().Msgf("the last update did not finish, going back to %s first", shortHash(marker.Hash()))
	return undo(repo, worktree, repoPath, marker.Hash(), upstream.Hash())
}

// removeEmptyRefs deletes the refs that an update was writing when it was
// interrupted. One empty ref makes every later fetch fail, and the next fetch
// writes them again. The branches stay: only the user writes those without a marker.
func removeEmptyRefs(repoPath string) error {
	for _, dir := range []string{"refs/vt", "refs/remotes"} {
		root := filepath.Join(repoPath, ".git", filepath.FromSlash(dir))
		err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
			if entry == nil {
				return nil // there is no such directory, also when .git is a file
			}
			if err != nil || entry.IsDir() {
				return err
			}
			info, err := entry.Info()
			if err != nil || info.Size() > 0 {
				return err
			}
			return os.Remove(file) // #nosec G122 -- the git data of the clone that vt owns
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// undo puts the files of commit previous back after an update to commit next
// stopped at any point. It stops before the first change when a file holds
// something that the update did not write.
func undo(repo *git.Repository, worktree *git.Worktree, repoPath string, previous, next plumbing.Hash) error {
	before, err := commitFiles(repo, previous)
	if err != nil {
		return damaged(repoPath, err)
	}
	after, err := commitFiles(repo, next)
	if err != nil {
		return damaged(repoPath, err)
	}
	changed := map[string]bool{}
	for _, files := range []map[string]object.TreeEntry{before, after} {
		for name := range files {
			if before[name].Hash != after[name].Hash || before[name].Mode != after[name].Mode {
				changed[name] = true
			}
		}
	}
	names := slices.Sorted(maps.Keys(changed))

	file, err := foreignFile(repoPath, names, changed, func(name string, content []byte) (bool, error) {
		// git writes a file from its start, so an interrupted one holds the first part.
		for _, files := range []map[string]object.TreeEntry{before, after} {
			entry, ok := files[name]
			if !ok {
				continue
			}
			full, err := blobContent(repo, entry.Hash)
			if err != nil {
				return false, damaged(repoPath, err)
			}
			if bytes.HasPrefix(full, content) {
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	if file != "" {
		return fmt.Errorf("the last update did not finish, and %s changed since then: "+
			"move it away and run the command again", filepath.Join(repoPath, filepath.FromSlash(file)))
	}

	// The branch and the index can be half written, so do not read them.
	head, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		return err
	}
	branch := plumbing.HEAD
	if head.Type() == plumbing.SymbolicReference {
		branch = head.Target()
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(branch, previous)); err != nil {
		return err
	}
	if err := repo.Storer.SetIndex(&index.Index{Version: 2}); err != nil {
		return err
	}
	if err := worktree.Reset(&git.ResetOptions{Mode: git.MixedReset, Commit: previous}); err != nil {
		return err
	}
	// Without names HardReset would delete every untracked file.
	if len(names) > 0 {
		if err := worktree.Reset(&git.ResetOptions{Mode: git.HardReset, Commit: previous, Files: names}); err != nil {
			return err
		}
	}
	return repo.Storer.RemoveReference(previousRef)
}

func blobContent(repo *git.Repository, hash plumbing.Hash) ([]byte, error) {
	blob, err := repo.BlobObject(hash)
	if err != nil {
		return nil, err
	}
	reader, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(reader)
	return content, errors.Join(err, reader.Close())
}

// shortHash returns the part of a commit hash that people read.
func shortHash(hash plumbing.Hash) string {
	return hash.String()[:7]
}

// checkUpdate returns an error when a move from commit head to commit upstream
// would remove every template or replace a file that is not in the repository.
// Status does not show such a file when .gitignore names it.
func checkUpdate(repo *git.Repository, repoPath string, head, upstream plumbing.Hash) error {
	before, err := commitFiles(repo, head)
	if err != nil {
		return damaged(repoPath, err)
	}
	after, err := commitFiles(repo, upstream)
	if err != nil {
		return damaged(repoPath, err)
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

// damaged explains an error from reading the git data of the clone. vt does not
// repair that data, because it cannot know whether it held a local commit.
func damaged(repoPath string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return err
	}
	return fmt.Errorf("the git data in %s is damaged (%w), move the directory away and run the command again", repoPath, err)
}

// userInfo matches the user part of a URL, which can hold a token.
var userInfo = regexp.MustCompile(`://[^/\s]*@`)

// withoutCredentials removes the user part of every URL in text. The
// git@host:path form stays, because it holds no secret.
func withoutCredentials(text string) string {
	return userInfo.ReplaceAllString(text, "://")
}

// redactedError is an error whose text holds no credentials.
type redactedError struct{ err error }

func (e redactedError) Error() string { return withoutCredentials(e.err.Error()) }
func (e redactedError) Unwrap() error { return e.err }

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
