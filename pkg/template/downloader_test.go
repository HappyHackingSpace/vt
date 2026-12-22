package template

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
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

	// The text of an error, and a token that net/url cannot parse.
	assert.Equal(t, `Get "https://example.com/x": refused`, withoutCredentials(`Get "https://value@example.com/x": refused`))
	assert.Equal(t, address, withoutCredentials("https://us%er:va@lue@example.com/a/b"))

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

// labFiles returns the files of a small template.
func labFiles(id, name string) map[string]string {
	return map[string]string{
		"labs/" + id + "/index.yaml":          "id: " + id + "\ninfo: {name: " + name + "}\n",
		"labs/" + id + "/docker-compose.yaml": "services: {}\n",
	}
}

// merge returns the files of all sets. A later set wins.
func merge(sets ...map[string]string) map[string]string {
	files := map[string]string{}
	for _, set := range sets {
		maps.Copy(files, set)
	}
	return files
}

// publish makes files the whole content of the repository at dir and commits
// it. An empty repository is created first.
func publish(t *testing.T, dir string, files map[string]string) plumbing.Hash {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		repo, err = git.PlainInit(dir, false)
	}
	require.NoError(t, err)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		if entry.Name() != ".git" {
			require.NoError(t, os.RemoveAll(filepath.Join(dir, entry.Name())))
		}
	}
	for name, content := range files {
		writeFile(t, dir, name, content)
	}
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	require.NoError(t, repo.Storer.SetIndex(&index.Index{Version: 2}))
	for name := range files { // also the files that .gitignore names
		_, err = worktree.Add(name)
		require.NoError(t, err)
	}
	hash, err := worktree.Commit("c", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()},
	})
	require.NoError(t, err)
	return hash
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// filesIn returns the content of every file below dir except the git data.
func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	root := os.DirFS(dir)
	require.NoError(t, fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == ".git" {
			return fs.SkipDir
		}
		if entry.IsDir() {
			return nil
		}
		content, err := fs.ReadFile(root, name)
		files[name] = string(content)
		return err
	}))
	return files
}

// cloneOf returns a clone of an upstream that holds before, as vt makes it.
func cloneOf(t *testing.T, before map[string]string) (upstream, clone string) {
	t.Helper()
	upstream = t.TempDir()
	publish(t, upstream, before)
	clone = filepath.Join(t.TempDir(), "vt-templates")
	require.NoError(t, cloneTemplatesRepo(t.Context(), upstream, clone))
	return upstream, clone
}

func headOf(t *testing.T, dir string) plumbing.Hash {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	require.NoError(t, err)
	head, err := repo.Head()
	require.NoError(t, err)
	return head.Hash()
}

// TestSyncTemplatesKeepsUntrackedFiles checks that an update stops before it
// replaces a file that is not in the repository, and that it then changes nothing.
func TestSyncTemplatesKeepsUntrackedFiles(t *testing.T) {
	before := merge(labFiles("vt-a", "A"), map[string]string{".gitignore": "*.env\n", "labs/flat": "1"})
	after := merge(before, labFiles("vt-a", "Changed"), labFiles("vt-new", "New"), map[string]string{"labs/vt-a/my.env": "theirs"})

	for name, tt := range map[string]struct {
		mine  map[string]string // the local files
		after map[string]string
		want  string // the path in the error, or "" when the update works
	}{
		"same path":            {map[string]string{"labs/vt-new/index.yaml": "mine"}, after, "labs/vt-new/index.yaml"},
		"ignored file":         {map[string]string{"labs/vt-a/my.env": "mine"}, after, "labs/vt-a/my.env"},
		"file for a directory": {map[string]string{"labs/vt-new": "mine"}, after, "labs/vt-new"},
		"directory for a file": {map[string]string{"labs/vt-b/x/notes": "mine"}, merge(before, map[string]string{"labs/vt-b": "file"}), "labs/vt-b/x/notes"},
		"same content":         {map[string]string{"labs/vt-new/index.yaml": after["labs/vt-new/index.yaml"]}, after, ""},
		"other path":           {map[string]string{"labs/mine/index.yaml": "mine", "labs/vt-new/notes": "mine"}, after, ""},
	} {
		t.Run(name, func(t *testing.T) {
			upstream, clone := cloneOf(t, before)
			publish(t, upstream, tt.after)
			for file, content := range tt.mine {
				writeFile(t, clone, file, content)
			}
			files, head := filesIn(t, clone), headOf(t, clone)

			for range 2 { // the second update gives the same answer
				err := SyncTemplates(t.Context(), clone)
				if tt.want == "" {
					require.NoError(t, err)
					assert.Equal(t, merge(tt.after, tt.mine), filesIn(t, clone))
					continue
				}
				assert.ErrorContains(t, err, filepath.Join(clone, filepath.FromSlash(tt.want))+" is not part of")
				assert.Equal(t, files, filesIn(t, clone))
				assert.Equal(t, head, headOf(t, clone))
			}
		})
	}
}

// TestSyncTemplatesReplacesItsOwnPaths checks that a directory and a file can
// take the place of each other when both are from the repository.
func TestSyncTemplatesReplacesItsOwnPaths(t *testing.T) {
	asFile := merge(labFiles("vt-a", "A"), map[string]string{"labs/x": "file"})
	asDirectory := merge(labFiles("vt-a", "A"), map[string]string{"labs/x/y/z": "deep", "labs/x/w": "flat"})
	upstream, clone := cloneOf(t, asFile)
	for _, files := range []map[string]string{asDirectory, asFile} {
		publish(t, upstream, files)
		require.NoError(t, SyncTemplates(t.Context(), clone))
		assert.Equal(t, files, filesIn(t, clone))
	}
}

// TestSyncTemplatesKeepsFilesWithoutIndex covers a clone whose index is gone:
// git then calls every file untracked, and an edit does not show as a change.
func TestSyncTemplatesKeepsFilesWithoutIndex(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "no edit", true: "edit"}[edited], func(t *testing.T) {
			upstream, clone := cloneOf(t, merge(labFiles("vt-a", "A"), labFiles("vt-b", "B")))
			after := merge(labFiles("vt-a", "Changed"), labFiles("vt-b", "B"))
			publish(t, upstream, after)
			require.NoError(t, os.Remove(filepath.Join(clone, ".git", "index")))
			if !edited {
				require.NoError(t, SyncTemplates(t.Context(), clone))
				assert.Equal(t, after, filesIn(t, clone))
				return
			}
			writeFile(t, clone, "labs/vt-b/index.yaml", "mine")
			files := filesIn(t, clone)
			assert.Error(t, SyncTemplates(t.Context(), clone))
			assert.Equal(t, files, filesIn(t, clone))
		})
	}
}

// TestSyncTemplatesKeepsTemplates checks that an upstream without any template,
// such as a wrong origin, does not remove the templates on this machine.
func TestSyncTemplatesKeepsTemplates(t *testing.T) {
	upstream, clone := cloneOf(t, labFiles("vt-a", "A"))
	publish(t, upstream, map[string]string{"README.md": "moved"})

	assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "has no template")
	assert.Equal(t, labFiles("vt-a", "A"), filesIn(t, clone))
}

// setOrigin changes the address that the clone updates from.
func setOrigin(t *testing.T, clone, address string) {
	t.Helper()
	repo, err := git.PlainOpen(clone)
	require.NoError(t, err)
	cfg, err := repo.Config()
	require.NoError(t, err)
	cfg.Remotes["origin"].URLs = []string{address}
	require.NoError(t, repo.SetConfig(cfg))
}

const noNetwork = "http://127.0.0.1:1/x"

// The versions of the upstream around an interrupted update: files change,
// appear and disappear, and a file and a directory swap places.
var (
	interruptedBefore = merge(labFiles("vt-a", "A"), labFiles("vt-gone", "G"), labFiles("vt-same", "S"),
		map[string]string{"labs/to-dir": "file", "labs/to-file/x/y": "deep"})
	interruptedAfter = merge(labFiles("vt-a", "Changed"), labFiles("vt-new", "N"), labFiles("vt-same", "S"),
		map[string]string{"labs/to-dir/x/y": "deep", "labs/to-file": "file"})
)

// interruptUpdate returns a clone in which an update stopped at a point that stop
// builds. The update had fetched, and had written its marker. The steps after that
// are those of Worktree.Reset: branch, index, then one file after the other.
func interruptUpdate(t *testing.T, stop func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash)) (clone string, previous, next plumbing.Hash) {
	t.Helper()
	upstream, clone := cloneOf(t, interruptedBefore)
	previous = headOf(t, clone)
	next = publish(t, upstream, interruptedAfter)

	repo, err := git.PlainOpen(clone)
	require.NoError(t, err)
	require.NoError(t, repo.Fetch(&git.FetchOptions{RefSpecs: []config.RefSpec{"+HEAD:" + upstreamRef}}))
	require.NoError(t, repo.Storer.SetReference(plumbing.NewHashReference(previousRef, previous)))
	writeFile(t, clone, "labs/mine/notes", "mine")
	stop(t, clone, repo, next)
	return clone, previous, next
}

// moveBranch is the first step of Worktree.Reset.
func moveBranch(t *testing.T, repo *git.Repository, next plumbing.Hash) {
	t.Helper()
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	require.NoError(t, worktree.Reset(&git.ResetOptions{Mode: git.SoftReset, Commit: next}))
}

// moveIndex is the first and the second step of Worktree.Reset.
func moveIndex(t *testing.T, repo *git.Repository, next plumbing.Hash) {
	t.Helper()
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	require.NoError(t, worktree.Reset(&git.ResetOptions{Mode: git.MixedReset, Commit: next}))
}

func TestSyncTemplatesUndoesInterruptedUpdate(t *testing.T) {
	truncate := func(t *testing.T, size int64, parts ...string) {
		t.Helper()
		require.NoError(t, os.Truncate(filepath.Join(parts...), size))
	}
	remove := func(t *testing.T, parts ...string) {
		t.Helper()
		require.NoError(t, os.RemoveAll(filepath.Join(parts...)))
	}

	for name, stop := range map[string]func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash){
		"marker half written": func(t *testing.T, clone string, _ *git.Repository, _ plumbing.Hash) {
			truncate(t, 0, clone, ".git", "refs", "vt", "previous")
		},
		"fetched refs half written": func(t *testing.T, clone string, _ *git.Repository, _ plumbing.Hash) {
			remove(t, clone, ".git", "refs", "vt", "previous")
			truncate(t, 0, clone, ".git", "refs", "vt", "upstream")
			truncate(t, 0, clone, ".git", "refs", "remotes", "origin", "master")
		},
		"marker written": func(*testing.T, string, *git.Repository, plumbing.Hash) {},
		"branch half written": func(t *testing.T, clone string, _ *git.Repository, _ plumbing.Hash) {
			truncate(t, 0, clone, ".git", "refs", "heads", "master")
		},
		"branch moved": func(t *testing.T, _ string, repo *git.Repository, next plumbing.Hash) {
			moveBranch(t, repo, next)
		},
		"index half written": func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
			truncate(t, 100, clone, ".git", "index")
		},
		"index empty": func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
			truncate(t, 0, clone, ".git", "index")
		},
		"index moved": func(t *testing.T, _ string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
		},
		"some files written": func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
			writeFile(t, clone, "labs/vt-a/index.yaml", interruptedAfter["labs/vt-a/index.yaml"])
			writeFile(t, clone, "labs/vt-new/index.yaml", interruptedAfter["labs/vt-new/index.yaml"])
			remove(t, clone, "labs", "vt-gone", "index.yaml")
		},
		"file half written": func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
			writeFile(t, clone, "labs/vt-a/index.yaml", interruptedAfter["labs/vt-a/index.yaml"][:24])
			writeFile(t, clone, "labs/vt-new/index.yaml", "")
		},
		"file removed": func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
			remove(t, clone, "labs", "vt-a", "index.yaml")
		},
		"file and directory swapped": func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			moveIndex(t, repo, next)
			remove(t, clone, "labs", "to-dir")
			writeFile(t, clone, "labs/to-dir/x/y", "deep")
			remove(t, clone, "labs", "to-file")
			writeFile(t, clone, "labs/to-file", "file")
		},
		"marker left": func(t *testing.T, _ string, repo *git.Repository, next plumbing.Hash) {
			worktree, err := repo.Worktree()
			require.NoError(t, err)
			require.NoError(t, worktree.Reset(&git.ResetOptions{Mode: git.MergeReset, Commit: next}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			mine := map[string]string{"labs/mine/notes": "mine"}

			clone, _, next := interruptUpdate(t, stop)
			require.NoError(t, SyncTemplates(t.Context(), clone))
			assert.Equal(t, merge(interruptedAfter, mine), filesIn(t, clone))
			assert.Equal(t, next, headOf(t, clone))
			require.NoError(t, SyncTemplates(t.Context(), clone), "the update after that")

			clone, previous, _ := interruptUpdate(t, stop)
			setOrigin(t, clone, noNetwork)
			assert.Error(t, SyncTemplates(t.Context(), clone))
			assert.Equal(t, merge(interruptedBefore, mine), filesIn(t, clone), "without network")
			assert.Equal(t, previous, headOf(t, clone), "without network")
		})
	}
}

// TestSyncTemplatesKeepsUntrackedFilesWithoutChanges covers an interrupted update
// between two commits with the same files: a hard reset of no files deletes every
// untracked file.
func TestSyncTemplatesKeepsUntrackedFilesWithoutChanges(t *testing.T) {
	_, clone := cloneOf(t, labFiles("vt-a", "A"))
	repo, err := git.PlainOpen(clone)
	require.NoError(t, err)
	for _, name := range []plumbing.ReferenceName{previousRef, upstreamRef} {
		require.NoError(t, repo.Storer.SetReference(plumbing.NewHashReference(name, headOf(t, clone))))
	}
	writeFile(t, clone, "notes", "mine")

	require.NoError(t, SyncTemplates(t.Context(), clone))
	assert.FileExists(t, filepath.Join(clone, "notes"))
}

// TestSyncTemplatesKeepsWorkAfterInterruptedUpdate checks that the undo leaves
// a file alone that the user wrote after the interruption.
func TestSyncTemplatesKeepsWorkAfterInterruptedUpdate(t *testing.T) {
	for name, file := range map[string]string{
		"changed file": "labs/vt-a/index.yaml",
		"new file":     "labs/vt-new/index.yaml",
		"other file":   "labs/vt-same/index.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			clone, _, _ := interruptUpdate(t, func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
				moveIndex(t, repo, next)
				writeFile(t, clone, file, "mine")
			})
			files := filesIn(t, clone)
			for range 2 {
				assert.ErrorContains(t, SyncTemplates(t.Context(), clone), filepath.FromSlash(file))
				assert.Equal(t, files, filesIn(t, clone))
			}
		})
	}

	t.Run("commit", func(t *testing.T) {
		var local plumbing.Hash
		clone, _, _ := interruptUpdate(t, func(t *testing.T, clone string, repo *git.Repository, next plumbing.Hash) {
			worktree, err := repo.Worktree()
			require.NoError(t, err)
			require.NoError(t, worktree.Reset(&git.ResetOptions{Mode: git.MergeReset, Commit: next}))
			local = commitFile(t, clone, "mine", "1")
		})
		assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "local commits")
		assert.Equal(t, local, headOf(t, clone))
	})
}

// TestSyncTemplatesWithSeparateGitDirectory covers a clone whose .git is a file
// that names another directory.
func TestSyncTemplatesWithSeparateGitDirectory(t *testing.T) {
	upstream, clone := cloneOf(t, labFiles("vt-a", "A"))
	want := publish(t, upstream, labFiles("vt-a", "Changed"))
	gitDir := filepath.Join(t.TempDir(), "git")
	require.NoError(t, os.Rename(filepath.Join(clone, ".git"), gitDir))
	require.NoError(t, os.WriteFile(filepath.Join(clone, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o600))

	require.NoError(t, SyncTemplates(t.Context(), clone))
	assert.Equal(t, want, headOf(t, clone))
}

// TestSyncTemplatesUndoesFailedUpdate covers an update that cannot write one of
// its files, as on a full disk.
func TestSyncTemplatesUndoesFailedUpdate(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory that this user cannot write")
	}
	before := merge(labFiles("vt-a", "A"), labFiles("vt-b", "B"))
	after := merge(labFiles("vt-a", "Changed"), labFiles("vt-b", "Changed"))
	upstream, clone := cloneOf(t, before)
	head := headOf(t, clone)
	publish(t, upstream, after)

	locked := filepath.Join(clone, "labs", "vt-b")
	require.NoError(t, os.Chmod(locked, 0o500))                      // #nosec G302 -- a directory
	t.Cleanup(func() { assert.NoError(t, os.Chmod(locked, 0o700)) }) // #nosec G302 -- a directory
	assert.ErrorIs(t, SyncTemplates(t.Context(), clone), fs.ErrPermission)
	assert.Equal(t, before, filesIn(t, clone))
	assert.Equal(t, head, headOf(t, clone))

	require.NoError(t, os.Chmod(locked, 0o700)) // #nosec G302 -- a directory
	require.NoError(t, SyncTemplates(t.Context(), clone))
	assert.Equal(t, after, filesIn(t, clone))
}

// captureLog returns what run logs.
func captureLog(t *testing.T, run func()) string {
	t.Helper()
	var out bytes.Buffer
	original := log.Logger
	t.Cleanup(func() { log.Logger = original })
	log.Logger = zerolog.New(&out)
	run()
	log.Logger = original
	return out.String()
}

func TestSyncTemplatesWithoutNetwork(t *testing.T) {
	_, clone := cloneOf(t, labFiles("vt-a", "A"))
	// The addresses are built from parts, so that a secret scanner does not read them as real.
	const token = "FAKETOKEN"
	for _, origin := range []string{noNetwork, "http://" + token + "@127.0.0.1:1/x", "http://user:" + token + "@127.0.0.1:1/x"} {
		setOrigin(t, clone, origin)
		var err error
		logged := captureLog(t, func() { err = SyncTemplates(t.Context(), clone) })
		assert.ErrorContains(t, err, "cannot download from "+noNetwork)
		assert.ErrorContains(t, err, "did not change")
		assert.NotContains(t, err.Error()+logged, token)
		assert.Equal(t, labFiles("vt-a", "A"), filesIn(t, clone))
	}
}

// TestSyncTemplatesExplainsDamage checks that damaged git data stops the update
// with advice, and that the templates stay.
func TestSyncTemplatesExplainsDamage(t *testing.T) {
	write := func(content string, parts ...string) func(t *testing.T, clone string) {
		return func(t *testing.T, clone string) {
			t.Helper()
			require.NoError(t, os.WriteFile(filepath.Join(clone, ".git", filepath.Join(parts...)), []byte(content), 0o600))
		}
	}
	for name, tt := range map[string]struct {
		damage func(t *testing.T, clone string)
		want   string
	}{
		"HEAD":   {write("", "HEAD"), "is damaged"},
		"config": {write("[broken", "config"), "is damaged"},
		"index":  {write("garbage", "index"), "is damaged"},
		"objects": {func(t *testing.T, clone string) {
			t.Helper()
			require.NoError(t, os.RemoveAll(filepath.Join(clone, ".git", "objects")))
		}, "is damaged"},
		"packs": {func(t *testing.T, clone string) {
			t.Helper()
			packs, err := filepath.Glob(filepath.Join(clone, ".git", "objects", "pack", "*.pack"))
			require.NoError(t, err)
			require.NotEmpty(t, packs)
			for _, pack := range packs {
				require.NoError(t, os.Chmod(pack, 0o600))
				require.NoError(t, os.Truncate(pack, 1))
			}
		}, "is damaged"},
		"no origin": {func(t *testing.T, clone string) {
			t.Helper()
			repo, err := git.PlainOpen(clone)
			require.NoError(t, err)
			require.NoError(t, repo.DeleteRemote("origin"))
		}, "no git remote with the name origin"},
	} {
		t.Run(name, func(t *testing.T) {
			upstream, clone := cloneOf(t, labFiles("vt-a", "A"))
			publish(t, upstream, labFiles("vt-a", "Changed"))
			tt.damage(t, clone)
			err := SyncTemplates(t.Context(), clone)
			assert.ErrorContains(t, err, tt.want)
			assert.ErrorContains(t, err, "away")
			assert.ErrorContains(t, err, "run the command again")
			assert.Equal(t, labFiles("vt-a", "A"), filesIn(t, clone))
		})
	}
}

// rewriteHistory replaces the history of the repository at dir with one commit.
func rewriteHistory(t *testing.T, dir string, files map[string]string) plumbing.Hash {
	t.Helper()
	require.NoError(t, os.RemoveAll(filepath.Join(dir, ".git")))
	return publish(t, dir, files)
}

// TestSyncTemplatesFollowsRewrittenHistory checks that a force push to the origin
// does not look like a local commit.
func TestSyncTemplatesFollowsRewrittenHistory(t *testing.T) {
	upstream, clone := cloneOf(t, labFiles("vt-a", "A"))

	// The update that fetches the new history stops, and the next one still knows.
	want := rewriteHistory(t, upstream, merge(labFiles("vt-a", "Changed"), map[string]string{"labs/vt-a/my.env": "theirs"}))
	writeFile(t, clone, "labs/vt-a/my.env", "mine")
	require.ErrorContains(t, SyncTemplates(t.Context(), clone), "my.env")
	require.NoError(t, os.Remove(filepath.Join(clone, "labs", "vt-a", "my.env")))

	require.NoError(t, SyncTemplates(t.Context(), clone))
	assert.Equal(t, want, headOf(t, clone))

	local := commitFile(t, clone, "mine", "1")
	rewriteHistory(t, upstream, labFiles("vt-a", "Again"))
	assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "local commits")
	assert.Equal(t, local, headOf(t, clone))
}

func TestSyncTemplatesSaysWhatChanged(t *testing.T) {
	upstream, clone := cloneOf(t, labFiles("vt-a", "A"))
	before := headOf(t, clone)
	after := publish(t, upstream, labFiles("vt-a", "Changed"))
	update := func() { require.NoError(t, SyncTemplates(t.Context(), clone)) }

	assert.Contains(t, captureLog(t, update), "from "+before.String()[:7]+" to "+after.String()[:7])
	assert.Contains(t, captureLog(t, update), "already up to date ("+after.String()[:7])
}

// TestSyncTemplatesKeepsFileAtPath checks that an update stops at a file where
// the templates directory should be. On Windows ReadDir says that a file does
// not exist, and the clone replaced it.
func TestSyncTemplatesKeepsFileAtPath(t *testing.T) {
	// Without the check the update would clone: fail fast, stay off the network.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	file := filepath.Join(t.TempDir(), "templates")
	require.NoError(t, os.WriteFile(file, []byte("mine"), 0o600))

	assert.ErrorContains(t, SyncTemplates(t.Context(), file), "not a directory")
	content, err := os.ReadFile(file) // #nosec G304 -- a file of the test
	require.NoError(t, err)
	assert.Equal(t, "mine", string(content))
}

// makeExecutable marks name executable in the index of the repository at dir
// and commits that.
func makeExecutable(t *testing.T, dir, name string) plumbing.Hash {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	require.NoError(t, err)
	idx, err := repo.Storer.Index()
	require.NoError(t, err)
	entry, err := idx.Entry(name)
	require.NoError(t, err)
	entry.Mode = filemode.Executable
	require.NoError(t, repo.Storer.SetIndex(idx))
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	hash, err := worktree.Commit("executable", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()},
	})
	require.NoError(t, err)
	return hash
}

// TestSyncTemplatesIgnoresLostExecutableBit covers a clone on a file system
// that does not keep the executable bit, such as on Windows: a script of the
// repository then differs from the index only in its mode.
func TestSyncTemplatesIgnoresLostExecutableBit(t *testing.T) {
	const script = "labs/vt-a/run.sh"
	before := merge(labFiles("vt-a", "A"), map[string]string{script: "#!/bin/sh\n"})
	after := merge(before, labFiles("vt-a", "Changed"))
	upstream := t.TempDir()
	publish(t, upstream, before)
	makeExecutable(t, upstream, script)
	clone := filepath.Join(t.TempDir(), "vt-templates")
	require.NoError(t, cloneTemplatesRepo(t.Context(), upstream, clone))
	// The bit is lost, as on Windows.
	require.NoError(t, os.Chmod(filepath.Join(clone, filepath.FromSlash(script)), 0o600))
	publish(t, upstream, after)
	want := makeExecutable(t, upstream, script)

	if runtime.GOOS != "windows" {
		// Where the file system keeps the bit, a lost one is a change of the user.
		assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "uncommitted changes")
		assert.Equal(t, before, filesIn(t, clone))
	}

	keeps := keepsFileModes
	keepsFileModes = false
	t.Cleanup(func() { keepsFileModes = keeps })

	require.NoError(t, SyncTemplates(t.Context(), clone))
	assert.Equal(t, want, headOf(t, clone))
	assert.Equal(t, after, filesIn(t, clone))

	// A changed script is still the work of the user.
	writeFile(t, clone, script, "mine")
	assert.ErrorContains(t, SyncTemplates(t.Context(), clone), filepath.FromSlash(script))
	assert.Equal(t, "mine", filesIn(t, clone)[script])
}

// cloneWithoutExecutableBit returns a clone of an upstream that holds files, of
// which script is executable, on a file system that does not keep that bit.
func cloneWithoutExecutableBit(t *testing.T, files map[string]string, script string) (upstream, clone string) {
	t.Helper()
	keeps := keepsFileModes
	keepsFileModes = false
	t.Cleanup(func() { keepsFileModes = keeps })

	upstream = t.TempDir()
	publish(t, upstream, files)
	makeExecutable(t, upstream, script)
	clone = filepath.Join(t.TempDir(), "vt-templates")
	require.NoError(t, cloneTemplatesRepo(t.Context(), upstream, clone))
	require.NoError(t, os.Chmod(filepath.Join(clone, filepath.FromSlash(script)), 0o600))
	return upstream, clone
}

// TestSyncTemplatesRetriesWithoutExecutableBit checks that an update that failed
// or stopped does not make the next one see changes of the user.
func TestSyncTemplatesRetriesWithoutExecutableBit(t *testing.T) {
	const script = "labs/vt-a/run.sh"
	before := merge(labFiles("vt-a", "A"), map[string]string{script: "#!/bin/sh\n"})
	after := merge(before, labFiles("vt-a", "Changed"))
	upstream, clone := cloneWithoutExecutableBit(t, before, script)
	publish(t, upstream, after)
	makeExecutable(t, upstream, script)

	require.NoError(t, os.Rename(upstream, upstream+"-away"))
	assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "cannot download")
	require.NoError(t, os.Rename(upstream+"-away", upstream))

	// The update stopped after it wrote the modes and before it wrote the files.
	repo, err := git.PlainOpen(clone)
	require.NoError(t, err)
	require.NoError(t, dropExecutableBits(repo, map[string]bool{script: true}))

	require.NoError(t, SyncTemplates(t.Context(), clone))
	assert.Equal(t, after, filesIn(t, clone))
}

// TestSyncTemplatesKeepsStagedScript checks that a script that the user changed
// and staged stops the update, although its content is that of the index.
func TestSyncTemplatesKeepsStagedScript(t *testing.T) {
	const script = "labs/vt-a/run.sh"
	files := merge(labFiles("vt-a", "A"), map[string]string{script: "#!/bin/sh\n"})
	upstream, clone := cloneWithoutExecutableBit(t, files, script)
	publish(t, upstream, merge(files, map[string]string{script: "theirs"}))

	writeFile(t, clone, script, "mine")
	repo, err := git.PlainOpen(clone)
	require.NoError(t, err)
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	_, err = worktree.Add(script)
	require.NoError(t, err)
	// git keeps the mode in the index when core.fileMode is false.
	idx, err := repo.Storer.Index()
	require.NoError(t, err)
	entry, err := idx.Entry(script)
	require.NoError(t, err)
	entry.Mode = filemode.Executable
	require.NoError(t, repo.Storer.SetIndex(idx))

	assert.ErrorContains(t, SyncTemplates(t.Context(), clone), "uncommitted changes")
	assert.Equal(t, "mine", filesIn(t, clone)[script])
}
