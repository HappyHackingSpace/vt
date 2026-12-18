package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/happyhackingspace/vt/internal/banner"
	"github.com/happyhackingspace/vt/internal/logger"
)

// notifyAnnotation marks a command that ends with the update notice.
const notifyAnnotation = "notify"

// checkInterval is the time between two update checks.
const checkInterval = 24 * time.Hour

// checkTimeout limits one update check, so that an offline machine does not
// make a command slow.
const checkTimeout = 3 * time.Second

// releasesURL returns the latest vt release. It is a variable for the tests.
var releasesURL = "https://api.github.com/repos/HappyHackingSpace/vt/releases/latest"

// readsStderr reports whether a person reads stderr. It is a variable so that
// a test can run the check without a terminal.
var readsStderr = func() bool { return logger.IsTerminal(os.Stderr) }

// releaseTag matches a release version, such as v0.0.12. A development build
// has another version and gets no release notice.
var releaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// startNotice starts the update check of a command in the background and
// returns the channel that gets the notice. The channel is nil when the
// command shows no notice, when VT_NO_UPDATE_NOTIFIER or CI is set, when no
// person reads stderr, or when the last check is less than checkInterval ago.
func (c *CLI) startNotice(ctx context.Context, annotations map[string]string) <-chan string {
	if annotations[notifyAnnotation] == "" || os.Getenv("VT_NO_UPDATE_NOTIFIER") != "" || os.Getenv("CI") != "" ||
		!readsStderr() || !checkDue(statePath(), time.Now()) {
		return nil
	}
	notice := make(chan string, 1)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		var lines []string
		if line := newerRelease(ctx, releasesURL, banner.AppVersion); line != "" {
			lines = append(lines, line)
		}
		if newTemplates(ctx, c.app.Config.TemplatesPath) {
			lines = append(lines, "New labs are available, run: vt template update")
		}
		notice <- strings.Join(lines, "\n")
	}()
	return notice
}

// statePath returns the file that records the time of the last update check:
// vt/update-check in XDG_STATE_HOME, which is ~/.local/state when the variable
// is not set. It is empty when the home directory is unknown.
func statePath() string {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(stateHome) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		stateHome = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateHome, "vt", "update-check")
}

// checkDue reports whether the last check, the time path changed, is
// checkInterval or more before now. It then records now as the time of the
// check. A check that cannot be recorded is not due, so that it does not run
// on every command.
func checkDue(path string, now time.Time) bool {
	if path == "" {
		return false
	}
	if info, err := os.Stat(path); err == nil && now.Sub(info.ModTime()) < checkInterval {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return false
	}
	if err := os.WriteFile(path, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return false
	}
	return os.Chtimes(path, now, now) == nil
}

// newerRelease returns the notice for a release at url that is newer than
// version, or an empty string. Any error gives an empty string.
func newerRelease(ctx context.Context, url, version string) string {
	current, ok := parseRelease(version)
	if !ok {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close() //nolint:errcheck // a read-only response
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return ""
	}
	// Only a valid tag goes to the terminal, so the response cannot print
	// control characters.
	latest, ok := parseRelease(release.TagName)
	if !ok || slices.Compare(latest, current) <= 0 {
		return ""
	}
	return fmt.Sprintf("A new release of vt is available: %s → %s\n  https://github.com/HappyHackingSpace/vt/releases/tag/%s",
		version, release.TagName, release.TagName)
}

// parseRelease returns the numbers of a release version such as v0.0.12.
func parseRelease(version string) ([]int, bool) {
	match := releaseTag.FindStringSubmatch(version)
	if match == nil {
		return nil, false
	}
	numbers := make([]int, 3)
	for i, s := range match[1:] {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		numbers[i] = n
	}
	return numbers, true
}

// newTemplates reports whether the branch of the templates repository at path
// has new commits in its origin. Any error gives false.
//
// shortcut: it asks only for the branch head (ls-remote), so the notice cannot
// count the new labs. Count them when the update check fetches the commits.
func newTemplates(ctx context.Context, path string) bool {
	repo, err := git.PlainOpen(path)
	if err != nil {
		return false
	}
	head, err := repo.Head()
	if err != nil || !head.Name().IsBranch() {
		return false
	}
	remote, err := repo.Remote("origin")
	if err != nil {
		return false
	}
	refs, err := remote.ListContext(ctx, &git.ListOptions{})
	if err != nil {
		return false
	}
	for _, ref := range refs {
		if ref.Name() == head.Name() {
			return ref.Hash() != head.Hash()
		}
	}
	return false
}
