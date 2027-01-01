// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// pullProject is a project with host-1 as a person keeps it, changed by the pairs of old and new text, and an ssh on PATH that
// prints the hardware of the server at 198.51.100.10 only.
func pullProject(t *testing.T, oldnew ...string) (root, file string) {
	t.Helper()
	testdata := filepath.Join("..", "..", "..", "internal", "project", "testdata")
	server, err := filepath.Abs(filepath.Join(testdata, "hardware-dedicated.txt"))
	if err != nil {
		t.Fatal(err)
	}
	kept := readFile(t, filepath.Join(testdata, "host-kept.yaml"))
	for i := 0; i < len(oldnew); i += 2 {
		if !strings.Contains(kept, oldnew[i]) {
			t.Fatalf("the host file does not hold %q", oldnew[i])
		}
		kept = strings.Replace(kept, oldnew[i], oldnew[i+1], 1)
	}
	root = t.TempDir()
	file = filepath.Join(root, "topology", "hosts", "host-1.yaml")
	write(t, filepath.Join(root, "autark8s.yaml"), "{}\n", 0o644)
	write(t, file, kept, 0o644)
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, "ssh"), "#!/bin/sh\ntouch "+filepath.Join(root, "asked")+"\ncase \"$*\" in *root@198.51.100.10*) ;; *) exit 255 ;; esac\ncat >/dev/null\ncat '"+server+"'\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return root, file
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// dataOf is the content of a YAML file.
func dataOf(t *testing.T, path string) map[string]any {
	t.Helper()
	file, err := yamledit.Parse([]byte(readFile(t, path)))
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := file.Docs()[0].Decode(&data); err != nil {
		t.Fatal(err)
	}
	return data
}

// serverHardware is what the server of pullProject has.
var serverHardware = map[string]any{
	"memory_mib": 64081,
	"uplink":     map[string]any{"mac": "00:00:5e:00:53:54", "prefix": 26, "gateway": "198.51.100.1"},
	"drives": []any{
		map[string]any{"id": "ata-EXAMPLE_HDD_2TB_S0000001", "capacity_gib": 1863, "type": "hdd", "model": "EXAMPLE HDD 2TB"},
		map[string]any{"id": "ata-EXAMPLE_HDD_2TB_S0000002", "capacity_gib": 1863, "type": "hdd", "model": "EXAMPLE HDD 2TB B"},
		map[string]any{"id": "nvme-EXAMPLE_NVME_512GB_S0000001", "capacity_gib": 476, "type": "nvme", "model": "EXAMPLE NVME 512GB"},
	},
}

func TestPullReplacesTheHardwareAndKeepsTheRest(t *testing.T) {
	for name, change := range map[string][]string{
		"as it was added":           nil,
		"a misspelt field":          {"region:", "regoin:"},
		"a comment before storage":  {"\nstorage:", "\n# How the drives are used.\nstorage:"},
		"an empty list of drives":   {readBetween(t, "  drives:\n", "storage:"), "  drives: []\n"},
		"a drive that is commented": {"    # The drive the system is on.\n", "# - id: ata-EXAMPLE_HDD_1TB_S0000009\n#   capacity_gib: 931\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root, file := pullProject(t, change...)
			if err := os.Chmod(file, 0o600); err != nil {
				t.Fatal(err)
			}
			want := dataOf(t, file)
			want["hardware"] = serverHardware
			out, err := runHost(t, "--project", root, "host", "pull", "host-1")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := dataOf(t, file); !reflect.DeepEqual(got, want) {
				t.Errorf("got %v\nwant %v", got, want)
			}
			text := readFile(t, file)
			for _, comment := range []string{"# The first server.", "# the main IP"} {
				if !strings.Contains(text, comment) {
					t.Errorf("the comment %q is gone:\n%s", comment, text)
				}
			}
			if name == "a comment before storage" && !strings.Contains(text, "# How the drives are used.\nstorage:") {
				t.Errorf("the comment of storage is gone:\n%s", text)
			}
			if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("the mode is %v, %v", info.Mode(), err)
			}
			for _, line := range []string{"changed topology/hosts/host-1.yaml\n", "\n+     - id: ata-EXAMPLE_HDD_2TB_S0000001\n", "\n+     gateway: 198.51.100.1\n"} {
				if !strings.Contains(out, line) {
					t.Errorf("the output lacks %q:\n%s", line, out)
				}
			}
			if strings.Contains(out, "libvirt_uri") {
				t.Errorf("the output has a line that did not change:\n%s", out)
			}

			again, err := runHost(t, "--project", root, "host", "pull", "host-1")
			if err != nil || !strings.HasSuffix(again, "the hardware block of topology/hosts/host-1.yaml matches the server\n") {
				t.Errorf("the second pull: %v\n%s", err, again)
			}
			if now := readFile(t, file); now != text {
				t.Errorf("the second pull changed the file:\n%s", now)
			}
		})
	}
}

// readBetween is the text of the kept host file from the first mark up to the second.
func readBetween(t *testing.T, from, to string) string {
	t.Helper()
	text := readFile(t, filepath.Join("..", "..", "..", "internal", "project", "testdata", "host-kept.yaml"))
	return text[strings.Index(text, from):strings.Index(text, to)]
}

func TestPullWritesTheHardwareAndThenReportsPoolsThatDoNotMatch(t *testing.T) {
	root, file := pullProject(t, "exclusive: [6, 7]", "exclusive: []")
	out, err := runHost(t, "--project", root, "host", "pull", "host-1")
	if want := "topology/hosts/host-1.yaml: the CPU pools don't match the server: the server's 6-7 are in no pool; edit cpus.exclusive and cpus.shared"; err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("got %v, want %s", err, want)
	}
	if got := dataOf(t, file); !reflect.DeepEqual(got["hardware"], serverHardware) || !strings.Contains(out, "changed topology/hosts/host-1.yaml\n") {
		t.Errorf("the block was not written, or not reported: %v\n%s", got, out)
	}
}

// Each refusal is made before the server is asked, and leaves the file as it was.
func TestPullRefusesBeforeItAsksTheServer(t *testing.T) {
	for name, c := range map[string]struct {
		change []string
		host   string
		want   string
	}{
		"a name no host can have": {nil, "../x", `"../x" is not a host's name: lower-case letters, digits and dashes, starting with a letter`},
		"no file":                 {nil, "host-2", "no host file for host-2: topology/hosts/host-2.yaml"},
		"another name, told alone": {[]string{"name: host-1", "name: Host-1", "region:", "regoin:"}, "host-1",
			"topology/hosts/host-1.yaml: name is Host-1, but the file is host-1.yaml: correct the one that is wrong"},
		"no name, told alone": {[]string{"name: host-1\n", "", "region:", "regoin:"}, "host-1",
			"topology/hosts/host-1.yaml: it has no name, and the file is host-1.yaml: add name: host-1"},
		"an address that is not IPv4": {[]string{"address: 198.51.100.10", "address: host-1.example.com"}, "host-1",
			"topology/hosts/host-1.yaml:\n  - at '/address': invalid ipv4 format"},
		"no pools of CPUs": {[]string{"cpus: { exclusive: [6, 7], shared: [0, 1, 2, 3, 4, 5] }\n", ""}, "host-1",
			"topology/hosts/host-1.yaml:\n  - at '': missing property 'cpus'"},
	} {
		t.Run(name, func(t *testing.T) {
			root, file := pullProject(t, c.change...)
			before := readFile(t, file)
			if _, err := runHost(t, "--project", root, "host", "pull", c.host); err == nil || err.Error() != c.want {
				t.Errorf("got %v, want %s", err, c.want)
			}
			if _, err := os.Stat(filepath.Join(root, "asked")); err == nil {
				t.Error("the server was asked")
			}
			if readFile(t, file) != before {
				t.Error("the file changed")
			}
		})
	}
}

func TestPullRefusesAFileWithoutOneHardwareBlock(t *testing.T) {
	for name, c := range map[string]struct {
		change []string
		want   string
	}{
		"none": {[]string{"hardware:", "machine:"}, "topology/hosts/host-1.yaml: no hardware block"},
		"two":  {[]string{"storage:", "hardware: { memory_mib: 1 }\nstorage:"}, "topology/hosts/host-1.yaml: invalid YAML near line 18"},
	} {
		root, file := pullProject(t, c.change...)
		before := readFile(t, file)
		if _, err := runHost(t, "--project", root, "host", "pull", "host-1"); err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
		if readFile(t, file) != before {
			t.Errorf("%s: the file changed", name)
		}
	}
}

// The block is compared by what it states, so one that a person laid out or commented on stays.
func TestPullLeavesABlockThatStatesWhatTheServerHas(t *testing.T) {
	root, file := pullProject(t, readBetween(t, "hardware:", "storage:"), "hardware: # Read by hand.\n"+
		"  uplink: { gateway: 198.51.100.1, prefix: 26, mac: '00:00:5e:00:53:54' }\n"+
		"  memory_mib: 64081\n"+
		"\n"+
		"  drives:\n"+
		"    - { id: ata-EXAMPLE_HDD_2TB_S0000001, capacity_gib: 1863, type: hdd, model: \"EXAMPLE HDD 2TB\" }\n"+
		"    - { id: ata-EXAMPLE_HDD_2TB_S0000002, capacity_gib: 1863, type: hdd, model: \"EXAMPLE HDD 2TB B\" }\n"+
		"    - { id: nvme-EXAMPLE_NVME_512GB_S0000001, capacity_gib: 476, type: nvme, model: \"EXAMPLE NVME 512GB\" }\n")
	before := readFile(t, file)
	out, err := runHost(t, "--project", root, "host", "pull", "host-1")
	if want := "the hardware block of topology/hosts/host-1.yaml matches the server\n"; err != nil || !strings.HasSuffix(out, want) || strings.Contains(out, "changed") {
		t.Errorf("%v\n%s", err, out)
	}
	if now := readFile(t, file); now != before {
		t.Errorf("the file changed:\n%s", now)
	}
}

const hostFileWarning = "warning: this command does not use what is wrong in topology/hosts/%s.yaml: run `autark8s check`\n"

func TestPullWarnsOfAFaultItDoesNotUse(t *testing.T) {
	root, _ := pullProject(t, "region:", "regoin:")
	out, err := runHost(t, "--project", root, "host", "pull", "host-1")
	if err != nil || strings.Count(out, "warning:") != 1 || !strings.Contains(out, fmt.Sprintf(hostFileWarning, "host-1")) {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestPullRefusesAnAddressOfACopiedHostFileBeforeSSHAndSops(t *testing.T) {
	root, file := pullProject(t)
	before := readFile(t, file)
	write(t, filepath.Join(root, "topology/hosts/host-2.yaml"), before, 0o644)
	bin := t.TempDir()
	tooltest.WriteProgram(t, filepath.Join(bin, "sops"), "#!/bin/sh\ntouch "+filepath.Join(root, "decrypted")+"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := runHost(t, "--project", root, "host", "pull", "host-1")
	if err == nil || !strings.Contains(err.Error(), "topology/hosts/host-2.yaml: address 198.51.100.10 is also that of the host host-1") {
		t.Errorf("got %v", err)
	}
	for _, marker := range []string{"asked", "decrypted"} {
		if _, err := os.Stat(filepath.Join(root, marker)); !os.IsNotExist(err) {
			t.Errorf("%s: %v", marker, err)
		}
	}
	if now := readFile(t, file); now != before {
		t.Errorf("the file changed:\n%s", now)
	}
}
