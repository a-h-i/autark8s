// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestSwitchGuard(t *testing.T) {
	for _, op := range []string{"save", "delete"} {
		for _, change := range []string{"unchanged", "edited", "replaced", "symlink", "alias", "directory"} {
			t.Run(op+"/"+change, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "blue.yaml")
				write := func(path, s string) {
					t.Helper()
					if err := os.WriteFile(path, []byte(s), 0640); err != nil {
						t.Fatal(err)
					}
				}
				write(path, "original")
				f, err := HoldFile(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := f.Prepare(); err != nil {
					t.Fatal(err)
				}
				switch change {
				case "edited":
					write(path, "edited")
				case "replaced":
					write(path+".other", "original")
					err = os.Rename(path+".other", path)
				case "symlink":
					if err = os.Rename(path, path+".real"); err == nil {
						err = os.Symlink(path+".real", path)
					}
				case "alias":
					err = os.Link(path, path+".alias")
				case "directory":
					if err = os.Rename(path, path+".real"); err == nil {
						err = os.Mkdir(path, 0700)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
				before, err := os.Lstat(path)
				if err != nil {
					t.Fatal(err)
				}
				if op == "save" {
					err = f.replace([]byte("saved"))
				} else {
					err = f.Remove()
				}
				after, stat := os.Lstat(path)
				if change == "unchanged" {
					if err != nil {
						t.Fatal(err)
					}
					if op == "delete" {
						if !os.IsNotExist(stat) {
							t.Fatal(stat)
						}
						return
					}
					raw, _ := os.ReadFile(path)
					if string(raw) != "saved" || after.Mode() != before.Mode() {
						t.Fatal("wrong content or permissions")
					}
					return
				}
				if err == nil || stat != nil || !os.SameFile(before, after) {
					t.Fatalf("concurrent change lost: %v %v", err, stat)
				}
			})
		}
	}
}

func TestSwitchRouting(t *testing.T) {
	root := t.TempDir()
	path, err := AddVSwitch(root, VSwitch{Name: "blue"})
	if err != nil {
		t.Fatal(err)
	}
	mask, v6 := 29, 64
	a := topology.Subnet{IP: "192.0.2.0", Mask: &mask, Gateway: "192.0.2.1"}
	b := topology.Subnet{IP: "192.0.2.8", Mask: &mask, Gateway: "192.0.2.9"}
	ipv6 := topology.Subnet{IP: "2001:db8::", Mask: &v6, Gateway: "2001:db8::1"}
	d, err := ReadSwitch(root, "blue")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err = d.Refresh(io.Discard, 4012, []topology.Subnet{ipv6, a, b}); err != nil {
		t.Fatal(err)
	}
	if err = d.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err = d.Save(42); err != nil {
		t.Fatal(err)
	}
	next, err := ReadSwitch(root, "blue")
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	b.Gateway = "192.0.2.10"
	var out strings.Builder
	if _, err = next.Refresh(&out, 4012, []topology.Subnet{b, ipv6}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "192.0.2.8/29 routing table 211 -> 210") || !strings.Contains(out.String(), b.Gateway) {
		t.Fatal(out.String())
	}
	if err = next.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err = next.Save(42); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), fmt.Sprintf("gateway: %s", b.Gateway)) {
		t.Fatal(string(raw))
	}
}

func TestSwitchClaimCollision(t *testing.T) {
	for _, edit := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "blue.yaml")
		if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		f, err := HoldFile(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = f.Prepare(); err != nil {
			t.Fatal(err)
		}
		old := filepath.Join(f.dir, "original")
		if err = os.Rename(path, old); err != nil {
			t.Fatal(err)
		}
		for file, content := range map[string]string{path: "replacement", filepath.Join(f.dir, "new"): "staged"} {
			if err = os.WriteFile(file, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		want := "original"
		if edit {
			want = "edited"
			if err = os.WriteFile(old, []byte(want), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err = f.finishClaim(old, filepath.Join(f.dir, "new"), true); err == nil || !strings.Contains(err.Error(), old) {
			t.Fatalf("expected recovery path: %v", err)
		}
		for file, content := range map[string]string{path: "replacement", old: want} {
			raw, err := os.ReadFile(file)
			if err != nil || string(raw) != content {
				t.Fatalf("%s: %s %v", file, raw, err)
			}
		}
	}
}

func TestSwitchChangedClaim(t *testing.T) {
	for _, change := range []string{"edited", "replaced"} {
		for _, op := range []string{"save", "delete"} {
			t.Run(op+"/"+change, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "blue.yaml")
				write := func(path, data string) {
					t.Helper()
					if err := os.WriteFile(path, []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
				}
				write(path, "original")
				f, err := HoldFile(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err = f.Prepare(); err != nil {
					t.Fatal(err)
				}
				staged := filepath.Join(f.dir, "new")
				if op == "save" {
					write(staged, "staged")
				}
				if err = f.check(path); err != nil {
					t.Fatal(err)
				}
				want := "original"
				if change == "edited" {
					want = "edited"
					write(path, want)
				} else {
					write(path+".replacement", want)
					if err = os.Rename(path+".replacement", path); err != nil {
						t.Fatal(err)
					}
				}
				before, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				old := filepath.Join(f.dir, "original")
				if err = os.Rename(path, old); err != nil {
					t.Fatal(err)
				}
				if err = f.finishClaim(old, staged, op == "save"); err == nil || !strings.Contains(err.Error(), "changed") {
					t.Fatalf("expected change refusal, got %v", err)
				}
				after, err := os.Stat(path)
				if err != nil || !os.SameFile(before, after) {
					t.Fatalf("lost replacement: %v", err)
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Fatalf("restored %q, %v", got, err)
				}
			})
		}
	}
}

func TestSubnetGatewayWithAZoneIsRefused(t *testing.T) {
	mask := 64
	for _, gateway := range []string{"fe80::1%eth0", "fe80::1%x\x1b[2J", "fe80::1%x }\nextra: { injected: yes"} {
		if err := topology.CheckSubnets([]topology.Subnet{{IP: "2001:db8::", Mask: &mask, Gateway: gateway}}); err == nil {
			t.Errorf("gateway %q was accepted", gateway)
		}
	}
	if err := topology.CheckSubnets([]topology.Subnet{{IP: "2001:db8::", Mask: &mask, Gateway: "fe80::1"}}); err != nil {
		t.Errorf("gateway without a zone: %v", err)
	}
}

func TestAVSwitchFileHasAVLANInTheRange(t *testing.T) {
	for vlan, ok := range map[int]bool{3999: false, 4000: true, 4091: true, 4092: false} {
		root := t.TempDir()
		path := filepath.Join(root, "topology", "vswitches", "blue.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, fmt.Appendf(nil, "name: blue\nvlan: %d\nclusters: {}\n", vlan), 0600); err != nil {
			t.Fatal(err)
		}
		d, err := ReadSwitch(root, "blue")
		if err == nil {
			d.Close()
		}
		if ok && err != nil || !ok && (err == nil || err.Error() != path+": invalid vlan") {
			t.Errorf("vlan %d: %v", vlan, err)
		}
	}
}
