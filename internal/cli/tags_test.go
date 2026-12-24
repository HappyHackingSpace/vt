package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTaggedRoot returns the command tree on top of fake and a templates
// repository with three templates that share some tags.
func newTaggedRoot(t *testing.T, fake *fakeProvider) *cobra.Command {
	t.Helper()
	repo := t.TempDir()
	for id, tags := range map[string]string{"vt-a": "sqli, web", "vt-b": "XSS, web", "vt-c": "nosql"} {
		dir := filepath.Join(repo, "labs", id)
		require.NoError(t, os.MkdirAll(dir, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), fmt.Appendf(nil, `id: %s
info: {name: A, author: a, type: Lab, targets: [t], tags: [%s]}
providers: {docker-compose: {path: docker-compose.yaml}}
`, id, tags), 0o600))
	}
	return newRootAt(repo, fake)
}

func deployed(status string, ids ...string) []provider.ListDeployment {
	var deployments []provider.ListDeployment
	for _, id := range ids {
		deployments = append(deployments, provider.ListDeployment{TemplateID: id, Status: status})
	}
	return deployments
}

// TestStartByTags checks which labs a tag starts. A tag must match as a whole,
// because each extra match is a vulnerable lab that nobody asked for, and more
// than one lab needs --yes.
func TestStartByTags(t *testing.T) {
	for name, tt := range map[string]struct {
		args        []string
		deployments []provider.ListDeployment
		started     []string
		err         string
	}{
		"one match":          {args: []string{"sqli"}, started: []string{"vt-a"}},
		"case and spaces":    {args: []string{" xss ,"}, started: []string{"vt-b"}},
		"part of a tag":      {args: []string{"sql"}, err: "no template has the tag sql"},
		"many without --yes": {args: []string{"web"}, err: "2 templates match: add --yes to start all of them"},
		"dry run":            {args: []string{"web", "--dry-run"}},
		"dry run with --yes": {args: []string{"web", "--dry-run", "--yes"}},
		"many in ID order":   {args: []string{"xss,nosql,sqli", "--yes"}, started: []string{"vt-a", "vt-b", "vt-c"}},
		"running is skipped": {args: []string{"web"}, deployments: deployed("running", "vt-a"), started: []string{"vt-b"}},
		"exited is started":  {args: []string{"sqli"}, deployments: deployed("exited", "vt-a"), started: []string{"vt-a"}},
		"all running":        {args: []string{"web"}, deployments: deployed("running", "vt-a", "vt-b")},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeProvider{deployments: tt.deployments}
			root := newTaggedRoot(t, fake)
			root.SetArgs(append([]string{"start", "--tags"}, tt.args...))
			err := root.Execute()
			if tt.err == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.err)
			}
			assert.Equal(t, tt.started, fake.started)
		})
	}
}

// TestStopByTags checks that a tag stops only deployed labs: stop deletes
// volumes, so it also needs --yes for more than one.
func TestStopByTags(t *testing.T) {
	for name, tt := range map[string]struct {
		args        []string
		deployments []provider.ListDeployment
		stopped     []string
		err         string
	}{
		"only the deployed":  {args: []string{"web"}, deployments: deployed("running", "vt-b", "vt-c"), stopped: []string{"vt-b"}},
		"also the exited":    {args: []string{"web"}, deployments: deployed("exited", "vt-a"), stopped: []string{"vt-a"}},
		"nothing deployed":   {args: []string{"web"}, err: "no deployment has the tag web"},
		"many without --yes": {args: []string{"web"}, deployments: deployed("running", "vt-b", "vt-a"), err: "2 templates match: add --yes to stop all of them"},
		"dry run":            {args: []string{"web", "--dry-run", "--yes"}, deployments: deployed("running", "vt-b", "vt-a")},
		"many":               {args: []string{"web", "--yes"}, deployments: deployed("running", "vt-b", "vt-a"), stopped: []string{"vt-a", "vt-b"}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeProvider{deployments: tt.deployments}
			root := newTaggedRoot(t, fake)
			root.SetArgs(append([]string{"stop", "--tags"}, tt.args...))
			err := root.Execute()
			if tt.err == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.err)
			}
			assert.Equal(t, tt.stopped, fake.stopped)
		})
	}
}

// TestPlan checks the table that --dry-run and a missing --yes print: every
// selected lab with what the command does to it, and nothing starts or stops.
func TestPlan(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		want []string
		err  string
	}{
		"start by tag": {args: []string{"start", "--tags", "web", "--dry-run"}, want: []string{"vt-a  A     Lab   · already runs", "vt-b  A     Lab   + start"}},
		"start no yes": {args: []string{"start", "--tags", "web,nosql"}, want: []string{"vt-b  A     Lab   + start", "vt-c  A     Lab   + start"}, err: "or --dry-run to only list them"},
		"start by ID":  {args: []string{"start", "--id", "vt-c", "--dry-run"}, want: []string{"vt-c  A     Lab   + start"}},
		"stop by tag":  {args: []string{"stop", "--tags", "web,nosql", "--dry-run"}, want: []string{"vt-a  A     Lab   - stop"}},
		"stop by ID":   {args: []string{"stop", "--id", "vt-gone", "--dry-run"}, want: []string{"vt-gone", "- stop"}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeProvider{deployments: deployed("running", "vt-a")}
			root := newTaggedRoot(t, fake)
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetArgs(tt.args)
			err := root.Execute()
			if tt.err == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.err)
			}
			for _, want := range tt.want {
				assert.Contains(t, out.String(), want)
			}
			assert.Empty(t, fake.started)
			assert.Empty(t, fake.stopped)
		})
	}
}

// TestTagsContinueAfterFailure checks that one broken lab does not block the
// others, that the command still fails, and that Ctrl-C ends the whole run.
func TestTagsContinueAfterFailure(t *testing.T) {
	broken := errors.New("broken")
	fake := &fakeProvider{startErr: broken, stopErr: broken, deployments: deployed("exited", "vt-a", "vt-b")}
	for _, command := range []string{"start", "stop"} {
		root := newTaggedRoot(t, fake)
		root.SetArgs([]string{command, "--tags", "web", "--yes"})
		assert.ErrorContains(t, root.Execute(), "failed templates: vt-a, vt-b", command)
	}
	assert.Equal(t, []string{"vt-a", "vt-b"}, fake.started)
	assert.Equal(t, []string{"vt-a", "vt-b"}, fake.stopped)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fake = &fakeProvider{onStart: cancel, startErr: context.Canceled}
	root := newTaggedRoot(t, fake)
	root.SetArgs([]string{"start", "--tags", "web", "--yes"})
	assert.ErrorIs(t, root.ExecuteContext(ctx), context.Canceled)
	assert.Equal(t, []string{"vt-a"}, fake.started)
}

// TestTargetFlags checks that start and stop need exactly one of --id and
// --tags, and that an empty value never means "all".
func TestTargetFlags(t *testing.T) {
	for _, command := range []string{"start", "stop"} {
		for want, args := range map[string][]string{
			"[id tags] is required":      nil,
			"none of the others can be":  {"--id", "vt-a", "--tags", "web"},
			`--tags "" contains no tag`:  {"--tags", ""},
			`--tags "," contains no tag`: {"--tags", ",", "--yes"},
			"--id is empty":              {"--id", " "},
			"--id is empty ":             {" "},
			"the ID is given twice":      {"vt-a", "--id", "vt-a"},
			"none of the others can be ": {"vt-a", "--tags", "web"},
			"accepts at most 1 arg(s)":   {"vt-a", "vt-b"},
		} {
			fake := &fakeProvider{deployments: deployed("running", "vt-a")}
			root := newTaggedRoot(t, fake)
			root.SetArgs(append([]string{command}, args...))
			assert.ErrorContains(t, root.Execute(), strings.TrimSpace(want), "%s %v", command, args)
			assert.Empty(t, append(fake.started, fake.stopped...))
		}
	}
}

// TestIDAsArgument checks that the commands of one lab take its ID as their
// argument: "vt start vt-a" does what "vt start --id vt-a" does.
func TestIDAsArgument(t *testing.T) {
	for _, flag := range [][]string{{"vt-a"}, {"--id", "vt-a"}} {
		fake := &fakeProvider{deployments: deployed("running", "vt-a")}
		for _, command := range []string{"start", "stop", "inspect"} {
			root := newTaggedRoot(t, fake)
			root.SetArgs(append([]string{command}, flag...))
			out := captureStdout(t, func() { assert.NoError(t, root.Execute(), "%s %v", command, flag) })
			if command != "stop" { // stop prints nothing on stdout
				assert.Contains(t, out, "vt-a", "%s %v", command, flag)
			}
		}
		assert.Equal(t, []string{"vt-a"}, fake.started, flag)
		assert.Equal(t, []string{"vt-a"}, fake.stopped, flag)
	}

	root := newTaggedRoot(t, &fakeProvider{})
	for want, args := range map[string][]string{
		"--id is empty":            {"logs", " "},
		"the ID is given twice":    {"inspect", "vt-a", "--id", "vt-a"},
		"accepts at most 1 arg(s)": {"logs", "vt-a", "vt-b"},
	} {
		root.SetArgs(args)
		assert.ErrorContains(t, root.Execute(), want, "%v", args)
	}
}

// TestIDArgumentCompletes checks that the Tab key offers IDs for the argument
// and offers nothing after an ID.
func TestIDArgumentCompletes(t *testing.T) {
	for args, want := range map[string]string{
		"start vt-":           "vt-a\nvt-b\nvt-c\n",
		"inspect vt-":         "vt-a\nvt-b\nvt-c\n",
		"start vt-a vt-":      "",
		"start --id vt-a vt-": "",
	} {
		root := newTaggedRoot(t, &fakeProvider{})
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetArgs(append([]string{cobra.ShellCompNoDescRequestCmd}, strings.Fields(args)...))
		require.NoError(t, root.Execute(), args)
		ids, _, _ := strings.Cut(out.String(), ":")
		assert.Equal(t, want, ids, args)
	}
}

// TestPlaybookRunPrintsAddresses checks that a playbook reports each lab like
// start does.
func TestPlaybookRunPrintsAddresses(t *testing.T) {
	address := "127.0.0.1:8080 -> 80/tcp (web)"
	root := newRoot(t, &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a", Addresses: []string{address}}}})
	root.SetArgs([]string{"playbook", "run", "--id", "vt-pb-1"})
	out := captureStdout(t, func() { assert.ErrorContains(t, root.Execute(), "failed templates: vt-missing") })
	assert.Contains(t, out, address)
}

// TestPlaybookRunSkipsRunningLabs checks that a playbook leaves a lab that
// runs as it is, like start --tags does, and does not count it as failed.
func TestPlaybookRunSkipsRunningLabs(t *testing.T) {
	fake := &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a", Status: "running"}}}
	root := newRoot(t, fake)
	root.SetArgs([]string{"playbook", "run", "--id", "vt-pb-1"})
	captureStdout(t, func() { assert.EqualError(t, root.Execute(), "failed templates: vt-missing") })
	assert.Empty(t, fake.started)
}

// TestPlaybookStopSkipsStoppedLabs checks that a playbook stops the labs that
// are deployed, also one that exited, and does not count the others as failed.
func TestPlaybookStopSkipsStoppedLabs(t *testing.T) {
	fake := &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a", Status: "exited"}}}
	root := newRoot(t, fake)
	root.SetArgs([]string{"playbook", "stop", "--id", "vt-pb-1"})
	require.NoError(t, root.Execute())
	assert.Equal(t, []string{"vt-a"}, fake.stopped)

	fake = &fakeProvider{}
	root = newRoot(t, fake)
	root.SetArgs([]string{"playbook", "stop", "--id", "vt-pb-1"})
	assert.EqualError(t, root.Execute(), "no template of playbook 'vt-pb-1' is deployed")
	assert.Empty(t, fake.stopped)
}
