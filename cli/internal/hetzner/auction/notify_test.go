// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlayerFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("CALLS", filepath.Join(dir, "calls"))
	if err := os.WriteFile(filepath.Join(dir, "player"), []byte("#!/bin/sh\necho play >> \"$CALLS\"\nexit 17\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	r := New(&out, &diagnostics, nil)
	r.Play = func(ctx context.Context, kind string, n int) error { return playBatch(ctx, "player", kind, n) }
	r.notify(t.Context(), nil, "hit", 5)
	if got := string(read(t, os.Getenv("CALLS"))); got != strings.Repeat("play\n", 5) || strings.Count(diagnostics.String(), "could not play sound") != 1 {
		t.Fatalf("calls=%q errors=%q", got, diagnostics.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := playBatch(ctx, "player", "hit", 5); err != context.Canceled {
		t.Fatal(err)
	}
	if got := string(read(t, os.Getenv("CALLS"))); got != strings.Repeat("play\n", 5) {
		t.Fatal(got)
	}
}
