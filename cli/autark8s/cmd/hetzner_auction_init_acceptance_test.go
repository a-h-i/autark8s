// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func auctionInitAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("expected %q absent, got %v", path, err)
	}
}

func TestAuctionInitCreatesSample(t *testing.T) {
	sample := auctionRead(t, "../../internal/hetzner/auction/hetzner-auction-watch.example.toml")
	for _, where := range []string{"xdg", "home", "custom"} {
		t.Run(where, func(t *testing.T) {
			a := newAuction(t, "")
			fallback := filepath.Join(os.Getenv("HOME"), ".config", "hetzner-auction-watch", "config.toml")
			path := a.config
			args := []string{"init"}
			switch where {
			case "home":
				t.Setenv("XDG_CONFIG_HOME", "")
				path = fallback
			case "custom":
				path = filepath.Join(os.Getenv("HOME"), "my settings", "nested", "auction.toml")
				args = append(args, "--config", path)
			}
			out := a.execute("", 0, args...)
			a.effects(0)
			a.noState()
			if auctionRead(t, path) != sample {
				t.Error("created settings differ from the downloadable sample")
			}
			auctionContains(t, out, path, "auction list", "userscript", "order")
			for _, other := range []string{a.config, fallback} {
				if other != path {
					auctionInitAbsent(t, other)
				}
			}
			a.execute(path, 0, args...)
			a.effects(0)
			a.noState()
			if auctionRead(t, path) != sample {
				t.Error("repeat init changed settings")
			}
		})
	}
}

func TestAuctionInitPreservesExistingDestination(t *testing.T) {
	for _, kind := range []string{"settings", "empty", "directory", "symlink", "dangling"} {
		t.Run(kind, func(t *testing.T) {
			a := newAuction(t, "")
			if err := os.MkdirAll(filepath.Dir(a.config), 0700); err != nil {
				t.Fatal(err)
			}
			const settings = "threshold = 0.25\n"
			target := filepath.Join(os.Getenv("HOME"), "target.toml")
			switch kind {
			case "settings":
				writeFile(t, a.config, settings)
			case "empty":
				writeFile(t, a.config, "")
			case "directory":
				if err := os.Mkdir(a.config, 0700); err != nil {
					t.Fatal(err)
				}
			case "symlink", "dangling":
				if kind == "symlink" {
					writeFile(t, target, settings)
				}
				if err := os.Symlink(target, a.config); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Lstat(a.config)
			if err != nil {
				t.Fatal(err)
			}
			a.execute(a.config, 0, "init")
			a.effects(0)
			a.noState()
			after, err := os.Lstat(a.config)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("destination replaced or removed: %v", err)
			}
			switch kind {
			case "settings", "symlink":
				if auctionRead(t, a.config) != settings {
					t.Error("settings changed")
				}
			case "empty":
				if after.Size() != 0 {
					t.Error("empty file changed")
				}
			case "directory":
				if entries, err := os.ReadDir(a.config); err != nil || len(entries) != 0 {
					t.Errorf("directory changed: %v %v", entries, err)
				}
			case "dangling":
				auctionInitAbsent(t, target)
			}
		})
	}
}

func TestAuctionInitHintForMissingSettings(t *testing.T) {
	for _, args := range [][]string{{"list"}, {"watch", "--once"}} {
		t.Run(args[0], func(t *testing.T) {
			a := newAuction(t, "")
			out := a.execute(a.config, 0, args...)
			a.effects(0)
			a.noState()
			auctionInitAbsent(t, a.config)
			auctionContains(t, out, "auction init")
		})
	}
}
