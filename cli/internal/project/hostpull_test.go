// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A host file as a person keeps it: comments, a storage block after the hardware, and one drive less than the server has.
const keptHostFile = `# The first server.
name: host-1
region: fsn1.hetzner
address: 198.51.100.10 # the main IP
libvirt_uri: qemu+ssh://root@198.51.100.10/system
reserve_mib: 16384
cpus: { exclusive: [6, 7], shared: [0, 1, 2, 3, 4, 5] }
hardware:
  memory_mib: 64081
  uplink:
    mac: "00:00:5e:00:53:54"
  drives:
    # The drive the system is on.
    - id: nvme-EXAMPLE_NVME_512GB_S0000001
      capacity_gib: 476
      type: nvme
      model: "EXAMPLE NVME 512GB"

storage:
  system: { on: nvme-EXAMPLE_NVME_512GB_S0000001, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: nvme-EXAMPLE_NVME_512GB_S0000001, encrypted: true }
`

func writeHostFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "topology", "hosts", "host-1.yaml")
	if err := writeNew(path, []byte(content)); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReplaceHardwareReplacesOnlyTheHardwareBlock(t *testing.T) {
	path := writeHostFile(t, keptHostFile)
	hw, err := ParseHardware(dedicatedServer)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := ReplaceHardware(path, hw)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"+     - id: ata-EXAMPLE_HDD_2TB_S0000001",
		"+       capacity_gib: 1863",
		"+       type: hdd",
		"+       model: \"EXAMPLE HDD 2TB\"",
		"+     - id: ata-EXAMPLE_HDD_2TB_S0000002",
		"+       capacity_gib: 1863",
		"+       type: hdd",
		"+       model: \"EXAMPLE HDD 2TB B\"",
		"-     # The drive the system is on.",
	}
	if !reflect.DeepEqual(changes, want) {
		t.Errorf("changes:\n%s\nwant:\n%s", strings.Join(changes, "\n"), strings.Join(want, "\n"))
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head := keptHostFile[:strings.Index(keptHostFile, "hardware:")]
	tail := keptHostFile[strings.Index(keptHostFile, "\nstorage:"):]
	if !strings.HasPrefix(string(got), head) || !strings.HasSuffix(string(got), tail) {
		t.Errorf("the lines around the hardware block changed:\n%s", got)
	}
	if !strings.Contains(string(got), "      model: \"EXAMPLE HDD 2TB B\"\n") {
		t.Errorf("the new drives are missing:\n%s", got)
	}
}

func TestReplaceHardwareWritesNothingWhenTheBlockMatches(t *testing.T) {
	hw, err := ParseHardware(dedicatedServer)
	if err != nil {
		t.Fatal(err)
	}
	path := writeHostFile(t, keptHostFile)
	if _, err := ReplaceHardware(path, hw); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	changes, err := ReplaceHardware(path, hw)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Errorf("changes on the second pull: %v", changes)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the file changed on the second pull")
	}
}

func TestReplaceHardwareRefusesAFileWithoutAHardwareBlock(t *testing.T) {
	content := strings.Replace(keptHostFile, "hardware:", "machine:", 1)
	path := writeHostFile(t, content)
	hw, _ := ParseHardware(dedicatedServer)
	if _, err := ReplaceHardware(path, hw); err == nil {
		t.Error("accepted a file without a hardware block")
	}
	if got, _ := os.ReadFile(path); string(got) != content {
		t.Error("the file changed")
	}
}

func TestHostFileGivesTheAddressOfAnExistingHost(t *testing.T) {
	path := writeHostFile(t, keptHostFile)
	root := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	got, address, err := HostFile(root, "host-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != path || address != "198.51.100.10" {
		t.Errorf("got %s %s", got, address)
	}
	if _, _, err := HostFile(root, "host-2"); err == nil {
		t.Error("found a host that has no file")
	}
}
