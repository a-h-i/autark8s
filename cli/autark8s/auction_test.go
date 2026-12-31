// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

type processFeed string

func (f processFeed) RoundTrip(req *http.Request) (*http.Response, error) {
	switch f {
	case "offline":
		return nil, errors.New("fixture unavailable")
	case "interrupt":
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			return nil, err
		}
		if err = self.Signal(os.Interrupt); err != nil {
			return nil, err
		}
		<-req.Context().Done()
		return nil, req.Context().Err()
	case "interrupt between feeds":
		time.AfterFunc(500*time.Millisecond, func() { _ = syscall.Kill(os.Getpid(), syscall.SIGINT) })
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Last-Modified": {"Mon, 21 Dec 2026 02:29:02 GMT"}}, Body: io.NopCloser(strings.NewReader(`{"server":[]}`))}, nil
}

// The isolated child has no Go toolchain on PATH for TestMain.
func init() {
	if len(os.Args) > 3 && os.Args[1] == "--auction-child" {
		http.DefaultTransport = processFeed(os.Args[2])
		os.Args = append([]string{"autark8s", "hetzner", "auction"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
}

func TestAuctionProcess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile("../internal/hetzner/auction/testdata/replay/replay.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, args string
		code       int
		term       string
	}{
		{"ok", "list", 0, ""}, {"ok", "watch --once", 0, "0 scored"},
		{"offline", "list", 1, "fixture unavailable"}, {"offline", "watch --once", 1, "fixture unavailable"},
		{"ok", "watch --open-order -1", 1, "open-order"}, {"ok", "watch --open-order 9223372036854775808", 1, "open-order"},
		{"ok", "watch --open-order 1", 1, "could not open browser"},
		{"ok", "list --config missing", 1, "example"}, {"interrupt", "watch", 130, "autark8s: interrupted\n"},
		{"interrupt between feeds", "watch", 130, "autark8s: interrupted\n"},
	} {
		t.Run(tc.mode+" "+tc.args, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{"open", "xdg-open"} {
				tooltest.WriteProgram(t, filepath.Join(dir, name), "#!/bin/sh\nexit 17\n")
			}
			path := filepath.Join(dir, "hetzner-auction-watch")
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "config.toml"), []byte(strings.ReplaceAll(string(cfg), "userscript", "none")), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			args := append([]string{"--auction-child", tc.mode}, strings.Fields(tc.args)...)
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.Dir = dir
			cmd.Env = []string{"HOME=" + dir, "PATH=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_STATE_HOME=" + dir}
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || !strings.Contains(string(out), tc.term) {
				t.Fatalf("expected exit %d %q, got %v %q", tc.code, tc.term, err, out)
			}
			if tc.mode == "offline" && strings.HasPrefix(tc.args, "watch") {
				log, err := os.ReadFile(filepath.Join(path, "watch.log"))
				if err != nil || !strings.Contains(string(log), "FAILED") {
					t.Fatal(fmt.Sprint(err), string(log))
				}
			}
		})
	}
}
