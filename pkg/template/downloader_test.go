package template

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSyncTemplatesKeepsForeignFiles checks that an update never deletes a
// directory that vt did not clone.
func TestSyncTemplatesKeepsForeignFiles(t *testing.T) {
	// Without the check the update would clone: fail fast, stay off the network.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	repo := t.TempDir()
	file := filepath.Join(repo, "notes.txt")
	assert.NoError(t, os.WriteFile(file, []byte("mine"), 0600))

	assert.ErrorContains(t, SyncTemplates(t.Context(), repo), "not a git repository")
	assert.FileExists(t, file)
}

// commitFile writes a file in the repository at dir and commits it on top of
// parents, or on top of HEAD without parents.
func commitFile(t *testing.T, dir, name, content string, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	require.NoError(t, err)
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0600))
	_, err = worktree.Add(name)
	require.NoError(t, err)
	hash, err := worktree.Commit(name, &git.CommitOptions{
		Author:  &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()},
		Parents: parents,
	})
	require.NoError(t, err)
	return hash
}

// cloneBehind returns a shallow clone, as vt makes it, of an upstream that then
// merged a branch older than the clone. The history of the clone has a gap there.
func cloneBehind(t *testing.T) (clone string, upstreamHead plumbing.Hash) {
	t.Helper()
	upstream := t.TempDir()
	_, err := git.PlainInit(upstream, false)
	require.NoError(t, err)
	old := commitFile(t, upstream, "a", "1")
	commitFile(t, upstream, "b", "1")
	head := commitFile(t, upstream, "c", "1")

	clone = filepath.Join(t.TempDir(), "vt-templates")
	_, err = git.PlainClone(clone, false, &git.CloneOptions{URL: upstream, Depth: 1})
	require.NoError(t, err)

	side := commitFile(t, upstream, "side", "1", old)
	return clone, commitFile(t, upstream, "a", "2", side, head)
}

func TestSyncTemplatesUpdatesShallowClone(t *testing.T) {
	clone, want := cloneBehind(t)
	assert.NoError(t, os.WriteFile(filepath.Join(clone, "untracked"), nil, 0600))

	for range 2 { // the second update has nothing to do
		require.NoError(t, SyncTemplates(t.Context(), clone))

		repo, err := git.PlainOpen(clone)
		require.NoError(t, err)
		head, err := repo.Head()
		require.NoError(t, err)
		assert.Equal(t, want, head.Hash())
		content, err := os.ReadFile(filepath.Join(clone, "a")) // #nosec G304 -- test file
		require.NoError(t, err)
		assert.Equal(t, "2", string(content))
		assert.FileExists(t, filepath.Join(clone, "side"))
		assert.FileExists(t, filepath.Join(clone, "untracked"))
	}
}

// TestSyncTemplatesKeepsLocalWork checks that an update stops instead of
// dropping a commit or an edit that exists only in the local clone.
func TestSyncTemplatesKeepsLocalWork(t *testing.T) {
	t.Run("commit", func(t *testing.T) {
		clone, _ := cloneBehind(t)
		local := commitFile(t, clone, "mine", "1")
		assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "local commits")

		repo, err := git.PlainOpen(clone)
		require.NoError(t, err)
		head, err := repo.Head()
		require.NoError(t, err)
		assert.Equal(t, local, head.Hash())
	})

	for _, staged := range []bool{false, true} {
		t.Run(map[bool]string{false: "edit", true: "staged edit"}[staged], func(t *testing.T) {
			clone, _ := cloneBehind(t)
			file := filepath.Join(clone, "a")
			require.NoError(t, os.WriteFile(file, []byte("mine"), 0600))
			if staged {
				repo, err := git.PlainOpen(clone)
				require.NoError(t, err)
				worktree, err := repo.Worktree()
				require.NoError(t, err)
				_, err = worktree.Add("a")
				require.NoError(t, err)
			}

			assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "uncommitted changes")
			content, err := os.ReadFile(file) // #nosec G304 -- test file
			require.NoError(t, err)
			assert.Equal(t, "mine", string(content))
		})
	}
}

// TestSyncTemplatesCompletesInterruptedClone covers a repository without any
// commit, which an interrupted clone of an older vt left behind.
func TestSyncTemplatesCompletesInterruptedClone(t *testing.T) {
	upstream := t.TempDir()
	_, err := git.PlainInit(upstream, false)
	require.NoError(t, err)
	want := commitFile(t, upstream, "a", "1")

	clone := t.TempDir()
	repo, err := git.PlainInit(clone, false)
	require.NoError(t, err)
	_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{upstream}})
	require.NoError(t, err)

	require.NoError(t, SyncTemplates(t.Context(), clone))
	head, err := repo.Head()
	require.NoError(t, err)
	assert.Equal(t, want, head.Hash())
	assert.FileExists(t, filepath.Join(clone, "a"))
}

func TestWithoutCredentials(t *testing.T) {
	const address = "https://example.com/a/b"
	withUser := &url.URL{Scheme: "https", Host: "example.com", Path: "/a/b", User: url.UserPassword("user", "value")}
	assert.Equal(t, address, withoutCredentials(withUser.String()))

	for _, unchanged := range []string{address, "git@example.com:a/b.git", "/srv/templates"} {
		assert.Equal(t, unchanged, withoutCredentials(unchanged))
	}
}

// TestSyncTemplatesStopsWhenInterrupted checks that Ctrl-C reaches the download:
// vt catches the signal, so a download that ignores it could not be stopped.
func TestSyncTemplatesStopsWhenInterrupted(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0") // accepts and never answers
	require.NoError(t, err)
	defer listener.Close() //nolint:errcheck

	clone := t.TempDir()
	repo, err := git.PlainInit(clone, false)
	require.NoError(t, err)
	_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{"http://" + listener.Addr().String() + "/x"}})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	assert.ErrorIs(t, SyncTemplates(ctx, clone), context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 10*time.Second)
}

// TestCloneTemplatesRepo covers the first run of vt on a machine.
func TestCloneTemplatesRepo(t *testing.T) {
	upstream := t.TempDir()
	_, err := git.PlainInit(upstream, false)
	require.NoError(t, err)
	commitFile(t, upstream, "a", "1")

	home := t.TempDir()
	clone := filepath.Join(home, "templates")
	require.NoError(t, os.Mkdir(clone, 0o750))
	// An interrupted clone left this behind.
	require.NoError(t, os.MkdirAll(filepath.Join(clone+".partial", ".git"), 0o750))

	require.NoError(t, cloneTemplatesRepo(t.Context(), upstream, clone))
	assert.FileExists(t, filepath.Join(clone, "a"))
	assert.NoDirExists(t, clone+".partial")

	failed := filepath.Join(home, "failed")
	assert.Error(t, cloneTemplatesRepo(t.Context(), filepath.Join(home, "no-upstream"), failed))
	assert.NoDirExists(t, failed)
	assert.NoDirExists(t, failed+".partial")
}
