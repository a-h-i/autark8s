// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConcurrentInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	path := filepath.Join(dir, "auction.toml")
	results := make(chan error, 2)
	for range 2 {
		go func() {
			cmd := Command()
			cmd.SetArgs([]string{"init", "--config", path})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			results <- cmd.Execute()
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || second == nil || !strings.Contains(second.Error(), path) || !strings.Contains(second.Error(), "exists") {
		t.Fatalf("want one success and one conflict at %s, got %v and %v", path, first, second)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "auction.toml" {
		t.Fatalf("expected only the config, got %v, %v", entries, err)
	}
	for name, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s permissions = %04o, want %04o", name, got, want)
		}
	}
}
