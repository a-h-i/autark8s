// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bootstrap

import (
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

var version = regexp.MustCompile(`v?\d+\.\d+\.\d+$`)

func TestThePlanSaysWhatEachPhaseWillDo(t *testing.T) {
	const (
		cilium    = "cni: install Cilium <version>"
		policies  = "security: apply the policies of kubernetes/ci/configs/security"
		operator  = "flux: install the Flux Operator <version>"
		secrets   = "flux: apply the Secrets flux-system and sops-age, and the FluxInstance, which syncs refs/heads/main from <repo>"
		ciliumIs  = "cni: leave Cilium to Flux, which manages it"
		policyIs  = "security: skip the policies, which Flux's infra-configs applies; `autark8s cluster bootstrap ci --only security` applies them all the same"
		operatorI = "flux: leave the Flux Operator to Flux, which manages it"
	)
	for name, tc := range map[string]struct {
		managed string
		phases  []Phase
		want    []string
	}{
		"a new cluster":              {"", Phases, []string{cilium, policies, operator, secrets}},
		"Flux manages all of it":     {"kube-system/cilium\nflux-system/infra-configs\nflux-system/flux-operator", Phases, []string{ciliumIs, policyIs, operatorI, secrets}},
		"Flux manages Cilium":        {"kube-system/cilium", Phases, []string{ciliumIs, policies, operator, secrets}},
		"security alone, managed":    {"flux-system/infra-configs", []Phase{Security}, []string{policies}},
		"cni and security, managed":  {"flux-system/infra-configs", []Phase{CNI, Security}, []string{cilium, policyIs}},
		"cni alone on a new cluster": {"", []Phase{CNI}, []string{cilium}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCluster(t)
			if tc.managed != "" {
				c.answer(t, "managed", tc.managed)
			}
			env := tooltest.Env(t, c.root)
			ci, err := topology.ReadCluster(env.Root(), "ci")
			if err != nil {
				t.Fatal(err)
			}
			b, err := Build(t.Context(), env, release.GitHub{}, ci, tc.phases, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			plan, err := b.Plan(t.Context(), Cluster{env, io.Discard})
			if err != nil {
				t.Fatal(err)
			}
			for i, step := range plan.Steps {
				plan.Steps[i] = strings.Replace(version.ReplaceAllString(step, "<version>"), " from "+b.Repo.URL.String(), " from <repo>", 1)
			}
			if !slices.Equal(plan.Steps, tc.want) {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(plan.Steps, "\n  "), strings.Join(tc.want, "\n  "))
			}
		})
	}
}
