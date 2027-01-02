// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/openssh/opensshtest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

func TestReadingHardwareTurnsConnectionSharingOff(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "args")
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), "#!/bin/sh\necho \"$*\" >"+log+"\nexit 1\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, _, _ = ReadHardware(context.Background(), "192.0.2.7", io.Discard)
	args, _ := os.ReadFile(log)
	if !strings.HasPrefix(string(args), "-o ControlMaster=no -o ControlPath=none root@192.0.2.7 ") {
		t.Errorf("arguments %q", args)
	}
}

// The script runs as it does on a server, on a folder of links in place of /dev/disk/by-id.
func TestAWholeDriveWithPartInItsNameKeepsTheName(t *testing.T) {
	root := t.TempDir()
	links := filepath.Join(root, "dev", "disk", "by-id")
	if err := os.MkdirAll(links, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"ata-partner_123": "sda", "ata-partner_123-part1": "sda1", "wwn-0x5000": "sda", "wwn-0x5000-part1": "sda1",
	} {
		if err := os.Symlink("../../"+target, filepath.Join(links, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, program := range []string{"lscpu", "lsblk", "ip"} {
		tooltest.WriteProgram(t, filepath.Join(root, program), "#!/bin/sh\n")
	}
	sh := exec.Command("sh", "-s")
	sh.Stdin = strings.NewReader(strings.ReplaceAll(hardwareScript, "/dev/disk/by-id", links))
	sh.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := sh.Output()
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(out), "== by-id\n")
	section, _, _ = strings.Cut(section, "== ")
	found, err := drives(`{"blockdevices":[{"name":"sda","size":1073741824,"type":"disk"}]}`, section)
	if err != nil {
		t.Fatal(err)
	}
	if found[0].ID != "ata-partner_123" {
		t.Errorf("the drive is named %q", found[0].ID)
	}
}

func TestReadHardwareKeepsTheLastBytesWithALingeringProxy(t *testing.T) {
	opensshtest.Proxy(t, `cat >/dev/null
head -c 1048576 /dev/zero | tr '\000' x
echo
cat testdata/hardware-dedicated.txt`)
	hw, cpus, err := ReadHardware(t.Context(), "198.51.100.10", io.Discard)
	if err != nil || hw.Uplink.Prefix != 26 || !slices.Equal(cpus, CPUsUpTo(8)) {
		t.Errorf("hardware %+v, CPUs %v, error %v", hw, cpus, err)
	}
}

func TestReadHardwareKeepsTheSSHFailureWithALingeringProxy(t *testing.T) {
	opensshtest.Proxy(t, "echo 'Connection refused' >&2\nexit 7")
	var stderr strings.Builder
	_, _, err := ReadHardware(t.Context(), "198.51.100.10", &stderr)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || stderr.String() != "Connection refused\n" {
		t.Errorf("got %v and %q, want exit 7 and the ssh error", err, stderr.String())
	}
}
