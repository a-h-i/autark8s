// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The acceptance tests of scenarios 11 and 12 of
// the passwords iteration.
// Whoever builds the iteration does not change this file.

const movedTo = "https://moved.example.net"

// fileChange is a line that names a file as one the command writes.
var fileChange = regexp.MustCompile(`^(would (create|change|remove)|created|changed|removed) `)

// credentialsNamed are those of the files that the output names in a line of its own words, not as a file it would change.
func credentialsNamed(out string, files []string) []string {
	var got []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if fileChange.MatchString(line) {
			continue
		}
		for _, file := range files {
			if strings.Contains(line, file) && !slices.Contains(got, file) {
				got = append(got, file)
			}
		}
	}
	slices.Sort(got)
	return got
}

// Scenario 11: a move, or an ingest stated again, names every credential that would go to the new address before it asks.
func TestPasswordsAcceptanceAMoveNamesThePasswords(t *testing.T) {
	t.Parallel()
	project := newPasswordProject(t, "mon", "ci")
	project.hasCredential(t, "mon", "mon", "the-password-of-mon-made-by-hand")
	project.hasCredential(t, "ci", "ci", ciByHand)
	project.hostsHavePassword(t, hostsByHand)
	mon, ci := project.credential("mon"), project.credential("ci")
	files := []string{mon, ci, hostsPasswordFile}
	everyone := slices.Sorted(slices.Values(files))
	withoutMon := slices.Sorted(slices.Values([]string{ci, hostsPasswordFile}))
	for name, c := range map[string]struct {
		from  []string
		unset bool
		to    []string
		named []string
	}{
		"from one address outside to another": {[]string{"--url", ingestOutside}, false, []string{"--url", movedTo}, everyone},
		"from its own cluster to outside":     {[]string{"--cluster", "mon"}, false, []string{"--url", movedTo}, everyone},
		"from outside to its own cluster":     {[]string{"--url", ingestOutside}, false, []string{"--cluster", "mon"}, withoutMon},
		"dropped, then stated again":          {[]string{"--url", ingestOutside}, true, []string{"--url", movedTo}, everyone},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			set := func(to []string) []string { return append([]string{"observability", "set"}, to...) }
			p.must(t, append(set(c.from), "--apply")...)
			p.syncs(t, "mon")
			p.syncs(t, "ci")
			if c.unset {
				p.must(t, "observability", "unset", "--apply")
			}
			p.unchanged(t, func() {
				out, err := p.says(t, saysNo(), set(c.to)...)
				if err != nil {
					t.Fatal(out)
				}
				before, _, asked := strings.Cut(out, "[y/N]")
				if got := credentialsNamed(before, files); !asked || !slices.Equal(got, c.named) {
					t.Errorf("names %v before it asks (%v), want %v:\n%s", got, asked, c.named, out)
				}
			})
			p.keepsSecrets(t, func() { p.agree(t, "[y/N]", set(c.to)...) })
			if got := credentialsNamed(p.must(t, append(set(c.to), "--apply")...), files); len(got) != 0 {
				t.Errorf("a set that changes nothing names %v", got)
			}
			_, before := p.agree(t, "[y/N]", "cluster", "sync", "mon")
			if got := credentialsNamed(before, files); !slices.Equal(got, c.named) {
				t.Errorf("sync names %v before asking, want %v:\n%s", got, c.named, before)
			}
		})
	}
}

// Scenario 12: the first sync after the address was edited by hand names the same credentials.
func TestPasswordsAcceptanceASyncNoticesAnAddressEditedByHand(t *testing.T) {
	t.Parallel()
	project := newPasswordProject(t, "mon", "ci")
	project.hasCredential(t, "mon", "mon", "the-password-of-mon-made-by-hand")
	project.hasCredential(t, "ci", "ci", ciByHand)
	project.hostsHavePassword(t, hostsByHand)
	project.must(t, "observability", "set", "--url", ingestOutside, "--apply")
	for _, cluster := range []string{"mon", "ci"} {
		project.must(t, "cluster", "sync", cluster, "--apply")
	}
	project.hasIngest(t, map[string]any{"url": movedTo})
	files := []string{project.credential("mon"), project.credential("ci"), hostsPasswordFile}
	want := slices.Sorted(slices.Values(files))

	t.Run("before it asks", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.keepsSecrets(t, func() {
			_, before := p.agree(t, question, "cluster", "sync", "ci")
			if got := credentialsNamed(before, files); !slices.Equal(got, want) {
				t.Errorf("names %v before it asks, want %v:\n%s", got, want, before)
			}
		})
		p.sendsTo(t, movedTo)
		if out := p.must(t, "cluster", "sync", "ci", "--apply"); len(credentialsNamed(out, files)) != 0 {
			t.Errorf("a sync that finds the address written names credentials:\n%s", out)
		}
	})
	t.Run("--files-only", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		out := p.must(t, "cluster", "sync", "ci", "--files-only")
		if got := credentialsNamed(out, files); !slices.Equal(got, want) {
			t.Errorf("names %v, want %v:\n%s", got, want, out)
		}
		p.sendsTo(t, movedTo)
	})
}
