package template

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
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
// that would drop a local commit or an uncommitted change.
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
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		// An interrupted clone has no commit yet: start its branch at upstream.
		head, err = repo.Reference(plumbing.HEAD, false)
		if err != nil {
			return err
		}
		head = plumbing.NewHashReference(head.Target(), upstream.Hash())
		err = repo.Storer.SetReference(head)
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

	// HardReset would delete untracked files, such as a template in development.
	return worktree.Reset(&git.ResetOptions{Mode: git.MergeReset, Commit: upstream.Hash()})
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
