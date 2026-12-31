// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package prove

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestMain(m *testing.M) { tooltest.Main(m) }

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// mirrored is the host m, whose system and volume group vms are on an array of the drives.
func mirrored(address string, drives ...string) topology.Host {
	return topology.Host{Name: "m", Address: address, VolumeGroups: []string{"data", "vms"}, Storage: &topology.Storage{
		Arrays:       map[string]topology.Array{"system": {Drives: drives}},
		System:       topology.Volume{On: "system"},
		VolumeGroups: map[string]topology.Volume{"data": {On: "ata-C"}, "vms": {On: "system"}},
	}}
}

// stub puts first on PATH a command name that runs script, and returns the file it may log to.
func stub(t *testing.T, name, script string) (log string) {
	t.Helper()
	bin := t.TempDir()
	log = filepath.Join(t.TempDir(), "log")
	tooltest.WriteProgram(t, filepath.Join(bin, name), "#!/bin/sh\nlog="+log+"\n"+script+"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// exitCode is the code of err's bare *exec.ExitError, or -1 for any other error.
func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) && err == error(exit) {
		return exit.ExitCode()
	}
	return -1
}

func TestMirrorReachesTheHostWithConnectionSharingOffAndFailsWithItsOwnExitCode(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "autark8s.yaml"), "", 0o644)
	log := stub(t, "ssh", `echo "$*" >"$log"; echo refused >&2; exit 255`)
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer

	err = Mirror(context.Background(), env, mirrored("192.0.2.7", "ata-A", "ata-B"), "", &out, &errOut)

	if exitCode(err) != 1 {
		t.Errorf("err %v, want a bare exit 1", err)
	}
	if !strings.Contains(out.String(), "FAIL: cannot read m over SSH: refused") {
		t.Errorf("out %q, err %q", out.String(), errOut.String())
	}
	raw, _ := os.ReadFile(log)
	if want := "-o ControlMaster=no -o ControlPath=none "; !strings.HasPrefix(string(raw), want) || !strings.Contains(string(raw), "root@192.0.2.7") {
		t.Errorf("ssh ran with %q, want it to start with %q", raw, want)
	}
}

func TestMirrorRefusesAHostWhoseAddressIsNotIPv4BeforeAnySSH(t *testing.T) {
	for _, address := range []string{"example.com", "192.0.2.7;id", "192.0.2.7.example.com"} {
		t.Run(address, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, "autark8s.yaml"), "", 0o644)
			log := stub(t, "ssh", `echo "$*" >"$log"; echo end`)
			env, err := tool.For(root)
			if err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer

			err = Mirror(context.Background(), env, mirrored(address, "ata-A", "ata-B"), "", &out, &errOut)

			if err == nil || !strings.Contains(out.String()+errOut.String(), "not an IPv4 address") {
				t.Errorf("err %v, out %q, err output %q, want a refusal that names the address", err, out.String(), errOut.String())
			}
			if raw, err := os.ReadFile(log); err == nil {
				t.Errorf("ssh ran: %.80q", raw)
			}
		})
	}
}

func TestPublicReplyGivesTheScriptTheCredentialsAndFailsWithItsOwnExitCode(t *testing.T) {
	log := stub(t, "curl", `echo "$KUBECONFIG $TALOSCONFIG" >"$log"; exit 7`)
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer

	err = PublicReply(context.Background(), env, "/run/k", "/run/t", "app.example.com", &out, &errOut)

	if exitCode(err) != 1 {
		t.Errorf("err %v, want a bare exit 1", err)
	}
	if !strings.Contains(out.String(), "FAIL: curl https://app.example.com/ did not connect") {
		t.Errorf("out %q, err %q", out.String(), errOut.String())
	}
	if raw, _ := os.ReadFile(log); string(raw) != "/run/k /run/t\n" {
		t.Errorf("curl saw KUBECONFIG and TALOSCONFIG as %q", raw)
	}
}
