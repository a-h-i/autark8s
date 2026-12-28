// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestCertificateIssuersMovesEmailAndKeepsComments(t *testing.T) {
	t.Parallel()
	const before = "# Leading header comment\n" +
		"# Second line\n\n" +
		"dns:\n" +
		"  infra:\n" +
		"    zone: infra.example.com\n" +
		"  # Contact address comment\n" +
		"  acme_email: ops@example.com # inline comment\n" +
		"  default:\n" +
		"    host:\n" +
		"      primary: 9.9.9.9\n" +
		"      secondary: 149.112.112.112\n"
	const want = "# Leading header comment\n" +
		"# Second line\n\n" +
		"dns:\n" +
		"  infra:\n" +
		"    zone: infra.example.com\n" +
		"  default:\n" +
		"    host:\n" +
		"      primary: 9.9.9.9\n" +
		"      secondary: 149.112.112.112\n" +
		"certificates:\n" +
		"  issuers:\n" +
		"    letsencrypt-dns01:\n" +
		"      acme:\n" +
		"        server: " + project.LetsEncryptProductionServer + "\n" +
		"        # Contact address comment\n" +
		"        email: ops@example.com # inline comment\n" +
		"        challenge: dns01\n"
	root := t.TempDir()
	write(t, root, "autark8s.yaml", before)

	changed, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != "autark8s.yaml" {
		t.Fatalf("changed = %v, want [autark8s.yaml]", changed)
	}
	if got := read(t, root, "autark8s.yaml"); got != want {
		t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, want)
	}
	if second, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root}); err != nil || len(second) != 0 {
		t.Errorf("second run changed %v, err=%v", second, err)
	}
}

func TestCertificateIssuersRemovesEmptyOrNullWithoutAddingCertificates(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		input string
		want  string
	}{
		"empty with other dns keys": {
			input: "# Header\ndns:\n  infra:\n    zone: infra.example.com\n  acme_email: \"\"\n",
			want:  "# Header\ndns:\n  infra:\n    zone: infra.example.com\n",
		},
		"null only key in dns with trailing section": {
			input: "# Header\ndns:\n  acme_email: null\nrepo:\n  url: ssh://git@github.com/o/p\n",
			want:  "# Header\nrepo:\n  url: ssh://git@github.com/o/p\n",
		},
		"blank only key in file": {
			input: "# Header\ndns:\n  acme_email:\n",
			want:  "# Header\n\n{}\n",
		},
		"omitted": {
			input: "# Header\ndns:\n  infra:\n    zone: infra.example.com\n",
			want:  "# Header\ndns:\n  infra:\n    zone: infra.example.com\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, "autark8s.yaml", tc.input)
			if _, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
				t.Fatal(err)
			}
			if got := read(t, root, "autark8s.yaml"); got != tc.want {
				t.Errorf("autark8s.yaml:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}

func TestCertificateIssuersKeepsACommentAfterTheEmailWhereItWas(t *testing.T) {
	t.Parallel()
	const providers = "# providers:\n  #   main:\n  #     driver: azure\n"
	const commentedDNS = "# dns:\n#   providers:\n#     main:\n#       driver: azure\n"
	certificates := "certificates:\n" +
		"  issuers:\n" +
		"    letsencrypt-dns01:\n" +
		"      acme:\n" +
		"        server: " + project.LetsEncryptProductionServer + "\n" +
		"        email: ops@example.com\n" +
		"        challenge: dns01\n"
	for name, tc := range map[string]struct {
		input string
		want  string
	}{
		"after another key": {
			input: "dns:\n  infra:\n    zone: infra.example.com\n  acme_email: ops@example.com\n  " + providers + "\n  default: {}\n",
			want:  "dns:\n  infra:\n    zone: infra.example.com\n  " + providers + "\n  default: {}\n" + certificates,
		},
		"the email comes first": {
			input: "dns:\n  acme_email: ops@example.com\n  " + providers + "\n  # The project's zone.\n  infra:\n    zone: infra.example.com\n",
			want:  "dns:\n  " + providers + "\n  # The project's zone.\n  infra:\n    zone: infra.example.com\n" + certificates,
		},
		"an empty email": {
			input: "dns:\n  infra:\n    zone: infra.example.com\n  acme_email: \"\"\n  " + providers + "\n  default: {}\n",
			want:  "dns:\n  infra:\n    zone: infra.example.com\n  " + providers + "\n  default: {}\n",
		},
		"the email alone, and a comment after the section": {
			input: "dns:\n  acme_email: ops@example.com\n# end of dns\n\nrepo:\n  url: ssh://git@github.com/o/p\n",
			want:  certificates + "# end of dns\n\nrepo:\n  url: ssh://git@github.com/o/p\n",
		},
		"an empty email alone, and a comment after the section": {
			input: "dns:\n  acme_email:\n# end of dns\n\nrepo:\n  url: ssh://git@github.com/o/p\n",
			want:  "# end of dns\nrepo:\n  url: ssh://git@github.com/o/p\n",
		},
		"the email alone, and commented settings of dns": {
			input: "dns:\n  acme_email: ops@example.com\n  " + providers + "\nrepo:\n  url: ssh://git@github.com/o/p\n",
			want:  certificates + commentedDNS + "\nrepo:\n  url: ssh://git@github.com/o/p\n",
		},
		"an empty email alone, and commented settings of dns": {
			input: "dns:\n  acme_email: \"\"\n  " + providers + "\nrepo:\n  url: ssh://git@github.com/o/p\n",
			want:  commentedDNS + "repo:\n  url: ssh://git@github.com/o/p\n",
		},
		"an empty email alone in the last section, and a comment after it": {
			input: "repo:\n  url: ssh://git@github.com/o/p\ndns:\n  acme_email:\n# end of dns\n",
			want:  "repo:\n  url: ssh://git@github.com/o/p\n# end of dns\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, "autark8s.yaml", tc.input)
			if _, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
				t.Fatal(err)
			}
			if got := read(t, root, "autark8s.yaml"); got != tc.want {
				t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestCertificateIssuersTransfersHeaderAndLineCommentWhenDNSWasOnlyACMEEmail(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "autark8s.yaml", "# Leading header\ndns: # dns note\n  acme_email: ops@example.com\n")
	if _, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	want := "# Leading header\n" +
		"certificates: # dns note\n" +
		"  issuers:\n" +
		"    letsencrypt-dns01:\n" +
		"      acme:\n" +
		"        server: " + project.LetsEncryptProductionServer + "\n" +
		"        email: ops@example.com\n" +
		"        challenge: dns01\n"
	if got := read(t, root, "autark8s.yaml"); got != want {
		t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, want)
	}
}

func TestCertificateIssuersPreservesAnchorsAndFollowsAliases(t *testing.T) {
	t.Parallel()
	t.Run("anchor", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		write(t, root, "autark8s.yaml", "dns:\n  acme_email: &c ops@example.com\nnotify: *c\n")
		if _, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
			t.Fatal(err)
		}
		want := "certificates:\n" +
			"  issuers:\n" +
			"    letsencrypt-dns01:\n" +
			"      acme:\n" +
			"        server: " + project.LetsEncryptProductionServer + "\n" +
			"        email: &c ops@example.com\n" +
			"        challenge: dns01\n" +
			"notify: *c\n"
		if got := read(t, root, "autark8s.yaml"); got != want {
			t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("alias", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		write(t, root, "autark8s.yaml", "contact: &c ops@example.com\ndns:\n  acme_email: *c\n")
		if _, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root}); err != nil {
			t.Fatal(err)
		}
		want := "contact: &c ops@example.com\n" +
			"certificates:\n" +
			"  issuers:\n" +
			"    letsencrypt-dns01:\n" +
			"      acme:\n" +
			"        server: " + project.LetsEncryptProductionServer + "\n" +
			"        email: *c\n" +
			"        challenge: dns01\n"
		if got := read(t, root, "autark8s.yaml"); got != want {
			t.Errorf("autark8s.yaml:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestCertificateIssuersRefusesConflictWithExistingCertificates(t *testing.T) {
	t.Parallel()
	const before = "dns:\n" +
		"  acme_email: ops@example.com\n" +
		"certificates:\n" +
		"  issuers:\n" +
		"    company-ca:\n" +
		"      acme:\n" +
		"        server: https://acme.corp.internal/directory\n" +
		"        challenge: dns01\n"
	root := t.TempDir()
	write(t, root, "autark8s.yaml", before)
	_, err := (update.CertificateIssuers{}).Apply(update.Env{Root: root})
	if err == nil || !strings.Contains(err.Error(), "dns.acme_email") || !strings.Contains(err.Error(), "certificates") {
		t.Fatalf("got %v, want conflict naming dns.acme_email and certificates", err)
	}
	if got := read(t, root, "autark8s.yaml"); got != before {
		t.Errorf("file was modified:\n%s", got)
	}
}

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
