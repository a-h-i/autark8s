// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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
	if status != 0 || msg != "" || !strings.Contains(out, "DRIVES WORK HERE") || !strings.Contains(out, "--offer NAME --image IMAGE") || strings.Count(out, "yes") != 3 || !strings.Contains(out, "no, its QEMU has no NVMe") {
		t.Fatal(status, out, msg)
	}
	for line := range strings.Lines(out) {
		if len(strings.TrimSuffix(line, "\n")) > 80 {
			t.Errorf("over 80 columns: %s", line)
		}
	}
	table := strings.Join(strings.Fields(out), " ")
	for _, row := range []string{
		"single host setup 8 GiB 1 x 64 GiB SATA SSD",
		"cluster quickstart 32 GiB 1 x 120 GiB SATA SSD",
		"sata-pair disk mirror 8 GiB 2 x 64 GiB SATA SSD",
		"nvme-pair disk mirror 8 GiB 2 x 64 GiB NVMe",
	} {
		if !strings.Contains(table, row) {
			t.Errorf("missing %q in %s", row, out)
		}
	}
	stub("echo broken >&2; exit 1")
	status, out, msg = cli("server", "offers")
	if status != 0 || strings.Count(out, "not known") != 4 || !strings.HasPrefix(msg, "autark8s-dev: ") || strings.Contains(msg, "internal:") || !strings.Contains(msg, "broken") {
		t.Fatal(status, out, msg)
	}
	for _, words := range [][]string{{"server", "offers", ""}, {"server", "create", "--offer", ""}} {
		if names := tab(t, words...); !slices.Equal(names, []string{"single", "cluster", "sata-pair", "nvme-pair"}) {
			t.Fatal(names)
		}
	}
}

func TestOfferDescription(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	status, out, msg := cli("server", "offers", "cluster", "--json")
	var d struct{ CPU string }
	if status != 0 || msg != "" || json.Unmarshal([]byte(out), &d) != nil || d.CPU != "Intel Core i7-6700" {
		t.Fatal(status, out, msg)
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

func TestCancelledOfferProbe(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(signalled{signal: syscall.SIGINT})
	if status := run(ctx, []string{"server", "offers"}, io.Discard, io.Discard); status != 130 {
		t.Fatal(status)
	}
}
