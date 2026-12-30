// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// stubSOPS puts a sops on PATH that runs the shell line.
func stubSOPS(t *testing.T, line string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "sops"), []byte("#!/bin/sh\n"+line+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

var starter = project.Host{Name: "host-1", Region: "fsn1.hetzner", Address: "198.51.100.10", CPUs: project.CPUsUpTo(4), Hardware: project.Hardware{MemoryMiB: 65536}}

func TestANewHostIsWrittenWithItsPassphraseAndNeverOverAnother(t *testing.T) {
	stubSOPS(t, "echo 'luks_passphrase: ENC[x]'")
	root := t.TempDir()
	added, err := Open(root).AddHost(starter)
	if err != nil {
		t.Fatal(err)
	}
	path, passphrase, err := added.Save(context.Background(), tooltest.Env(t, root))
	if err != nil || path != filepath.Join(root, "topology/hosts/host-1.yaml") || passphrase.Status != project.PassphraseCreated {
		t.Fatalf("%s, %+v, %v", path, passphrase, err)
	}
	text, _ := os.ReadFile(path)
	for _, line := range []string{"name: host-1", "region: fsn1.hetzner", "address: 198.51.100.10", "libvirt_uri: qemu+ssh://root@198.51.100.10/system", "  shared: [0, 1, 2, 3]", "  memory_mib: 65536"} {
		if !strings.Contains(string(text), line+"\n") {
			t.Errorf("no line %q in:\n%s", line, text)
		}
	}
	if _, err := os.Stat(filepath.Join(root, project.HostVarsSecrets("host-1"))); err != nil {
		t.Error(err)
	}
	if _, err := Open(root).AddHost(starter); !errors.Is(err, project.ErrExists) {
		t.Errorf("a second one: got %v, want ErrExists", err)
	}
	if _, _, err := added.Save(context.Background(), tooltest.Env(t, root)); !errors.Is(err, project.ErrExists) {
		t.Errorf("a file that appeared meanwhile: got %v, want ErrExists", err)
	}
}

func TestAHostThatCantHaveItsPassphraseIsNotWritten(t *testing.T) {
	stubSOPS(t, "echo 'no matching creation rules found' >&2; exit 1")
	root := t.TempDir()
	added, err := Open(root).AddHost(starter)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := added.Save(context.Background(), tooltest.Env(t, root)); err == nil || !strings.Contains(err.Error(), "admin add") {
		t.Errorf("got %v", err)
	}
	for _, rel := range []string{"topology/hosts/host-1.yaml", project.HostVarsSecrets("host-1")} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("%s was written", rel)
		}
	}
}

func TestAddHostRefusesANameOrAnAddressNoHostCanHave(t *testing.T) {
	for name, c := range map[string]struct {
		want   string
		change func(*project.Host)
	}{
		"a name with a capital": {`"Host-1" is not a host's name`, func(h *project.Host) { h.Name = "Host-1" }},
		"a name with a slash":   {`"../x" is not a host's name`, func(h *project.Host) { h.Name = "../x" }},
		"an IPv6 address":       {`"2001:db8::1" is not an IPv4 address`, func(h *project.Host) { h.Address = "2001:db8::1" }},
		"a host name":           {`"host.example.com" is not an IPv4 address`, func(h *project.Host) { h.Address = "host.example.com" }},
	} {
		h := starter
		c.change(&h)
		if _, err := Open(t.TempDir()).AddHost(h); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

const soundHost = `name: a
region: fsn1.hetzner
address: 192.0.2.1
libvirt_uri: qemu+ssh://root@192.0.2.1/system
reserve_mib: 1024
cpus: { exclusive: [], shared: [0] }
` + "hardware:\n  memory_mib: 2048\n"

func openHost(t *testing.T, text string) (*Project, *Host, string) {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "topology/hosts/a.yaml", text)
	p := Open(root)
	h, err := p.Host("a")
	if err != nil {
		t.Fatal(err)
	}
	return p, h, filepath.Join(root, "topology/hosts/a.yaml")
}

func TestSetHardwareComparesTheDataAndNotItsLayout(t *testing.T) {
	hw := project.Hardware{MemoryMiB: 2048, Uplink: project.Uplink{MAC: "10:20:30:40:50:10", Prefix: 26}, Drives: []project.Drive{{ID: "d", CapacityGiB: 1, Type: "ssd", Model: "1e3"}}}
	const same = `hardware: { drives: [{ model: '1e3', type: ssd, capacity_gib: 1, id: "d" }], uplink: { prefix: 26, mac: "10:20:30:40:50:10" }, memory_mib: 2048 } # read by hand`
	head := soundHost[:strings.Index(soundHost, "hardware:")]
	for name, c := range map[string]struct {
		block   string
		changed bool
	}{
		"the same in another layout":     {same, false},
		"another memory":                 {strings.Replace(same, "2048", "2049", 1), true},
		"a field no host has":            {strings.Replace(same, "memory_mib", "cores: 4, memory_mib", 1), true},
		"a MAC that is read as a number": {strings.Replace(same, `"10:20:30:40:50:10"`, "10", 1), true},
		"a block that is empty":          {"hardware:", true},
	} {
		_, h, path := openHost(t, head+c.block+"\n")
		change, err := h.SetHardware(hw)
		if err != nil || change.Changed() != c.changed {
			t.Errorf("%s: changed %t, %v", name, change.Changed(), err)
			continue
		}
		if err := h.Save(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		text, _ := os.ReadFile(path)
		if !c.changed {
			if string(text) != head+c.block+"\n" {
				t.Errorf("%s: the file was written:\n%s", name, text)
			}
			continue
		}
		// Ansible reads YAML 1.1, where a bare 10:20:30:40:50:10 is a number.
		if !strings.Contains(string(text), "'10:20:30:40:50:10'") || !strings.Contains(string(text), "'1e3'") {
			t.Errorf("%s: a text is not quoted:\n%s", name, text)
		}
		again, err := h.SetHardware(hw)
		if err != nil || again.Changed() {
			t.Errorf("%s: the second time: changed %t, %v", name, again.Changed(), err)
		}
	}
}

func TestSetHardwareRefusesHardwareThatBreaksARuleOrIsReadElsewhere(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		hw   project.Hardware
		want string
	}{
		"no memory": {soundHost, project.Hardware{}, "at '/hardware/memory_mib': minimum"},
		"no block":  {strings.Replace(soundHost, "hardware:", "machine:", 1), project.Hardware{MemoryMiB: 1}, "topology/hosts/a.yaml: no hardware block"},
		"an anchor that another field reads": {strings.Replace(soundHost, "hardware:", "hardware: &hw", 1) + "dns: *hw\n", project.Hardware{MemoryMiB: 1},
			"topology/hosts/a.yaml: cannot change a value that an alias or a merge also reads"},
	} {
		_, h, path := openHost(t, c.text)
		if _, err := h.SetHardware(c.hw); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
		if err := h.Save(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if text, _ := os.ReadFile(path); string(text) != c.text {
			t.Errorf("%s: the file changed", name)
		}
	}
}

// A field that is read is refused for its faults; any other is named in the warning, and the replaced hardware in neither.
func TestAHostsUnusedFaultsAreWarnedAboutAndStopNoSave(t *testing.T) {
	text := strings.NewReplacer("region:", "regoin:", "memory_mib: 2048", "memory_mib: none").Replace(soundHost)
	p, h, path := openHost(t, text)
	if _, err := h.Read("address"); err != nil {
		t.Errorf("the address: %v", err)
	}
	if _, err := h.SetHardware(project.Hardware{MemoryMiB: 1}); err != nil {
		t.Fatal(err)
	}
	if want := "warning: this command does not use what is wrong in topology/hosts/a.yaml: run `autark8s check`"; p.Elsewhere() != want {
		t.Errorf("the warning is %q, want %q", p.Elsewhere(), want)
	}
	if err := h.Save(); err != nil {
		t.Error(err)
	}
	if now, _ := os.ReadFile(path); !strings.Contains(string(now), "memory_mib: 1\n") {
		t.Errorf("not saved:\n%s", now)
	}
	p, h, _ = openHost(t, strings.Replace(soundHost, "memory_mib: 2048", "memory_mib: none", 1))
	if _, err := h.SetHardware(project.Hardware{MemoryMiB: 1}); err != nil || p.Elsewhere() != "" {
		t.Errorf("only the replaced hardware is wrong: %v, warning %q", err, p.Elsewhere())
	}
	_, h, _ = openHost(t, strings.Replace(soundHost, "192.0.2.1\n", "nowhere\n", 1))
	if _, err := h.Read("address"); err == nil || err.Error() != "topology/hosts/a.yaml:\n  - at '/address': invalid ipv4 format" {
		t.Errorf("a faulty address: %v", err)
	}
}

func TestAHostsFileThatChangedIsNeitherSavedNorDeleted(t *testing.T) {
	const changed = "topology/hosts/a.yaml changed during operation"
	_, h, path := openHost(t, soundHost)
	if _, err := h.SetHardware(project.Hardware{MemoryMiB: 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(soundHost+"# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for what, do := range map[string]func() error{"save": h.Save, "delete": h.Delete} {
		if err := do(); err == nil || err.Error() != changed {
			t.Errorf("%s: got %v, want %s", what, err, changed)
		}
	}
	if text, _ := os.ReadFile(path); string(text) != soundHost+"# mine\n" {
		t.Errorf("the file is now:\n%s", text)
	}
	_, h, path = openHost(t, soundHost)
	if err := h.Delete(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("not deleted: %v", err)
	}
	if err := h.Delete(); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestHostRefusesWhatIsNotOneYAMLDocument(t *testing.T) {
	for text, want := range map[string]string{
		"name: a\n---\nname: a\n": "topology/hosts/a.yaml: expected one YAML document",
		"name: a\nspare: [":       "topology/hosts/a.yaml: invalid YAML near line 3",
		"name: b\nregoin: x\n":    "topology/hosts/a.yaml: name is b, but the file is a.yaml: correct the one that is wrong",
	} {
		root := t.TempDir()
		writeFile(t, root, "topology/hosts/a.yaml", text)
		if _, err := Open(root).Host("a"); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", text, err, want)
		}
	}
}
