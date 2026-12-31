// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"strings"
	"testing"
	"unicode"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

const control = "\x1b]52;c;aGk=\a\x1b[2K\r\u009b1A\u202e"

func wantNoControl(t *testing.T, text string) {
	t.Helper()
	for _, r := range text {
		if r != '\n' && !unicode.IsPrint(r) {
			t.Errorf("%q is in:\n%q", r, text)
			return
		}
	}
}

func TestWhatAProviderHoldsReachesNoTerminalControl(t *testing.T) {
	const zone = "infra.example.com"
	marker := func(name, owner string) *adiv1.RecordSet {
		return &adiv1.RecordSet{Name: name, Type: "TXT", Ttl: 60, Values: []string{"heritage=autark8s," + owner}}
	}
	t.Run("a set the cluster no longer wants", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Put(t, zone, &adiv1.RecordSet{Name: "old.ci.infra.example.com", Type: "TXT", Ttl: 60, Values: []string{"x" + control}})
		w.fake.Put(t, zone, marker("_autark8s-txt-old.ci.infra.example.com", "cluster=ci"))
		for _, apply := range []bool{false, true} {
			out := w.mustSync(t, apply)
			wantNoControl(t, out)
			wantIn(t, out, "delete old.ci.infra.example.com TXT x?]52;c;aGk=??[2K??1A? from infra.example.com at main\n")
		}
	})
	t.Run("a marker whose set is gone", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Put(t, zone, marker("_autark8s-a\x1b[2k-old\a.ci.infra.example.com", "cluster=ci"))
		out := w.mustSync(t, false)
		wantNoControl(t, out)
		wantIn(t, out, "delete the marker of old?.ci.infra.example.com A?[2K, which is gone, from infra.example.com at main\n")
	})
	t.Run("a set the cluster changes", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Put(t, zone, &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"198.51.100.7" + control}})
		w.fake.Put(t, zone, marker("_autark8s-a-k8s.ci.infra.example.com", "cluster=ci"))
		out := w.mustSync(t, false)
		wantNoControl(t, out)
		wantIn(t, out, "from 198.51.100.7?]52;c;aGk=??[2K??1A?\n")
	})
	t.Run("a set with no marker", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Put(t, zone, &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"198.51.100.7" + control}})
		_, err := w.sync(t, false)
		if err == nil || !strings.Contains(err.Error(), "it holds 198.51.100.7?]52;c;aGk=??[2K??1A?, and") {
			t.Fatalf("got %q", err)
		}
		wantNoControl(t, err.Error())
	})
	t.Run("a set another owner marked", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Put(t, zone, &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 60, Values: []string{"198.51.100.7"}})
		w.fake.Put(t, zone, marker("_autark8s-a-k8s.ci.infra.example.com", "cluster=old"+control))
		_, err := w.sync(t, false)
		if err == nil || !strings.Contains(err.Error(), "is marked as the cluster old?]52;c;aGk=??[2K??1A?'s") {
			t.Fatalf("got %q", err)
		}
		wantNoControl(t, err.Error())
	})
}
