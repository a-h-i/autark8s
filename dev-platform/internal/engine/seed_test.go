// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
)

// readISO reads an ISO 9660 file system's label and the files of its root folder, by their Rock Ridge names.
func readISO(t *testing.T, image []byte) (string, map[string][]byte) {
	t.Helper()
	if len(image) < 18*sector || string(image[16*sector+1:16*sector+6]) != "CD001" || image[16*sector] != 1 {
		t.Fatal("no primary volume descriptor at sector 16")
	}
	pvd := image[16*sector:]
	if size := binary.LittleEndian.Uint16(pvd[128:]); size != sector {
		t.Fatalf("a logical block of %d bytes", size)
	}
	label := strings.TrimRight(string(pvd[40:72]), " ")
	root := pvd[156:190]
	extent, length := binary.LittleEndian.Uint32(root[2:]), binary.LittleEndian.Uint32(root[10:])
	folder := image[extent*sector : extent*sector+length]
	files := map[string][]byte{}
	for at := 0; at < len(folder) && folder[at] != 0; at += int(folder[at]) {
		r := folder[at : at+int(folder[at])]
		nameLen := int(r[32])
		if r[25]&2 != 0 {
			continue
		}
		use := r[33+nameLen+(nameLen+1)%2:]
		name := ""
		for len(use) >= 4 && int(use[2]) <= len(use) && use[2] >= 4 {
			if string(use[:2]) == "NM" {
				name += string(use[5:use[2]])
			}
			use = use[use[2]:]
		}
		if name == "" {
			t.Fatalf("a file without a Rock Ridge name: %q", r[33:33+nameLen])
		}
		start, size := binary.LittleEndian.Uint32(r[2:]), binary.LittleEndian.Uint32(r[10:])
		if binary.BigEndian.Uint32(r[6:]) != start || binary.BigEndian.Uint32(r[14:]) != size {
			t.Fatalf("%s: the two byte orders of its extent disagree", name)
		}
		files[name] = image[start*sector : start*sector+size]
	}
	return label, files
}

// readSeed reads a seed drive's label, and its meta-data, the user-data after its first line, and network-config, as
// JSON.
func readSeed(t *testing.T, path string) (string, map[string]any, string, map[string]any, map[string]any) {
	t.Helper()
	image, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	label, files := readISO(t, image)
	if names := slices.Sorted(maps.Keys(files)); !slices.Equal(names, []string{"meta-data", "network-config", "user-data"}) {
		t.Fatalf("the seed holds %v", names)
	}
	first, rest, _ := bytes.Cut(files["user-data"], []byte("\n"))
	var meta, user, network map[string]any
	for _, f := range []struct {
		raw  []byte
		into *map[string]any
	}{{files["meta-data"], &meta}, {rest, &user}, {files["network-config"], &network}} {
		if err := json.Unmarshal(f.raw, f.into); err != nil {
			t.Fatalf("%s: %v", f.raw, err)
		}
	}
	return label, meta, string(first), user, network
}

func TestSeedHoldsWhatTheGuestNeeds(t *testing.T) {
	path := t.TempDir() + "/seed.iso"
	keys := []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIA one", "ssh-rsa AAAAB3NzaC1yc2E= two"}
	if err := os.WriteFile(path, seedImage(seedFiles(seedConfig{
		InstanceID: "srv-7f3a",
		Hostname:   "web-1",
		MAC:        "02:AB:00:00:00:01",
		Address:    netip.MustParsePrefix("198.51.100.10/24"),
		Gateway:    netip.MustParseAddr("198.51.100.1"),
		Resolver:   netip.MustParseAddr("9.9.9.9"),
		Keys:       keys,
	})), 0o600); err != nil {
		t.Fatal(err)
	}
	label, meta, first, user, network := readSeed(t, path)
	if label != "cidata" {
		t.Fatalf("labelled %q", label)
	}
	if meta["instance-id"] != "srv-7f3a" || meta["local-hostname"] != "web-1" {
		t.Fatalf("meta-data: %v", meta)
	}
	if first != "#cloud-config" {
		t.Fatalf("user-data starts with %q", first)
	}
	want := map[string]any{"name": "root", "ssh_authorized_keys": []any{keys[0], keys[1]}}
	if users, _ := user["users"].([]any); len(users) != 1 || fmt.Sprint(users[0]) != fmt.Sprint(want) || user["disable_root"] != false {
		t.Fatalf("user-data: %v", user)
	}
	uplink := network["ethernets"].(map[string]any)["uplink"].(map[string]any)
	got := fmt.Sprint(network["version"], uplink["match"], uplink["addresses"], uplink["routes"], uplink["nameservers"])
	if got != "2 map[macaddress:02:ab:00:00:00:01] [198.51.100.10/24] [map[to:0.0.0.0/0 via:198.51.100.1]] map[addresses:[9.9.9.9]]" {
		t.Fatalf("network-config: %s", got)
	}
}
