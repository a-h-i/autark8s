// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestOffers(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stub := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "qemu-system-x86_64"), []byte("#!/bin/sh\n"+body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	stub(`echo 'name "ide-hd",'
echo 'name "ich9-ahci",'`)
	status, out, msg := cli("server", "offers")
	if status != 0 || msg != "" || strings.Count(out, "yes") != 2 || !strings.Contains(out, "no, its QEMU has no NVMe") {
		t.Fatal(status, out, msg)
	}
	stub("echo broken >&2; exit 1")
	status, out, msg = cli("server", "offers")
	if status != 0 || strings.Count(out, "not known") != 3 || !strings.Contains(msg, "broken") {
		t.Fatal(status, out, msg)
	}
	for _, words := range [][]string{{"server", "offers", ""}, {"server", "create", "--offer", ""}} {
		if names := tab(t, words...); !slices.Equal(names, []string{"single", "sata-pair", "nvme-pair"}) {
			t.Fatal(names)
		}
	}
}

func TestOfferDescriptions(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	for _, name := range []string{"single", "sata-pair", "nvme-pair"} {
		status, out, msg := cli("server", "offers", name, "--json")
		var d struct {
			CPU    string
			Memory int `json:"memory_gib"`
			Drives []protocol.Drive
		}
		if status != 0 || msg != "" || json.Unmarshal([]byte(out), &d) != nil || d.CPU != "Intel Core i5-9600K" || d.Memory != 16 {
			t.Fatal(status, out, msg)
		}
		n, kind := 2, protocol.DriveSSD
		if name == "single" {
			n = 1
		}
		if name == "nvme-pair" {
			kind = protocol.DriveNVMe
		}
		if len(d.Drives) != n {
			t.Fatal(out)
		}
		for _, drive := range d.Drives {
			if drive.Type != kind || drive.CapacityGiB != 64 {
				t.Fatal(out)
			}
		}
	}
}

func TestOrderOffer(t *testing.T) {
	requests := fakeEngine(t, answer(web))
	key := filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(key, []byte(web.SSHKeys[0]), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"server", "create", "-n", "dev", "--image", "/image", "--ssh-key", key, "--json", "--offer", "nvme-pair"}
	if status, _, msg := cli(append(args, "--description", "disk.json")...); status != 2 || !strings.Contains(msg, "--offer") || !strings.Contains(msg, "--description") {
		t.Fatal(status, msg)
	}
	if status, _, msg := cli(args...); status != 0 {
		t.Fatal(status, msg)
	}
	var spec protocol.ServerSpec
	if len(*requests) != 2 || json.Unmarshal([]byte((*requests)[1].body), &spec) != nil || strings.Count(string(spec.Description), `"nvme"`) != 2 {
		t.Fatal("missing NVMe pair")
	}
}
