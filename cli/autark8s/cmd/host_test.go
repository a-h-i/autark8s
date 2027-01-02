// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/trustroots/trustrootstest"
)

// hostProject records playbook arguments for the requested project hosts.
func hostProject(t *testing.T, hosts ...string) (root, runs string) {
	t.Helper()
	root = t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	for i, h := range hosts {
		address := fmt.Sprintf("192.0.2.%d", i+1)
		writeFile(t, filepath.Join(root, "topology", "hosts", h+".yaml"), "name: "+h+"\naddress: "+address+"\nregion: west\nlibvirt_uri: qemu+ssh://root@"+h+"/system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1}\n")
	}
	runs = filepath.Join(t.TempDir(), "runs")
	stubTool(t, "ansible-playbook", "#!/bin/sh\necho \"$*\" >>"+runs+"\necho ran\n")
	t.Setenv("ANSIBLE_INVENTORY", "")
	t.Setenv("ANSIBLE_INVENTORY_ENABLED", "")
	stubTool(t, "sops", sopsStub)
	return root, runs
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runIn executes the autark8s command with args on input, and returns what it printed.
func runIn(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	return runContext(t.Context(), in, args...)
}

func runContext(ctx context.Context, in io.Reader, args ...string) (string, error) {
	var out bytes.Buffer
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(in)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(ctx)
	return out.String(), err
}

// playbookRuns are the runs of ansible-playbook recorded, each its arguments.
func playbookRuns(t *testing.T, runs string) []string {
	t.Helper()
	raw, err := os.ReadFile(runs)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
}

func noTerminal() io.Reader { return strings.NewReader("") }

const ingestOutside = "https://telemetry.example.net"

// names holds that the output matches each pattern, whatever its words are.
func names(t *testing.T, out string, patterns ...string) {
	t.Helper()
	for _, pattern := range patterns {
		if !regexp.MustCompile(pattern).MatchString(out) {
			t.Errorf("nothing matches %q in:\n%s", pattern, out)
		}
	}
}

func TestHostConfigureIsADryRunOfEveryHostWithoutApply(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "configure", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"autark8s.host.host --limit a,b --check"}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	if !strings.Contains(out, "dry run: nothing changed; pass --apply to make the change") {
		t.Errorf("output %q", out)
	}
}

func TestHostConfigureKeepsASilentConnectionAliveAndTheSSHOptionsGiven(t *testing.T) {
	const alive = "-o ServerAliveInterval=30 -o ServerAliveCountMax=20"
	for _, c := range []struct{ name, variable, config, want string }{
		{"nothing given", "", "[ssh_connection]\nssh_args = -C\n", alive},
		{"the environment", "-o ProxyJump=hop", "", "-o ProxyJump=hop " + alive},
		{"ansible.cfg", "", "[ssh_connection]\nssh_extra_args = -o ProxyJump=hop\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, runs := hostProject(t, "a")
			stubTool(t, "ansible-playbook", "#!/bin/sh\necho \"<$ANSIBLE_SSH_EXTRA_ARGS>\" >>"+runs+"\n")
			t.Setenv("HOME", t.TempDir())
			t.Setenv("ANSIBLE_CONFIG", "")
			t.Setenv("ANSIBLE_SSH_EXTRA_ARGS", c.variable)
			writeFile(t, filepath.Join(root, "ansible", "ansible.cfg"), c.config)
			if _, err := runIn(t, noTerminal(), "--project", root, "host", "configure", "a", "--apply"); err != nil {
				t.Fatal(err)
			}
			if got := playbookRuns(t, runs); !slices.Equal(got, []string{"<" + c.want + ">"}) {
				t.Errorf("ssh gets %q, want %q", got, c.want)
			}
		})
	}
}

func TestReplaceDriveEndsAConnectionThatIsSilentForFortySeconds(t *testing.T) {
	root, runs := hostProject(t, "a")
	stubTool(t, "ansible-playbook", "#!/bin/sh\necho \"<$ANSIBLE_SSH_EXTRA_ARGS>\" >>"+runs+"\nexit 4\n")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANSIBLE_CONFIG", "")
	t.Setenv("ANSIBLE_SSH_EXTRA_ARGS", "")
	_, err := runIn(t, noTerminal(), "--project", root, "host", "replace-drive", "a")
	want := []string{"<-o ServerAliveInterval=10 -o ServerAliveCountMax=4>"}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("ssh gets %q, want %q: %v", got, want, err)
	}
}

func TestHostUpdateAppliesOnAYesInATerminalAndOnApplyOutsideOne(t *testing.T) {
	for _, c := range []struct {
		name string
		in   io.Reader
		args []string
		want []string
	}{
		{"yes", interact.AsTerminal(strings.NewReader("y\n")), nil, []string{"autark8s.host.update --limit a --check", "autark8s.host.update --limit a"}},
		{"no", interact.AsTerminal(strings.NewReader("n\n")), nil, []string{"autark8s.host.update --limit a --check"}},
		{"apply in a terminal", interact.AsTerminal(strings.NewReader("")), []string{"--apply"}, []string{"autark8s.host.update --limit a"}},
		{"apply outside one", noTerminal(), []string{"--apply"}, []string{"autark8s.host.update --limit a"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, runs := hostProject(t, "a")
			if _, err := runIn(t, c.in, append([]string{"--project", root, "host", "update", "a"}, c.args...)...); err != nil {
				t.Fatal(err)
			}
			if got := playbookRuns(t, runs); !slices.Equal(got, c.want) {
				t.Errorf("runs %q, want %q", got, c.want)
			}
		})
	}
}

func TestHostInstallMakesThePassphrasesOnlyWhenApplied(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"a", "b"} {
		if !strings.Contains(out, "would create ansible/inventory/host_vars/"+h+".sops.yaml") {
			t.Errorf("the dry run does not name %s's passphrase: %q", h, out)
		}
		if _, err := os.Stat(filepath.Join(root, "ansible", "inventory", "host_vars", h+".sops.yaml")); err == nil {
			t.Errorf("the dry run wrote %s's passphrase", h)
		}
	}
	out, err = runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`autark8s.host.install --limit a,b --check -e {"install_passphrase_planned":["a","b"]}`, `autark8s.host.install --limit a,b -e {"autark8s_yes": true}`}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
	for _, h := range []string{"a", "b"} {
		if !strings.Contains(out, "created ansible/inventory/host_vars/"+h+".sops.yaml\n") {
			t.Errorf("no passphrase made for %s: %q", h, out)
		}
	}
}

func TestHostInstallReplacesAPassphraseOnlyWhenAppliedAndSaysToCommitIt(t *testing.T) {
	root, runs := hostProject(t, "a")
	secret := filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml")
	writeFile(t, secret, "luks_passphrase: ENC[old]\n")
	sops := filepath.Join(t.TempDir(), "sops")
	stubTool(t, "sops", "#!/bin/sh\necho \"$*\" >>"+sops+"\ncat >/dev/null\nprintf 'luks_passphrase: ENC[new]\\n' >\"$5\"\n")

	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "would replace the passphrase of a in ansible/inventory/host_vars/a.sops.yaml") {
		t.Errorf("the dry run does not name the replacement: %q", out)
	}
	if _, err := os.Stat(sops); err == nil {
		t.Error("the dry run ran sops")
	}

	out, err = runIn(t, noTerminal(), "--project", root, "host", "install", "a", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(sops); !strings.Contains(string(raw), " set --value-stdin ") || !strings.Contains(string(raw), "/a.sops.yaml [\"luks_passphrase\"]") {
		t.Errorf("the passphrase was not set: sops ran %q", raw)
	}
	if raw, err := os.ReadFile(secret); err != nil || string(raw) != "luks_passphrase: ENC[new]\n" {
		t.Errorf("the passphrase was not replaced in the project: %q (%v)", raw, err)
	}
	if !strings.Contains(out, "commit ansible/inventory/host_vars/a.sops.yaml") {
		t.Errorf("no word to commit the file: %q", out)
	}
	if got := playbookRuns(t, runs); len(got) != 2 {
		t.Errorf("runs %q", got)
	}
}

func TestAFailedHostInstallSaysNothingOfCommitting(t *testing.T) {
	root, _ := hostProject(t, "a")
	stubTool(t, "ansible-playbook", "#!/bin/sh\nexit 2\n")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "--apply")
	if err == nil {
		t.Fatal("the install did not fail")
	}
	if !strings.Contains(out, "created ansible/inventory/host_vars/a.sops.yaml") || strings.Contains(out, "commit ") {
		t.Errorf("output %q", out)
	}
}

func TestHostInstallInATerminalAsksForAHostWhosePassphraseItWouldMake(t *testing.T) {
	root, runs := hostProject(t, "a")
	tools := t.TempDir()
	// The guard of an encrypted root: a dry run refuses a host with no passphrase unless one is planned for it.
	tooltest.WriteProgram(t, filepath.Join(tools, "ansible-playbook"), "#!/bin/sh\necho \"$*\" >>"+runs+"\n"+
		`case "$*" in *--check*) case "$*" in *'"install_passphrase_planned":["a"]'*) ;; *) exit 2 ;; esac ;; esac`+"\n")
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	secret := filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml")

	out, err := runIn(t, interact.AsTerminal(strings.NewReader("n\n")), "--project", root, "host", "install", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "would create ansible/inventory/host_vars/a.sops.yaml") || !strings.Contains(out, "[y/N]") {
		t.Errorf("no dry run and question: %q", out)
	}
	if _, err := os.Stat(secret); err == nil {
		t.Error("the passphrase was written before the yes")
	}

	if _, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(secret); err != nil {
		t.Errorf("no passphrase after the yes: %v", err)
	}
	dry := `autark8s.host.install --limit a --check -e {"install_passphrase_planned":["a"]}`
	want := []string{dry, dry, `autark8s.host.install --limit a -e {"autark8s_yes": true}`}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("runs %q, want %q", got, want)
	}
}

func TestAHostVerbRefusesAHostWithoutAFile(t *testing.T) {
	root, runs := hostProject(t, "a")
	_, err := runIn(t, noTerminal(), "--project", root, "host", "update", "a", "c")
	if err == nil || !strings.Contains(err.Error(), "topology/hosts/c.yaml") {
		t.Errorf("got %v", err)
	}
	if _, err := runIn(t, noTerminal(), "--project", root, "host", "update"); err == nil || !strings.Contains(err.Error(), "<host>") {
		t.Errorf("no host given: %v", err)
	}
	if got := playbookRuns(t, runs); got != nil {
		t.Errorf("ran %q", got)
	}
}

func TestAFailedDryRunStopsBeforeAsking(t *testing.T) {
	root, runs := hostProject(t, "a")
	tools := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(tools, "ansible-playbook"), "#!/bin/sh\necho \"$*\" >>"+runs+"\nexit 2\n")
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a")
	if err == nil {
		t.Fatal("a failed dry run succeeded")
	}
	if got := playbookRuns(t, runs); len(got) != 1 {
		t.Errorf("runs %q", got)
	}
	if strings.Contains(out, "[y/N]") {
		t.Errorf("asked after a failed dry run: %q", out)
	}
}

func TestABrokenInventoryFailsTheCommand(t *testing.T) {
	root, runs := hostProject(t, "a")
	writeFile(t, filepath.Join(root, "topology/hosts/a.yaml"), "name: a\naddress: [192.0.2.1\n")
	_, err := runIn(t, noTerminal(), "--project", root, "host", "update", "a")
	if err == nil || !strings.Contains(err.Error(), "topology/hosts/a.yaml") || len(playbookRuns(t, runs)) != 0 {
		t.Errorf("malformed inventory: %v", err)
	}
}

func TestInstallPreflightBeforeWritingHostVars(t *testing.T) {
	for _, failure := range []string{"script", "auto", "ini", "YAML", "notyaml", "link", "tmp", "schema", "hosts", "all"} {
		t.Run(failure, func(t *testing.T) {
			collision := failure == "hosts" || failure == "all"
			other := "b"
			if collision {
				other = failure
			}
			root, runs := hostProject(t, "a", other)
			temp := t.TempDir()
			t.Setenv("TMPDIR", temp)
			path := filepath.Join(root, "ansible/inventory/host_vars/a.sops.yaml")
			marker := filepath.Join(t.TempDir(), "called")
			stubTool(t, "sops", "#!/bin/sh\ntouch "+marker+"\nexit 9\n")
			switch failure {
			case "link":
				if err := os.MkdirAll(filepath.Join(root, "ansible/inventory"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("missing", filepath.Join(root, "ansible/inventory/group_vars")); err != nil {
					t.Fatal(err)
				}
			case "tmp":
				t.Setenv("TMPDIR", filepath.Join(temp, "absent"))
			case "schema":
				writeFile(t, filepath.Join(root, "topology/hosts/b.yaml"), "name: b\n")
			case "script", "auto", "ini", "YAML", "notyaml":
				t.Setenv("ANSIBLE_INVENTORY_ENABLED", failure)
			}
			for _, existing := range []bool{false, true} {
				if existing {
					writeFile(t, path, "luks_passphrase: ENC[fixture]\n")
				}
				_, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "--apply")
				if err == nil || len(playbookRuns(t, runs)) > 0 {
					t.Fatalf("bad setup reached playbook: %v", err)
				}
				if collision && !strings.Contains(err.Error(), `"`+other+`"`+reservedHost) {
					t.Errorf("missing the reserved name's diagnostic: %v", err)
				}
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Error("SOPS ran")
				}
				if raw, err := os.ReadFile(path); existing && string(raw) != "luks_passphrase: ENC[fixture]\n" || !existing && !os.IsNotExist(err) {
					t.Error("host vars changed")
				}
				if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
					t.Errorf("cleanup: %v %v", entries, err)
				}
			}
		})
	}
}

func TestAHostCommandRefusesArgumentsForAnsibleBeforeItLooksForTheProject(t *testing.T) {
	_, runs := hostProject(t, "a")
	root := t.TempDir()
	const trace, vars = "--trace <file> for -vvv, ", "and ansible/inventory/host_vars/<host>.yaml for other variables"
	const verbose, key = "--verbose for --diff, ", "--accept-changed-host-key for install_accept_new_host_key, "
	for verb, instead := range map[string]string{
		"install": trace + key + vars, "configure": verbose + trace + vars, "update": verbose + trace + vars, "reboot": trace + vars, "wipe": trace + key + vars,
	} {
		want := "host " + verb + " takes no arguments after --: use " + instead
		for _, args := range [][]string{{"a", "--apply", "--", "--diff"}, {"a", "--"}, {"--", "a"}} {
			out, err := runIn(t, noTerminal(), append([]string{"--project", root, "host", verb}, args...)...)
			if err == nil || err.Error() != want || out != "" {
				t.Errorf("%s %q: %v, want %s\n%s", verb, args, err, want, out)
			}
		}
	}
	if got := playbookRuns(t, runs); got != nil {
		t.Errorf("ran %q", got)
	}
}

func TestHostSwitchesReachTheDryRunAndTheChange(t *testing.T) {
	for _, c := range []struct{ verb, given, playbook, want string }{
		{"configure", "--verbose", "host", " --diff"},
		{"update", "--verbose", "update", " --diff"},
		{"reboot", "", "reboot", ""},
	} {
		t.Run(c.verb, func(t *testing.T) {
			root, runs := hostProject(t, "a")
			args := append([]string{"--project", root, "host", c.verb, "a"}, strings.Fields(c.given)...)
			if out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), args...); err != nil {
				t.Fatal(err, out)
			}
			run := "autark8s.host." + c.playbook + " --limit a"
			if got, want := playbookRuns(t, runs), []string{run + " --check" + c.want, run + c.want}; !slices.Equal(got, want) {
				t.Errorf("runs %q, want %q", got, want)
			}
		})
	}
}

func TestAcceptChangedHostKeyTellsTheInstallAndTheWipe(t *testing.T) {
	for _, verb := range []string{"install", "wipe"} {
		root, runs := hostProject(t, "a")
		for _, mode := range [][]string{nil, {"--apply"}} {
			if out, err := runIn(t, noTerminal(), append([]string{"--project", root, "host", verb, "a", "--accept-changed-host-key"}, mode...)...); err != nil {
				t.Fatal(err, out)
			}
		}
		got := playbookRuns(t, runs)
		if len(got) != 2 {
			t.Fatalf("%s runs %q", verb, got)
		}
		for _, run := range got {
			if !strings.Contains(run, `-e {"install_accept_new_host_key": true}`) {
				t.Errorf("%s runs %q", verb, run)
			}
		}
	}
}

func TestTraceIsAnsiblesLogInANewFileOfTheOperators(t *testing.T) {
	root, runs := hostProject(t, "a")
	stubTool(t, "ansible-playbook", "#!/bin/sh\necho \"$ANSIBLE_LOG_PATH $ANSIBLE_LOG_VERBOSITY\" >>"+runs+"\necho logged >>\"$ANSIBLE_LOG_PATH\"\n")
	folder := t.TempDir()
	t.Chdir(folder)
	run := func() error {
		_, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "configure", "a", "--trace", "run.trace")
		return err
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "run.trace")
	want := []string{path + " 3", path + " 3"}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("logs to %q, want %q", got, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
	if err := run(); !errors.Is(err, os.ErrExist) || !strings.Contains(err.Error(), "--trace") {
		t.Errorf("an existing file: %v", err)
	}
	if got := playbookRuns(t, runs); !slices.Equal(got, want) {
		t.Errorf("ran again: %q", got)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "logged\nlogged\n" {
		t.Errorf("the trace holds %q, %v", raw, err)
	}
}

func TestAPlayWarnsOnceOfAFaultInTheSettingsItDoesNotUse(t *testing.T) {
	root, _ := hostProject(t, "a")
	settings := filepath.Join(root, "autark8s.yaml")
	raw, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, settings, string(raw)+"\nclusters: {blue: {age_key: 17}}\n")
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "configure", "a")
	if err != nil {
		t.Fatal(err)
	}
	if want := "warning: this command does not use what is wrong in autark8s.yaml: run `autark8s check`\n"; strings.Count(out, want) != 1 {
		t.Errorf("got %s", out)
	}
}

func TestTheRealInstallHasTheInventoryOfTheDryRunAndTheNewPassphrase(t *testing.T) {
	root, _ := hostProject(t, "a")
	seen := t.TempDir()
	stubTool(t, "ansible-playbook", `#!/bin/sh
set -eu
case "$*" in
	*--check*) run=dry;;
	*) run=real; test -f "$ANSIBLE_INVENTORY/host_vars/a.sops.yaml";;
esac
cat "$ANSIBLE_INVENTORY/hosts.yaml" >"`+seen+`/$run"
`)
	if out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	dry, err := os.ReadFile(filepath.Join(seen, "dry"))
	if err != nil || !strings.Contains(string(dry), "192.0.2.1") {
		t.Fatalf("the dry run had %q, %v", dry, err)
	}
	if real, err := os.ReadFile(filepath.Join(seen, "real")); err != nil || !bytes.Equal(real, dry) {
		t.Errorf("the real run had %q, %v; want that of the dry run", real, err)
	}
}

func TestWipeNeverAsksAndErasesOnlyWithApply(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	if _, err := runIn(t, interact.AsTerminal(strings.NewReader("a\n")), "--project", root, "host", "wipe"); err == nil || !strings.Contains(err.Error(), "missing <host>") {
		t.Errorf("no host given: %v", err)
	}
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "wipe", "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "[y/N]") {
		t.Errorf("asked: %q", out)
	}
	if got := playbookRuns(t, runs); !slices.Equal(got, []string{"autark8s.host.wipe --limit a,b --check"}) {
		t.Fatalf("the preview ran %q", got)
	}
	if _, err := runIn(t, noTerminal(), "--project", root, "host", "wipe", "a", "--apply"); err != nil {
		t.Fatal(err)
	}
	if got := playbookRuns(t, runs); !slices.Equal(got[1:], []string{"autark8s.host.wipe --limit a"}) {
		t.Errorf("--apply ran %q", got[1:])
	}
	if vars, _ := filepath.Glob(filepath.Join(root, "ansible/inventory/host_vars/*")); len(vars) != 0 {
		t.Errorf("wrote %q", vars)
	}
}

// ingestWithoutPassword is hostProject with an ingest, and file as the hosts' secrets, or none when it is empty.
func ingestWithoutPassword(t *testing.T, file string) (root, runs string) {
	t.Helper()
	root, runs = hostProject(t, "a")
	if out, err := runIn(t, noTerminal(), "--project", root, "observability", "set", "--url", ingestOutside, "--apply"); err != nil {
		t.Fatalf("observability set: %v\n%s", err, out)
	}
	if file != "" {
		writeFile(t, filepath.Join(root, hostsPasswordFile), file)
	}
	return root, runs
}

func TestHostConfigureTakesAPasswordNeverFilledInAsNone(t *testing.T) {
	root, runs := ingestWithoutPassword(t, "alloy_ingest_password: \"\"\nsops: {}\n")
	_, err := runIn(t, noTerminal(), "--project", root, "host", "configure", "a")
	if err == nil {
		t.Fatal("was not refused")
	}
	names(t, err.Error(), "sops edit "+hostsPasswordFile)
	if strings.Contains(err.Error(), "secret new") {
		t.Errorf("asks for a file that is there: %v", err)
	}
	if ran := playbookRuns(t, runs); len(ran) != 0 {
		t.Errorf("ran %q", ran)
	}
}

func TestHostConfigureNamesAnIngestItCannotReadBeforeItsPassword(t *testing.T) {
	root, runs := hostProject(t, "a")
	settings, err := os.OpenFile(filepath.Join(root, "autark8s.yaml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.WriteString("observability: { base_remote_url: }\n"); err != nil {
		t.Fatal(err)
	}
	settings.Close()
	_, err = runIn(t, noTerminal(), "--project", root, "host", "configure", "a")
	if err == nil || !strings.Contains(err.Error(), "observability.base_remote_url") || strings.Contains(err.Error(), "alloy_ingest_password") {
		t.Errorf("%v, want an error about observability.base_remote_url alone", err)
	}
	if ran := playbookRuns(t, runs); len(ran) != 0 {
		t.Errorf("ran %q", ran)
	}
}

func TestHostConfigureLeavesThePasswordToAnInventoryOfThePersonsOwn(t *testing.T) {
	root, runs := ingestWithoutPassword(t, "")
	custom := filepath.Join(t.TempDir(), "inventory")
	writeFile(t, custom, "[hosts]\na\n")
	t.Setenv("ANSIBLE_INVENTORY", custom)
	if out, err := runIn(t, noTerminal(), "--project", root, "host", "configure", "a"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if ran := playbookRuns(t, runs); len(ran) != 1 {
		t.Errorf("ran %q, want the dry run", ran)
	}
}

func TestAHostWhoseFileIsALinkToNothingIsRefusedAlsoWithAnInventoryOfThePersonsOwn(t *testing.T) {
	root, runs := hostProject(t, "a")
	if err := os.Symlink("gone.yaml", filepath.Join(root, "topology", "hosts", "ghost.yaml")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANSIBLE_INVENTORY", "own.yaml")
	if _, err := runIn(t, noTerminal(), "--project", root, "host", "update", "ghost"); err == nil || !strings.Contains(err.Error(), "no host file for ghost") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(runs); err == nil {
		t.Errorf("ran %q", playbookRuns(t, runs))
	}
}

func TestHostInstallThatCannotMakeOnePassphraseMakesNoneAndDoesNotRun(t *testing.T) {
	root, runs := hostProject(t, "a", "b")
	stubTool(t, "sops", "#!/bin/sh\ncat >/dev/null\ncase \"$*\" in *host_vars/b.sops.yaml*) echo 'no key' >&2; exit 1;; esac\nprintf 'luks_passphrase: ENC[stub]\\n'\n")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b", "--apply")
	if err == nil || !strings.Contains(err.Error(), "encrypt ansible/inventory/host_vars/b.sops.yaml: sops: no key") {
		t.Fatalf("got %v\n%s", err, out)
	}
	if made, _ := filepath.Glob(filepath.Join(root, "ansible", "inventory", "host_vars", "*")); len(made) != 0 {
		t.Errorf("made %q", made)
	}
	if _, err := os.Stat(runs); err == nil {
		t.Errorf("ran %q", playbookRuns(t, runs))
	}
}

func TestHostInstallNamesThePassphrasesItReplacedBeforeTheLastFailed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes in a folder that takes no writes")
	}
	root, runs := hostProject(t, "a", "b")
	vars, other := filepath.Join(root, "ansible", "inventory", "host_vars"), t.TempDir()
	writeFile(t, filepath.Join(vars, "a.sops.yaml"), "luks_passphrase: ENC[old]\n")
	writeFile(t, filepath.Join(other, "b.sops.yaml"), "luks_passphrase: ENC[old]\n")
	if err := os.Symlink(filepath.Join(other, "b.sops.yaml"), filepath.Join(vars, "b.sops.yaml")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(other, 0o700) })
	// The folder of b's file takes no more writes once its new text is ready.
	stubTool(t, "sops", "#!/bin/sh\ncat >/dev/null\nprintf 'luks_passphrase: ENC[new]\\n' >\"$5\"\ncase \"$5\" in *b.sops.yaml) chmod 500 "+other+" ;; esac\n")
	out, err := runIn(t, noTerminal(), "--project", root, "host", "install", "a", "b", "--apply")
	if err == nil || !strings.Contains(err.Error(), "b.sops.yaml") {
		t.Fatalf("got %v\n%s", err, out)
	}
	const file = "ansible/inventory/host_vars/a.sops.yaml"
	if !strings.HasSuffix(out, "replaced the passphrase in "+file+"\n"+
		"the host still has the passphrase that was replaced: take the committed file back with `git restore "+file+"`\n") {
		t.Errorf("output %q", out)
	}
	if raw, _ := os.ReadFile(filepath.Join(other, "b.sops.yaml")); string(raw) != "luks_passphrase: ENC[old]\n" {
		t.Errorf("b's file is %q", raw)
	}
	if _, err := os.Stat(runs); err == nil {
		t.Errorf("ran %q", playbookRuns(t, runs))
	}
}

// aDryRunThatEdits stands in for ansible-playbook: its dry run ends with an edit of the project, and each run is recorded.
func aDryRunThatEdits(t *testing.T, runs, edit string) {
	t.Helper()
	stubTool(t, "ansible-playbook", "#!/bin/sh\necho \"$*\" >>"+runs+"\ncase \"$*\" in *--check*) cd \"$AUTARK8S_PROJECT\" && "+edit+" ;; esac\n")
}

func TestARealRunIsRefusedWhenTheProjectChangedAfterTheDryRun(t *testing.T) {
	for name, c := range map[string]struct{ edit, says string }{
		"the host's file":         {"echo '# edited' >>topology/hosts/a.yaml", "topology/hosts/a.yaml changed"},
		"another host's file":     {"rm topology/hosts/b.yaml", "topology/hosts/b.yaml changed"},
		"a new cluster":           {"mkdir -p topology/clusters && echo 'name: ci' >topology/clusters/ci.yaml", "topology/clusters has other files"},
		"the settings":            {"echo '# edited' >>autark8s.yaml", "autark8s.yaml changed"},
		"a trusted root":          {"echo >>trust/ca.pem", "trust/ca.pem changed"},
		"a vSwitch":               {"echo '# edited' >>topology/vswitches/v.yaml", "topology/vswitches/v.yaml changed"},
		"a variable of the hosts": {"echo 'x: 2' >ansible/inventory/group_vars/hosts/mine.yml", "ansible/inventory/group_vars/hosts/mine.yml changed"},
		"a new file of variables": {"mkdir -p ansible/inventory/host_vars && echo 'x: 1' >ansible/inventory/host_vars/a.yml", "ansible/inventory/host_vars/a.yml changed"},
		// Ansible loads the folder all in place of all.yml, also when it is empty.
		"an empty folder that goes":  {"rmdir ansible/inventory/group_vars/all", "ansible/inventory/group_vars/all changed"},
		"an empty folder that comes": {"mkdir ansible/inventory/group_vars/hosts/all", "ansible/inventory/group_vars/hosts/all changed"},
	} {
		t.Run(name, func(t *testing.T) {
			root, runs := hostProject(t, "a", "b")
			writeFile(t, filepath.Join(root, "trust", "ca.pem"), trustrootstest.Certificate(t, "root"))
			writeFile(t, filepath.Join(root, "autark8s.yaml"), "trust: {roots: [trust/ca.pem]}\n")
			writeFile(t, filepath.Join(root, "topology", "vswitches", "v.yaml"), "name: v\nvlan: 4000\nclusters: {}\n")
			writeFile(t, filepath.Join(root, "ansible", "inventory", "group_vars", "hosts", "mine.yml"), "x: 1\n")
			writeFile(t, filepath.Join(root, "ansible", "inventory", "group_vars", "all.yml"), "x: 1\n")
			if err := os.Mkdir(filepath.Join(root, "ansible", "inventory", "group_vars", "all"), 0o700); err != nil {
				t.Fatal(err)
			}
			aDryRunThatEdits(t, runs, c.edit)
			out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a")
			if err == nil || !strings.Contains(err.Error(), c.says) || !strings.HasSuffix(err.Error(), "nothing was changed: run this again") {
				t.Errorf("got %v, want a refusal that says %q\n%s", err, c.says, out)
			}
			if ran := playbookRuns(t, runs); len(ran) != 1 {
				t.Errorf("ran %q, want the dry run alone", ran)
			}
			if _, err := os.Stat(filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml")); err == nil {
				t.Error("it made a passphrase")
			}
		})
	}
}

func TestARealRunGoesOnAfterAnEditOfWhatNoPlayUses(t *testing.T) {
	root, runs := hostProject(t, "a")
	aDryRunThatEdits(t, runs, "mkdir -p ansible && touch README.md ansible/README.md")
	if out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "update", "a"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if ran := playbookRuns(t, runs); len(ran) != 2 {
		t.Errorf("ran %q, want the dry run and the real one", ran)
	}
}

func TestAnInstallWithAnInventoryOfThePersonsOwnKeepsAPassphraseTheDryRunDidNotShow(t *testing.T) {
	root, runs := hostProject(t, "a")
	custom := filepath.Join(t.TempDir(), "inventory")
	writeFile(t, custom, "[hosts]\na\n")
	t.Setenv("ANSIBLE_INVENTORY", custom)
	aDryRunThatEdits(t, runs, "mkdir -p ansible/inventory/host_vars && echo 'luks_passphrase: ENC[theirs]' >ansible/inventory/host_vars/a.sops.yaml")
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), "--project", root, "host", "install", "a")
	if err == nil || !strings.Contains(err.Error(), "ansible/inventory/host_vars/a.sops.yaml") {
		t.Errorf("got %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(root, "ansible", "inventory", "host_vars", "a.sops.yaml"))
	if err != nil || string(raw) != "luks_passphrase: ENC[theirs]\n" {
		t.Errorf("the file is %q, %v", raw, err)
	}
	if ran := playbookRuns(t, runs); len(ran) != 1 {
		t.Errorf("ran %q, want the dry run alone", ran)
	}
}
