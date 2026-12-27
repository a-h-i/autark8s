// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestSettingTheRepositoryKeepsTheCommentsBesideWhatItWrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, File)
	const before = "repo:\n  url: ssh://git@git.example.com/o/old # mine: the mirror\n  known_hosts:\n    - git.example.com ssh-ed25519 AAAA # mine: checked by phone\n"
	const want = "repo:\n  url: ssh://git@git.example.com/o/new # mine: the mirror\n  known_hosts:\n    - git.example.com ssh-ed25519 AAAA # mine: checked by phone\n"
	if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	url, err := gitrepo.ParseURL("ssh://git@git.example.com/o/new")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetRepo(root, Repo{URL: url, KnownHosts: []string{"git.example.com ssh-ed25519 AAAA"}}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("the project file is:\n%s\nwant:\n%s", got, want)
	}
}

func TestABucketNamedLikeANumberIsWrittenAsText(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, File)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"bucket": "20261227", "endpoint": "https://s3.example.com", "region": "region-1"} {
		if err := setValue(root, []string{"state", "default", "s3", key}, value); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := topology.Validate(File, raw); err != nil {
		t.Errorf("the project's own check refuses what was written: %v\n%s", err, raw)
	}
}
