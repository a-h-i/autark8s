// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

func TestNameUnwrittenAndWaitingACMEIssuers(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		plan     entail.Plan
		unstated []string
		want     string
	}{
		"unwritten with ACME issuer": {
			plan: entail.Plan{Unwritten: []string{"main"}, HasACMEIssuers: true},
			want: "dns: no external-dns or DNS-01 solver for main: run `autark8s cluster dns writer add ci main`\n",
		},
		"unwritten without ACME issuer": {
			plan: entail.Plan{Unwritten: []string{"main"}, HasACMEIssuers: false},
			want: "dns: no external-dns for main: run `autark8s cluster dns writer add ci main`\n",
		},
		"one provider unwritten, another's writer with no identity": {
			plan:     entail.Plan{Unwritten: []string{"apps"}},
			unstated: []string{"apps", "main"},
			want: "dns: no external-dns for apps: run `autark8s cluster dns writer add ci apps`\n" +
				"info: dns.writers.main is unset; grant zones automatically with `autark8s cluster dns writer add ci main --writer <principal>` (leave unset if the writer already has its rights)\n",
		},
		"waiting ACME issuers with no DNS provider": {
			plan: entail.Plan{HasACMEIssuers: true, WaitingACMEIssuers: []string{"company-ca", "letsencrypt-dns01"}},
			want: "dns: no DNS-01 solver for company-ca, letsencrypt-dns01: no DNS provider covers ci yet (configure dns.infra.provider or dns.app_zones and its writer file)\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&buf)
			nameUnwritten(cmd, "ci", tc.plan)
			nameUnstated(cmd, "ci", tc.plan, tc.unstated)
			if got := buf.String(); got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}
