// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package doctor

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// fakeMise is a project, and a mise on PATH that lists jq 1.8.2 and age, pinned as 1.4, as installed and yq 4.55.1 as
// missing, logs each call, and, when the file old exists, refuses the project as too old for it.
type fakeMise struct{ root, bin, log, old string }

func newFakeMise(t *testing.T) fakeMise {
	t.Helper()
	bin, state := t.TempDir(), t.TempDir()
	m := fakeMise{root: t.TempDir(), bin: bin, log: filepath.Join(state, "log"), old: filepath.Join(state, "old")}
	tooltest.WriteProgram(t, filepath.Join(bin, "mise"), `#!/bin/sh
echo "$*" >>`+m.log+`
if [ -e `+m.old+` ] && [ "$1" = ls ]; then
	echo 'mise ERROR mise version 2099.1.1 is required, but you are using 2026.12.7' >&2
	exit 1
fi
case "$*" in
	"ls --local --current --json") echo '{
	"age": [{"version": "1.4.0", "requested_version": "1.4", "installed": true}],
	"jq": [{"version": "1.8.2", "requested_version": "1.8.2", "installed": true}],
	"yq": [{"version": "4.55.1", "requested_version": "4.55.1", "installed": false}]
}' ;;
	"self-update --yes") rm `+m.old+` ;;
	lock) touch mise.lock ;;
esac
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SOPS_AGE_KEY_FILE", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	return m
}

func (m fakeMise) calls(t *testing.T) string {
	t.Helper()
	raw, _ := os.ReadFile(m.log)
	return string(raw)
}

func lines(groups []Group) map[string]Line {
	all := map[string]Line{}
	for _, g := range groups {
		for _, l := range g.Lines {
			all[l.What] = l
		}
	}
	return all
}

func TestDoctorReportsTheRepoRoleAndChangesNothing(t *testing.T) {
	m := newFakeMise(t)
	groups := Doctor{Env: tool.Plain(m.root)}.Diagnose(context.Background(), Repo)
	if len(groups) != 1 || !strings.HasPrefix(groups[0].Title, "repo: ") {
		t.Fatalf("%+v", groups)
	}
	got := lines(groups)
	if !got["jq 1.8.2"].OK || got["yq 4.55.1 is not installed"].OK || !strings.Contains(got["yq 4.55.1 is not installed"].Fix, "mise install --locked") {
		t.Errorf("%+v", got)
	}
	if l, ok := got["mise.lock exists"]; !ok || l.OK {
		t.Errorf("mise.lock: %+v", l)
	}
	if l := got["git remote origin is set (Flux pulls from it)"]; l.OK || l.Fix != "autark8s repo set <url>" {
		t.Errorf("origin: %+v", l)
	}
	if calls := m.calls(t); strings.Contains(calls, "install") || strings.Contains(calls, "lock\n") || strings.Contains(calls, "self-update") {
		t.Errorf("changed the workstation: %s", calls)
	}
	if _, err := os.Stat(filepath.Join(m.root, "mise.lock")); err == nil {
		t.Error("wrote mise.lock")
	}
}

func TestDoctorPassesAFuzzyPinMiseResolvesToAnInstalledVersion(t *testing.T) {
	m := newFakeMise(t)
	got := lines(Doctor{Env: tool.Plain(m.root)}.Diagnose(context.Background(), Repo))
	if l, ok := got["age 1.4.0"]; !ok || !l.OK {
		t.Errorf("%+v", got)
	}
}

func TestDoctorNamesAMiseOlderThanTheProjectNeeds(t *testing.T) {
	m := newFakeMise(t)
	write(t, m.old, "", 0o644)
	got := lines(Doctor{Env: tool.Plain(m.root)}.Diagnose(context.Background(), Repo))
	l, ok := got["mise 2026.12.7 is older than the 2099.1.1 the project's tools need"]
	if !ok || l.OK || !strings.Contains(l.Fix, "mise self-update") {
		t.Errorf("%+v", got)
	}
}

func TestFixUpdatesMiseLocksAndInstallsTheProjectsToolsOnly(t *testing.T) {
	m := newFakeMise(t)
	write(t, m.old, "", 0o644)
	var out bytes.Buffer
	if err := (Doctor{Env: tool.Plain(m.root)}).Fix(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	calls := m.calls(t)
	for _, want := range []string{"self-update --yes\n", "\nlock\n", "\ninstall --locked age@1.4 jq@1.8.2 yq@4.55.1\n"} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in:\n%s", want, calls)
		}
	}
	if !strings.Contains(out.String(), "run: mise install --locked age@1.4 jq@1.8.2 yq@4.55.1") {
		t.Errorf("did not show the run:\n%s", out.String())
	}
}

func TestFixLeavesALockThatExistsAndAnUpToDateMise(t *testing.T) {
	m := newFakeMise(t)
	write(t, filepath.Join(m.root, "mise.lock"), "kept\n", 0o644)
	if err := (Doctor{Env: tool.Plain(m.root)}).Fix(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if calls := m.calls(t); strings.Contains(calls, "self-update") || strings.Contains(calls, "\nlock\n") || !strings.Contains(calls, "install --locked") {
		t.Errorf("%s", calls)
	}
}

// newUnlockedMise is a project with no mise.lock, and a mise that lists the tools of the JSON in list, and whose lock
// fails until uv is installed.
func newUnlockedMise(t *testing.T, list string) fakeMise {
	t.Helper()
	m := newFakeMise(t)
	uv := filepath.Join(t.TempDir(), "uv")
	tooltest.WriteProgram(t, filepath.Join(m.bin, "mise"), `#!/bin/sh
echo "$*" >>`+m.log+`
case "$*" in
	"ls --local --current --json") echo '`+list+`' ;;
	"install uv@"*) touch `+uv+` ;;
	lock)
		case '`+list+`' in *ansible-core*) [ -e `+uv+` ] || exit 1 ;; esac
		touch mise.lock ;;
	"install --locked "*) [ -e mise.lock ] ;;
esac
`)
	return m
}

func TestFixInstallsUvBeforeItLocks(t *testing.T) {
	m := newUnlockedMise(t, `{
	"pipx:ansible-core": [{"version": "2.22.1", "requested_version": "2.22.1", "installed": false}],
	"uv": [{"version": "0.14.0", "requested_version": "0.14.0", "installed": false}]
}`)
	if err := (Doctor{Env: tool.Plain(m.root)}).Fix(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatalf("%v, after:\n%s", err, m.calls(t))
	}
	if calls := m.calls(t); !strings.Contains(calls, "install --locked pipx:ansible-core@2.22.1 uv@0.14.0\n") {
		t.Errorf("did not install the locked tools:\n%s", calls)
	}
}

func TestFixInstallsNoUvInAProjectThatDoesNotListIt(t *testing.T) {
	m := newUnlockedMise(t, `{"jq": [{"version": "1.8.2", "requested_version": "1.8.2", "installed": false}]}`)
	if err := (Doctor{Env: tool.Plain(m.root)}).Fix(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if calls := m.calls(t); strings.Contains(calls, "uv") {
		t.Errorf("installed uv:\n%s", calls)
	}
}

func TestFixInstallsNothingInAProjectThatListsNoTools(t *testing.T) {
	m := newUnlockedMise(t, `{}`)
	if err := (Doctor{Env: tool.Plain(m.root)}).Fix(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if calls := m.calls(t); strings.Contains(calls, "install") {
		t.Errorf("without a tool named, mise installs the person's own too:\n%s", calls)
	}
}

func TestTheAdminRoleNamesTheKeyAndWhatInstallsAMissingTool(t *testing.T) {
	m := newFakeMise(t)
	for _, name := range []string{"sh", "bash", "git"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(m.bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", m.bin)
	release := filepath.Join(t.TempDir(), "os-release")
	write(t, release, "ID=ubuntu\nID_LIKE=debian\n", 0o644)
	was := osRelease
	osRelease = release
	wasOS := goos
	goos = "linux"
	t.Cleanup(func() { osRelease, goos = was, wasOS })

	groups := Doctor{Env: tool.Plain(m.root)}.Diagnose(context.Background(), Admin)
	if len(groups) != 2 || !strings.HasPrefix(groups[1].Title, "admin: ") {
		t.Fatalf("%+v", groups)
	}
	got := lines(groups)
	key := filepath.Join(os.Getenv("HOME"), ".config", "sops", "age", "keys.txt")
	if l := got["admin age key at "+key]; l.OK || !strings.Contains(l.Fix, "https://autark8s.org/docs/latest/runbooks/set-up-a-workstation/") {
		t.Errorf("key: %+v", got)
	}
	if l := got["xorriso is installed (OpenTofu builds config ISOs with it)"]; l.OK || l.Fix != "sudo apt install -y xorriso" {
		t.Errorf("xorriso: %+v", l)
	}
	if l := got["ssh-keyscan is installed (autark8s repo set and repo host-keys fetch a Git host's keys with it)"]; l.OK || l.Fix != "sudo apt install -y openssh-client" {
		t.Errorf("ssh-keyscan: %+v", l)
	}

	goos = "darwin"
	if l := lines(Doctor{Env: tool.Plain(m.root)}.Diagnose(context.Background(), Admin))["xorriso is installed (OpenTofu builds config ISOs with it)"]; l.Fix != "brew install xorriso" {
		t.Errorf("macOS: %+v", l)
	}
}

func TestTheAdminRoleLooksForTheKeyWhereSopsDoes(t *testing.T) {
	const inConfig, inLibrary = ".config/sops/age/keys.txt", "Library/Application Support/sops/age/keys.txt"
	for name, c := range map[string]struct {
		goos, key, xdg, file string
		want                 string
		ok                   bool
		fix                  string
	}{
		"Linux":                           {goos: "linux", key: inConfig, want: inConfig, ok: true},
		"macOS":                           {goos: "darwin", key: inLibrary, want: inLibrary, ok: true},
		"macOS, the key in ~/.config":     {goos: "darwin", key: inConfig, want: inLibrary, fix: "export SOPS_AGE_KEY_FILE=~/.config/sops/age/keys.txt"},
		"macOS, no key":                   {goos: "darwin", want: inLibrary, fix: "make it as https://autark8s.org/docs/latest/runbooks/set-up-a-workstation/ says"},
		"macOS with XDG_CONFIG_HOME":      {goos: "darwin", key: "xdg/sops/age/keys.txt", xdg: "xdg", want: "xdg/sops/age/keys.txt", ok: true},
		"macOS with SOPS_AGE_KEY_FILE":    {goos: "darwin", key: inConfig, file: inConfig, want: inConfig, ok: true},
		"SOPS_AGE_KEY_FILE names no file": {goos: "linux", key: inConfig, file: "none.txt", want: "none.txt", fix: "correct or unset SOPS_AGE_KEY_FILE"},
		"macOS, it names no file":         {goos: "darwin", key: inConfig, file: "none.txt", want: "none.txt", fix: "correct or unset SOPS_AGE_KEY_FILE"},
		"macOS, it and XDG_CONFIG_HOME":   {goos: "darwin", key: inConfig, xdg: ".config", file: "none.txt", want: "none.txt", fix: "correct or unset SOPS_AGE_KEY_FILE"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newFakeMise(t)
			home := os.Getenv("HOME")
			if c.key != "" {
				write(t, filepath.Join(home, c.key), "key", 0o600)
			}
			if c.xdg != "" {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, c.xdg))
			}
			if c.file != "" {
				t.Setenv("SOPS_AGE_KEY_FILE", filepath.Join(home, c.file))
			}
			was := goos
			goos = c.goos
			t.Cleanup(func() { goos = was })

			what := "admin age key at " + filepath.Join(home, c.want)
			line, found := lines(Doctor{Env: tool.Plain(m.root)}.Diagnose(context.Background(), Admin))[what]
			if !found || line.OK != c.ok || !c.ok && !strings.Contains(line.Fix, c.fix) {
				t.Errorf("%q: found %v, %+v", what, found, line)
			}
		})
	}
}
