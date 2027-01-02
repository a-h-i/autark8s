// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestUpdateChangesKnownFieldsAndKeepsUnknownFieldsAndComments(t *testing.T) {
	const raw = "# top\nname: blue\n" +
		"extra: keep # user note\n" +
		"vlan: 4000 # network\n" +
		"flag: true\n"
	type section struct {
		VLAN *int  `yaml:"vlan"`
		Flag *bool `yaml:"flag"`
	}
	f := parse(t, raw)
	changes, err := Update(f.Docs()[0], nil, func(s *section) error {
		v := 4012
		off := false
		s.VLAN = &v
		s.Flag = &off
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantChanges := []Change{
		{Path: []string{"vlan"}, Was: 4000, Is: 4012},
		{Path: []string{"flag"}, Was: true, Is: false},
	}
	if !reflect.DeepEqual(changes, wantChanges) {
		t.Fatalf("changes = %#v, want %#v", changes, wantChanges)
	}
	out := written(t, f)
	want := "# top\nname: blue\n" +
		"extra: keep # user note\n" +
		"vlan: 4012 # network\n" +
		"flag: false\n"
	if out != want {
		t.Errorf("wrote:\n%s\nwant:\n%s", out, want)
	}
}

func TestUpdateDistinguishesNilAbsentFromStatedEmptyAndPrunesEmptyAncestors(t *testing.T) {
	t.Run("nil map prunes emptied section and ancestors", func(t *testing.T) {
		f := parse(t, "keep: 1\nobservability:\n  retention:\n    hosts:\n      logs: 7d\n")
		changes, err := Update(f.Docs()[0], []string{"observability", "retention", "hosts"}, func(m *map[string]string) error {
			delete(*m, "logs")
			if len(*m) == 0 {
				*m = nil
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		want := []Change{{Path: []string{"observability", "retention", "hosts", "logs"}, Was: "7d"}}
		if !reflect.DeepEqual(changes, want) {
			t.Fatalf("changes = %#v, want %#v", changes, want)
		}
		if got := written(t, f); got != "keep: 1\n" {
			t.Errorf("wrote %q, want %q", got, "keep: 1\n")
		}
	})

	t.Run("non-nil empty map stays", func(t *testing.T) {
		f := parse(t, "name: storage\nclusters:\n  observability: {addresses: []}\n")
		changes, err := Update(f.Docs()[0], []string{"clusters"}, func(m *map[string]any) error {
			delete(*m, "observability")
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 1 || !reflect.DeepEqual(changes[0].Path, []string{"clusters", "observability"}) {
			t.Fatalf("changes = %#v", changes)
		}
		got := read(t, written(t, f))[0].(map[string]any)
		if !reflect.DeepEqual(got["clusters"], map[string]any{}) {
			t.Errorf("clusters = %#v, want empty map", got["clusters"])
		}
	})

	t.Run("non-nil empty slice stays while nil slice removes key", func(t *testing.T) {
		type certs struct {
			Issuers []string `yaml:"issuers"`
			Default *string  `yaml:"default_issuer"`
		}
		f := parse(t, "certificates:\n  issuers: [selfsigned]\n  default_issuer: selfsigned\n")
		_, err := Update(f.Docs()[0], []string{"certificates"}, func(c *certs) error {
			c.Issuers = []string{}
			c.Default = nil
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		got := read(t, written(t, f))[0].(map[string]any)
		if !reflect.DeepEqual(got["certificates"], map[string]any{"issuers": []any{}}) {
			t.Errorf("certificates = %#v", got["certificates"])
		}

		// Removing the slice by setting it to nil prunes the now-empty certificates section.
		_, err = Update(f.Docs()[0], []string{"certificates"}, func(c *certs) error {
			c.Issuers = nil
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		got = read(t, written(t, f))[0].(map[string]any)
		if _, exists := got["certificates"]; exists {
			t.Errorf("certificates stayed: %#v", got)
		}
	})
}

func TestUpdateDoesNotPruneSectionHoldingAnUnknownKey(t *testing.T) {
	type sub struct {
		Known *string `yaml:"known"`
	}
	f := parse(t, "section:\n  sub:\n    known: old\n    unknown: keep # adopter line\n")
	changes, err := Update(f.Docs()[0], []string{"section", "sub"}, func(s *sub) error {
		s.Known = nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantChanges := []Change{{Path: []string{"section", "sub", "known"}, Was: "old"}}
	if !reflect.DeepEqual(changes, wantChanges) {
		t.Fatalf("changes = %#v, want %#v", changes, wantChanges)
	}
	want := "section:\n  sub:\n    unknown: keep # adopter line\n"
	if got := written(t, f); got != want {
		t.Errorf("wrote:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateDoesNotPruneSectionHoldingUnknownKeyWhenPointerBecomesNil(t *testing.T) {
	type sub struct {
		Known string `yaml:"known"`
	}
	type outer struct {
		Sub *sub `yaml:"sub"`
	}
	f := parse(t, "sub:\n  known: old\n  unknown: keep\n")
	_, err := Update(f.Docs()[0], nil, func(o *outer) error {
		o.Sub = nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "sub:\n  unknown: keep\n"
	if got := written(t, f); got != want {
		t.Errorf("wrote:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateKeepsCommentsOnUntouchedListItems(t *testing.T) {
	type section struct {
		Items []string `yaml:"items"`
	}
	const raw = "items:\n  - a # keep a\n  - b # gone\n  - c # keep c\n"
	f := parse(t, raw)
	changes, err := Update(f.Docs()[0], nil, func(s *section) error {
		s.Items = []string{"a", "c", "d"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantChanges := []Change{{Path: []string{"items"}, Was: []string{"a", "b", "c"}, Is: []string{"a", "c", "d"}}}
	if !reflect.DeepEqual(changes, wantChanges) {
		t.Fatalf("changes = %#v, want %#v", changes, wantChanges)
	}
	want := "items:\n  - a # keep a\n  - c # keep c\n  - d\n"
	if got := written(t, f); got != want {
		t.Errorf("wrote:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateTreatsMarshalerTypesAsLeaves(t *testing.T) {
	type section struct {
		Prefix *netip.Prefix `yaml:"prefix"`
		Text   *Quoted       `yaml:"text"`
	}
	f := parse(t, "prefix: 192.0.2.0/29\ntext: \"old\"\n")
	p := netip.MustParsePrefix("198.51.100.0/29")
	q := Quoted("true")
	changes, err := Update(f.Docs()[0], nil, func(s *section) error {
		if s.Prefix == nil || s.Prefix.String() != "192.0.2.0/29" {
			t.Fatalf("decoded prefix = %v", s.Prefix)
		}
		s.Prefix = &p
		s.Text = &q
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 {
		t.Fatalf("changes = %#v", changes)
	}
	out := written(t, f)
	if !strings.Contains(out, "prefix: 198.51.100.0/29") || !strings.Contains(out, `text: "true"`) {
		t.Errorf("wrote:\n%s", out)
	}
}

func TestUpdateRefusesUnsupportedStructTypes(t *testing.T) {
	type base struct {
		A string `yaml:"a"`
	}
	type withEmbedded struct {
		base
	}
	type withInline struct {
		B base `yaml:",inline"`
	}
	type withOmitempty struct {
		A string `yaml:"a,omitempty"`
	}
	type withDupKey struct {
		A string `yaml:"same"`
		B string `yaml:"same"`
	}
	f := parse(t, "a: 1\n")
	if _, err := Update(f.Docs()[0], nil, func(*withEmbedded) error { return nil }); err == nil || !strings.Contains(err.Error(), "embedded") {
		t.Errorf("embedded: %v", err)
	}
	if _, err := Update(f.Docs()[0], nil, func(*withInline) error { return nil }); err == nil || !strings.Contains(err.Error(), "inline") {
		t.Errorf("inline: %v", err)
	}
	if _, err := Update(f.Docs()[0], nil, func(*withOmitempty) error { return nil }); err == nil || !strings.Contains(err.Error(), "omitempty") {
		t.Errorf("omitempty: %v", err)
	}
	if _, err := Update(f.Docs()[0], nil, func(*withDupKey) error { return nil }); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := Update(f.Docs()[0], nil, func(*map[int]string) error { return nil }); err == nil || !strings.Contains(err.Error(), "must be string") {
		t.Errorf("int map key: %v", err)
	}
}

func TestUpdateRefusesSharedListAndAliasedMap(t *testing.T) {
	t.Run("aliased list", func(t *testing.T) {
		f := parse(t, "a: &l [x, y]\nb: *l\n")
		_, err := Update(f.Docs()[0], []string{"b"}, func(s *[]string) error {
			*s = []string{"x"}
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected immediate error: %v", err)
		}
		if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "alias") {
			t.Errorf("Bytes: %v", err)
		}
	})

	t.Run("aliased list item removed", func(t *testing.T) {
		f := parse(t, "a: [&x one, two]\nb: *x\n")
		_, err := Update(f.Docs()[0], []string{"a"}, func(s *[]string) error {
			*s = []string{"two"}
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected immediate error: %v", err)
		}
		if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "alias") {
			t.Errorf("Bytes: %v", err)
		}
	})

	t.Run("merged list", func(t *testing.T) {
		f := parse(t, "base: &b {items: [x, y]}\ntarget: {<<: *b}\n")
		_, err := Update(f.Docs()[0], []string{"target", "items"}, func(s *[]string) error {
			*s = []string{"x"}
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected immediate error: %v", err)
		}
		if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "alias") {
			t.Errorf("Bytes: %v", err)
		}
	})

	t.Run("nil map on aliased section fails via known key", func(t *testing.T) {
		f := parse(t, "r:\n  clusters: &p {logs: 40d}\n  hosts: *p\n")
		_, err := Update(f.Docs()[0], []string{"r", "hosts"}, func(m *map[string]string) error {
			*m = nil
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected immediate error: %v", err)
		}
		if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "alias") {
			t.Errorf("Bytes: %v", err)
		}
	})
}

func TestUpdateAbortsUntouchedWhenEditFails(t *testing.T) {
	const raw = "vlan: 4000\n"
	type section struct {
		VLAN *int `yaml:"vlan"`
	}
	f := parse(t, raw)
	boom := errors.New("stop")
	changes, err := Update(f.Docs()[0], nil, func(s *section) error {
		v := 4099
		s.VLAN = &v
		return boom
	})
	if !errors.Is(err, boom) || len(changes) != 0 {
		t.Fatalf("changes=%v, err=%v", changes, err)
	}
	if got := written(t, f); got != raw {
		t.Errorf("wrote %q, want %q", got, raw)
	}
}

func TestUpdateRemovesNullMapEntry(t *testing.T) {
	f := parse(t, "clusters:\n  ci: {addresses: []}\n  production:\n")
	changes, err := Update(f.Docs()[0], []string{"clusters"}, func(m *map[string]any) error {
		delete(*m, "production")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || !reflect.DeepEqual(changes[0].Path, []string{"clusters", "production"}) {
		t.Fatalf("changes = %#v", changes)
	}
	got := read(t, written(t, f))[0].(map[string]any)["clusters"]
	if !reflect.DeepEqual(got, map[string]any{"ci": map[string]any{"addresses": []any{}}}) {
		t.Errorf("clusters = %#v", got)
	}
}
