package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/happyhackingspace/vt/internal/banner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releaseServer returns the URL of a release API that answers with status and
// body, and the number of requests that it got.
func releaseServer(t *testing.T, status int, body string) (string, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(status)
		fmt.Fprint(w, body) //nolint:errcheck
	}))
	t.Cleanup(server.Close)
	return server.URL, &requests
}

// commitAll commits every file of the worktree of repo.
func commitAll(t *testing.T, repo *git.Repository) {
	t.Helper()
	worktree, err := repo.Worktree()
	require.NoError(t, err)
	require.NoError(t, worktree.AddGlob("."))
	_, err = worktree.Commit("c", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()}})
	require.NoError(t, err)
}

func TestNewerRelease(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		status        int
		body, want    string
	}{
		{"newer", "v0.0.12", 200, `{"tag_name":"v0.0.13"}`, "A new release of vt is available: v0.0.12 → v0.0.13\n" +
			"  https://github.com/HappyHackingSpace/vt/releases/tag/v0.0.13"},
		{"newer minor", "v0.9.9", 200, `{"tag_name":"v0.10.0"}`, "v0.9.9 → v0.10.0"},
		{"the same", "v0.0.12", 200, `{"tag_name":"v0.0.12"}`, ""},
		{"older", "v0.1.0", 200, `{"tag_name":"v0.0.13"}`, ""},
		{"development build", "dev-0123456789ab", 200, `{"tag_name":"v0.0.13"}`, ""},
		{"pre-release build", "v0.0.12-rc1", 200, `{"tag_name":"v0.0.13"}`, ""},
		{"rate limit", "v0.0.12", 403, `{"message":"API rate limit exceeded"}`, ""},
		{"not JSON", "v0.0.12", 200, `<html>`, ""},
		{"control characters", "v0.0.12", 200, `{"tag_name":"v9.9.9\u001b[2J"}`, ""},
	} {
		url, _ := releaseServer(t, tc.status, tc.body)
		got := newerRelease(context.Background(), url, tc.version)
		if tc.want == "" {
			assert.Empty(t, got, tc.name)
		} else {
			assert.Contains(t, got, tc.want, tc.name)
		}
	}

	assert.Empty(t, newerRelease(context.Background(), "http://127.0.0.1:1", "v0.0.12"), "offline")
}

func TestCheckDue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "vt", "update-check")
	now := time.Now()
	assert.True(t, checkDue(path, now), "the first check")
	assert.FileExists(t, path)
	assert.False(t, checkDue(path, now.Add(time.Hour)), "an hour later")
	assert.True(t, checkDue(path, now.Add(checkInterval)), "a day later")
	assert.False(t, checkDue("", now), "no home directory")
}

func TestStatePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home directory on Windows
	t.Setenv("XDG_STATE_HOME", "")
	assert.Equal(t, filepath.Join(home, ".local", "state", "vt", "update-check"), statePath())
	t.Setenv("XDG_STATE_HOME", "relative")
	assert.Equal(t, filepath.Join(home, ".local", "state", "vt", "update-check"), statePath(), "the XDG specification ignores a relative path")
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	assert.Equal(t, filepath.Join(home, "state", "vt", "update-check"), statePath())
}

func TestNewTemplates(t *testing.T) {
	upstream := t.TempDir()
	repo, err := git.PlainInit(upstream, false)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(upstream, "a"), []byte("a"), 0o600))
	commitAll(t, repo)
	clone := filepath.Join(t.TempDir(), "clone")
	_, err = git.PlainClone(clone, false, &git.CloneOptions{URL: upstream})
	require.NoError(t, err)

	ctx := context.Background()
	assert.False(t, newTemplates(ctx, clone), "the clone is up to date")
	require.NoError(t, os.WriteFile(filepath.Join(upstream, "b"), []byte("b"), 0o600))
	commitAll(t, repo)
	assert.True(t, newTemplates(ctx, clone), "the origin has a new commit")
	assert.False(t, newTemplates(ctx, upstream), "no origin")
	assert.False(t, newTemplates(ctx, t.TempDir()), "not a repository")
}

// TestUpdateNotice checks the notice through the commands: it comes on stderr
// after the output of list and start, once a day, and never in a script.
func TestUpdateNotice(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("VT_NO_UPDATE_NOTIFIER", "")
	t.Setenv("CI", "")
	original := readsStderr
	readsStderr = func() bool { return true }
	t.Cleanup(func() { readsStderr = original })
	version := banner.AppVersion
	banner.AppVersion = "v0.0.12"
	t.Cleanup(func() { banner.AppVersion = version })
	url, requests := releaseServer(t, 200, `{"tag_name":"v0.0.13"}`)
	releases := releasesURL
	releasesURL = url
	t.Cleanup(func() { releasesURL = releases })

	upstream := newCLI(t, &fakeProvider{}).app.Config.TemplatesPath
	repo, err := git.PlainInit(upstream, false)
	require.NoError(t, err)
	commitAll(t, repo)
	clone := filepath.Join(t.TempDir(), "clone")
	_, err = git.PlainClone(clone, false, &git.CloneOptions{URL: upstream})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(upstream, "new"), []byte("new"), 0o600))
	commitAll(t, repo)

	expire := func() {
		old := time.Now().Add(-checkInterval)
		require.NoError(t, os.Chtimes(statePath(), old, old))
	}
	execute := func(args string) (stdout, stderr string, err error) {
		root := newRootAt(clone, &fakeProvider{})
		root.SetArgs(strings.Fields(args))
		stderr = capture(t, &os.Stderr, func() {
			stdout = captureStdout(t, func() { err = root.Execute() })
		})
		return stdout, stderr, err
	}

	stdout, stderr, err := execute("list --plain")
	require.NoError(t, err)
	assert.Contains(t, stdout, "vt-a")
	assert.NotContains(t, stdout, "new release", "stdout holds only data")
	assert.Contains(t, stderr, "A new release of vt is available: v0.0.12 → v0.0.13")
	assert.Contains(t, stderr, "New labs are available, run: vt template update")

	_, stderr, err = execute("list --plain")
	require.NoError(t, err)
	assert.NotContains(t, stderr, "available", "one check a day")

	expire()
	_, stderr, err = execute("start --id vt-a")
	require.NoError(t, err)
	assert.Contains(t, stderr, "new release", "start shows it too")

	for _, env := range []string{"VT_NO_UPDATE_NOTIFIER", "CI"} {
		expire()
		t.Setenv(env, "1")
		_, stderr, err = execute("list --plain")
		require.NoError(t, err)
		assert.NotContains(t, stderr, "available", env)
		t.Setenv(env, "")
	}

	expire()
	_, stderr, err = execute("ps")
	require.NoError(t, err)
	assert.NotContains(t, stderr, "available", "ps shows no notice")

	_, stderr, err = execute("start --id vt-nope")
	require.Error(t, err)
	assert.NotContains(t, stderr, "available", "a failed command shows no notice")
	// The check runs in the background, and the failed start returns before it does.
	assert.Eventually(t, func() bool { return requests.Load() == 3 }, checkTimeout, 10*time.Millisecond,
		"list, then start and the failed start a day later")
}
