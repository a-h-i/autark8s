// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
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
	if status != 0 || msg != "" || !strings.Contains(out, "DRIVES WORK HERE") || !strings.Contains(out, "--offer NAME --image IMAGE") || strings.Count(out, "yes") != 2 || !strings.Contains(out, "no, its QEMU has no NVMe") {
		t.Fatal(status, out, msg)
	}
	stub("echo broken >&2; exit 1")
	status, out, msg = cli("server", "offers")
	if status != 0 || strings.Count(out, "not known") != 3 || !strings.HasPrefix(msg, "autark8s-dev: ") || strings.Contains(msg, "internal:") || !strings.Contains(msg, "broken") {
		t.Fatal(status, out, msg)
	}
	for _, words := range [][]string{{"server", "offers", ""}, {"server", "create", "--offer", ""}} {
		if names := tab(t, words...); !slices.Equal(names, []string{"single", "sata-pair", "nvme-pair"}) {
			t.Fatal(names)
		}
	}
}

func TestOfferDescription(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	status, out, msg := cli("server", "offers", "single", "--json")
	var d struct{ CPU string }
	if status != 0 || msg != "" || json.Unmarshal([]byte(out), &d) != nil || d.CPU != "Intel Core i5-9600K" {
		t.Fatal(status, out, msg)
	}
}

func TestAnotherOfferNeedsAnotherName(t *testing.T) {
	existing := web
	existing.Name = "server"
	const refusal = "remove it first to make it again"
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			answer(protocol.ServerList{Servers: []protocol.Server{existing}})(w, r)
			return
		}
		w.WriteHeader(http.StatusConflict)
		answer(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeConflict, Source: protocol.SourceEngine, Message: refusal}})(w, r)
	})
	args := []string{"server", "create", "-n", "dev", "--image", existing.Image, "--offer", "sata-pair"}
	if status, _, msg := cli(args...); status != 1 || !strings.Contains(msg, "give --name to make another") || strings.Contains(msg, "remove") {
		t.Fatal(status, msg)
	}
	if status, _, msg := cli(append(args, "--name", "server")...); status != 1 || !strings.Contains(msg, refusal) {
		t.Fatal(status, msg)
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
