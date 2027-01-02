// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package synctrace_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/etcdtake"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/synctrace"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const secret = "s3cret-4711"

// written is what record writes to a trace of the project at root, without the first two lines and the times.
func written(t *testing.T, root string, record func(*synctrace.Trace)) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "sync.trace")
	trace, err := synctrace.Create(file, "test")
	if err != nil {
		t.Fatal(err)
	}
	trace.Project(root, "ci")
	record(trace)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")[2:] {
		if !strings.HasPrefix(line, " ") {
			_, line, _ = strings.Cut(line, "  ")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func TestAnArgumentIsShownOnlyWhereItIsKnown(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "talos", "ci"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		command []string
		want    string
	}{
		"words, an address and a version": {[]string{"talosctl", "--nodes", "10.0.0.1", "upgrade-k8s", "--to", "v1.37.4"}, "talosctl --nodes 10.0.0.1 upgrade-k8s --to v1.37.4"},
		"files of the project":            {[]string{"sops", "decrypt", "talos/ci/secrets.sops.yaml", root + "/talos/ci/new.sops.yaml"}, "sops decrypt talos/ci/secrets.sops.yaml <project>/talos/ci/new.sops.yaml"},
		"a flag's value":                  {[]string{"tofu", "-chdir=" + root + "/talos/ci", "-out=/run/user/1/x/plan", "-out=" + secret}, "tofu -chdir=<project>/talos/ci -out=…/plan -out=(not shown)"},
		"a flag that is not known":        {[]string{"tofu", "-var=token=" + secret}, "tofu (not shown)"},
		"a value":                         {[]string{"kubectl", "get", secret}, "kubectl get (not shown)"},
		"an address with a zone":          {[]string{"kubectl", "get", "fe80::1%" + secret}, "kubectl get (not shown)"},
		"a version that says more":        {[]string{"talosctl", "--to", "v1.37.4-" + secret}, "talosctl --to (not shown)"},
		"a path elsewhere":                {[]string{"sops", "decrypt", "/home/" + secret + "/x"}, "sops decrypt (not shown)"},
		"a path out of the project":       {[]string{"sops", "decrypt", "../" + secret}, "sops decrypt (not shown)"},
		"a value with a slash":            {[]string{"sops", "decrypt", "abc/" + secret}, "sops decrypt (not shown)"},
		"a field that sync asks for":      {[]string{"sops", "--extract", `["certs"]["os"]["key"]`}, `sops --extract ["certs"]["os"]["key"]`},
		"another field":                   {[]string{"sops", "--extract", `["certs"]["` + secret + `"]`}, "sops --extract (not shown)"},
		"another tool":                    {[]string{"sh", "-c", "echo " + secret}, "another tool, with arguments that are (not shown)"},
		"a driver":                        {[]string{"autark8s-dns-fake", "records-list", secret}, "autark8s-dns-fake records-list (not shown)"},
	} {
		t.Run(name, func(t *testing.T) {
			got := written(t, root, func(trace *synctrace.Trace) { trace.Watch()(c.command[0], c.command[1:]) })
			if want := "command 1: " + c.want; got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

func TestAnErrorIsShownWithoutWhatOthersWorded(t *testing.T) {
	root := t.TempDir()
	quoted := &tool.Quoted{Text: "sops: " + secret, Err: errors.New("sops: exit status 1")}
	notJSON := json.Unmarshal([]byte(`{"a":"`+secret+`"}`), new([]string))
	_, noFile := os.Open("/none/" + secret)
	_, noTool := exec.LookPath(secret)
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"no leader and a tool failure": {errors.Join(etcdtake.NoLeader{"cp-1", "cp-2"}, quoted), "etcd has no leader on cp-1, cp-2, so what it holds may be old\n    sops: exit status 1 (what it quotes is left out)"},
		"our own words":                {fmt.Errorf("a: %w", errors.Join(errors.New("b"), errors.New("c"))), "a: b\n    c"},
		"the project's folder":         {fmt.Errorf("mise env in %s", root), "mise env in <project>"},
		"a tool's words":               {fmt.Errorf("decrypt x: %w", quoted), "decrypt x: sops: exit status 1 (what it quotes is left out)"},
		"two of them":                  {errors.Join(quoted, errors.New("b"), quoted), "sops: exit status 1 (what it quotes is left out)\n    b\n    sops: exit status 1 (what it quotes is left out)"},
		"a path elsewhere":             {fmt.Errorf("read: %w", noFile), "read: open (not shown): no such file or directory"},
		"one that starts like another": {errors.Join(&tool.Quoted{Text: "bad", Err: errors.New("a")}, &tool.Quoted{Text: "bad " + secret, Err: errors.New("b")}),
			"a (what it quotes is left out)\n    b (what it quotes is left out)"},
		"a tool that is absent":                {noTool, "executable file not found in $PATH"},
		"another library's":                    {fmt.Errorf("parse: %w", notJSON), "parse: an error *json.UnmarshalTypeError, (not shown)"},
		"words that were cut short on the way": {fmt.Errorf("x: %.14w", quoted), "an error that quotes what others said, (not shown)"},
		"words that were changed on the way":   {reworded{fmt.Errorf("x: %w", quoted)}, "an error synctrace_test.reworded, (not shown)"},
	} {
		t.Run(name, func(t *testing.T) {
			got := written(t, root, func(trace *synctrace.Trace) {
				trace.Step(syncplan.Result{ID: "a", State: syncplan.Failed, Err: c.err})
			})
			if want := "step a: failed: " + c.want; got != want {
				t.Errorf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// reworded is an error that changes the words of the one it wraps.
type reworded struct{ error }

func (r reworded) Error() string { return strings.ToUpper(r.error.Error()) }
func (r reworded) Unwrap() error { return r.error }

func TestACommandThatDidNotStartSaysWhyWithoutWhatOthersWorded(t *testing.T) {
	noTool := &exec.Error{Name: secret, Err: exec.ErrNotFound}
	got := written(t, t.TempDir(), func(trace *synctrace.Trace) { trace.Watch()("sops", []string{"decrypt"})(nil, noTool) })
	if want := "command 1: sops decrypt\ncommand 1 did not start: executable file not found in $PATH"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A text from elsewhere can't pass for a line of the trace, or reach the reader's terminal.
func TestALineBreakOrAControlCharacterMakesNoLineOfTheTrace(t *testing.T) {
	got := written(t, t.TempDir(), func(trace *synctrace.Trace) { trace.Answered("go on?\nstep a: done\x1b[2J", "yes") })
	if want := "asked: go on?\n    step a: done?[2J yes"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestATraceThatCannotBeWrittenSaysSoAtTheEnd(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("this system has no /dev/full")
	}
	trace, err := synctrace.Create(filepath.Join(t.TempDir(), "sync.trace"), "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := trace.End(nil); err != nil {
		t.Errorf("got %v", err)
	}
	trace.Project("/", "ci")
	if err := trace.End(nil); err == nil {
		t.Error("a write that failed is not said")
	}
}
