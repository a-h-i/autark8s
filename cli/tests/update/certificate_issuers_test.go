// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestUpdateV023MigratesV022HeaderAndMatchesInitHeader(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.2", "a")
	leftHeader := read(t, leftBehindData, "after.autark8s.yaml")
	oldBody := "dns:\n  infra:\n    zone: infra.example.com\n  acme_email: admin@example.com\n  default:\n    host:\n      primary: 9.9.9.9\n      secondary: 149.112.112.112\n    cluster:\n      primary: 9.9.9.9\n      secondary: 149.112.112.112\n"
	commitFiles(t, root, map[string]string{"autark8s.yaml": leftHeader + oldBody})

	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.2", "v0.2.3"), Snapshots: update.Registered(), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}

	// A new project's header has the lines of v0.2.4 and v0.3.0 too.
	for _, v := range []string{"v0.2.4", "v0.3.0"} {
		for _, step := range update.Registered()[v].Steps {
			if header, ok := step.(update.RenameText); ok {
				if _, err := header.Apply(update.Env{Root: root}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	fresh := newProject(t, "v0.2.3", "a")
	want, _, _ := strings.Cut(read(t, fresh, "autark8s.yaml"), "repo:\n")
	if got := read(t, root, "autark8s.yaml"); got != want {
		t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateV030LetsAnAgentGenerateASecretInAProjectsAgentsFile(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.4", "a")
	fresh := read(t, root, "AGENTS.md")
	old := strings.NewReplacer(
		" A key that only needs a random value, such as a password, takes `--generate <key>`: the CLI makes the value and prints nothing of it.", "",
		" A value that only has to be random is not one of them: `--generate <key>` makes it.", "",
	).Replace(fresh)
	if len(old) == len(fresh) {
		t.Fatalf("the starter AGENTS.md does not tell of --generate:\n%s", fresh)
	}
	commitFiles(t, root, map[string]string{"AGENTS.md": old})

	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.4", "v0.3.0"), Snapshots: update.Registered(), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, "AGENTS.md"); got != fresh {
		t.Errorf("AGENTS.md:\n%s\nwant:\n%s", got, fresh)
	}
	for _, step := range update.Registered()["v0.3.0"].Steps {
		if _, err := step.Apply(update.Env{Root: root}); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, root, "AGENTS.md"); got != fresh {
		t.Errorf("applied again, AGENTS.md:\n%s", got)
	}
}

func TestUpdateV030UpdatesACMEHeaderWithoutChangingIssuers(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.4", "a")
	oldLine := "# certificates.issuers.<name>.acme: a named ACME DNS-01 issuer (`server`, optional `email`, `challenge: dns01`).\n"
	newLine := "# certificates.issuers.<name>.acme: a named ACME DNS-01 issuer (`server`, optional `email` and `ca_roots`, `challenge: dns01`).\n"
	freshText := read(t, root, "autark8s.yaml")
	if !strings.Contains(freshText, newLine) {
		t.Fatalf("starter autark8s.yaml missing updated header line:\n%s", freshText)
	}
	oldText := strings.Replace(freshText, newLine, oldLine, 1)
	commitFiles(t, root, map[string]string{"autark8s.yaml": oldText})

	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.4", "v0.3.0"), Snapshots: update.Registered(), Apply: true})
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, "autark8s.yaml"); got != freshText {
		t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, freshText)
	}
}
