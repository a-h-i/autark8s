// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package effects

import (
	"slices"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestWhatIsSaidOfRetention(t *testing.T) {
	const day = 24 * time.Hour
	for name, c := range map[string]struct {
		notes entail.Retention
		want  []string
	}{
		"nothing": {},
		"shorter periods": {
			entail.Retention{Shorter: []entail.Shorter{{Tenant: "prod", Signal: "logs", From: 30 * day, To: 36 * time.Hour}, {Tenant: "hosts", Signal: "audit", From: 365 * day, To: day}}, Stacks: []string{"mon", "old"}},
			[]string{
				"retention: logs of prod: from 30 days to 36h0m0s",
				"retention: audit of hosts: from 365 days to 1 day",
				"retention: data older than that is deleted for good once the change reaches mon and old",
			},
		},
		"no LGTM at all": {
			entail.Retention{Unapplied: true, Unsent: map[string][]string{"dev": {"logs"}}},
			[]string{"retention: no cluster of this project runs LGTM: the periods it states have no effect here"},
		},
		"a derived file that can't be read": {
			entail.Retention{Unread: []string{"kubernetes/mon/apps/lgtm/generated/retention-patch.yaml"}},
			[]string{"retention: kubernetes/mon/apps/lgtm/generated/retention-patch.yaml can't be read, so a period in it that becomes shorter is not named here: compare it in git before you push"},
		},
		"signals not sent": {
			entail.Retention{Unsent: map[string][]string{"dev": {"logs", "traces"}}},
			[]string{"retention: dev states a period for logs and traces and does not send that: the period holds for what is stored"},
		},
		"an LGTM out of reach": {
			entail.Retention{Unreached: []string{"mon"}},
			[]string{"retention: the periods this project states do not reach the LGTM of mon, which has no kustomization in kubernetes/mon/apps/lgtm/"},
		},
	} {
		if got := Retention(c.notes); !slices.Equal(got, c.want) {
			t.Errorf("%s: says\n%q, want\n%q", name, got, c.want)
		}
	}
}
