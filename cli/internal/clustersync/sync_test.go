// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
)

// controlPlane runs one version in every component.
func controlPlane(name, version string) Running {
	return Running{name, version, version, version, version}
}

func worker(name, version string) Running { return Running{Name: name, Kubelet: version} }

// everyChange is a sync with every change to make, of a cluster on the version with a file on v1.37.4.
func everyChange(version string) Facts {
	f := Facts{Cluster: "ci", File: "v1.37.4", DNS: true, Files: true, VMs: true, Nodes: []Running{controlPlane("cp", version), worker("w", version)}}
	f.Quorum.Voters, f.Quorum.Healthy = 1, 1
	return f
}

func changesFor(f Facts) Changes {
	if f.DNS {
		return Changes{DNS: []dns.Action{{Change: dns.Change{Kind: dns.MakeZone, Zone: "ci"}}}}
	}
	return Changes{}
}

// ids are the steps of a plan in their order, none of which is started.
func ids(t *testing.T, plan syncplan.Plan) []string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var ids []string
	for _, r := range plan.Execute(ctx, nil) {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestTheStepsASyncTakes(t *testing.T) {
	changes := []string{DNSStep, FilesStep, VMsStep}
	for name, c := range map[string]struct {
		facts func(f *Facts)
		from  string
		want  []string
	}{
		"every change on the file's version": {func(f *Facts) {}, "v1.37.4", changes},
		"an upgrade due":                     {func(f *Facts) {}, "v1.36.8", append([]string{KubernetesStep}, changes...)},
		"an upgrade and nothing else":        {func(f *Facts) { f.DNS, f.Files, f.VMs = false, false, false }, "v1.36.8", []string{KubernetesStep}},
		"nothing to do":                      {func(f *Facts) { f.DNS, f.Files, f.VMs = false, false, false }, "v1.37.4", nil},
		"a lost node":                        {func(f *Facts) { f.Machines.Lost = []string{"cp-2"} }, "v1.36.8", changes},
		"no quorum":                          {func(f *Facts) { f.Quorum.Healthy = 0 }, "v1.36.8", changes},
		"no node answers":                    {func(f *Facts) { f.Nodes = nil }, "v1.36.8", changes},
		"a changed node, and the upgrade that lets it have the file's version": {func(f *Facts) { f.Machines.Changed = []string{"w"} }, "v1.36.8", append([]string{KubernetesStep}, changes...)},
	} {
		t.Run(name, func(t *testing.T) {
			f := everyChange(c.from)
			c.facts(&f)
			if err := f.Refusal(); err != nil {
				t.Error(err)
			}
			plan, err := syncplan.New(Sync(f, changesFor(f)))
			if got := ids(t, plan); err != nil || !slices.Equal(got, c.want) {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

func TestTheMachinesWaitForTheUpgradeAndTheDNSAndNothingElseIsHeld(t *testing.T) {
	const upgrade = " 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time"
	for name, c := range map[string]struct {
		leave func(f *Facts)
		want  []string
	}{
		"every step":         {func(*Facts) {}, []string{upgrade, " 2. DNS: zone ci made", " 3. Files: ", " 4. Machines    after 1, 2"}},
		"no upgrade":         {func(f *Facts) { f.Quorum.Healthy = 0 }, []string{" 1. DNS: zone ci made", " 2. Files: ", " 3. Machines    after 1"}},
		"no DNS":             {func(f *Facts) { f.DNS = false }, []string{upgrade, " 2. Files: ", " 3. Machines    after 1"}},
		"no files":           {func(f *Facts) { f.Files = false }, []string{upgrade, " 2. DNS: zone ci made", " 3. Machines    after 1, 2"}},
		"files and machines": {func(f *Facts) { f.DNS, f.Quorum.Healthy = false, 0 }, []string{" 1. Files: ", " 2. Machines"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := everyChange("v1.36.8")
			c.leave(&f)
			plan, err := syncplan.New(Sync(f, changesFor(f)))
			if got := plan.List()[:plan.Len()]; err != nil || !slices.Equal(got, c.want) {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

func TestAnUpgradeComesFirstAndTheDNSBeforeTheFilesWhereverTheirPartsStand(t *testing.T) {
	for name, c := range map[string]struct {
		dns  bool
		want []string
	}{
		"with a DNS change": {true, []string{KubernetesStep, DNSStep, FilesStep, VMsStep}},
		"without one":       {false, []string{KubernetesStep, FilesStep, VMsStep}},
	} {
		t.Run(name, func(t *testing.T) {
			f := everyChange("v1.36.8")
			f.DNS = c.dns
			whole := Sync(f, changesFor(f))
			// The machines stay last: no edge orders them and the files.
			slices.Reverse(whole.Parts[:3])
			var ran []string
			for _, part := range whole.Parts {
				for i, s := range part.Steps {
					part.Steps[i] = syncplan.Step{Title: s.Title, Run: func(context.Context) error {
						ran = append(ran, part.Name)
						if part.Name == KubernetesStep {
							return errors.New("it stopped")
						}
						return nil
					}}
				}
			}
			plan, err := syncplan.New(whole)
			if got := ids(t, plan); err != nil || !slices.Equal(got, c.want) {
				t.Errorf("the order is %q, %v, want %q", got, err, c.want)
			}
			plan.Execute(t.Context(), nil)
			if want := c.want[:len(c.want)-1]; !slices.Equal(ran, want) {
				t.Errorf("once the upgrade failed, %q ran, want %q", ran, want)
			}
		})
	}
}

func TestEachGuardRefusesItsOwnRuleAlone(t *testing.T) {
	guards := map[string]func(Facts) error{"fileBehind": fileBehind, "minorByOrder": minorByOrder, "versionPolicy": versionPolicy, "skippedMinor": skippedMinor}
	for name, c := range map[string]struct {
		facts Facts
		want  string
	}{
		"fileBehind":    {Facts{File: "v1.36.8", Nodes: []Running{controlPlane("cp", "v1.37.4")}}, "v1.37.4"},
		"minorByOrder":  {Facts{File: "v1.37.4", Nodes: []Running{controlPlane("cp", "v1.37.4"), worker("w", "v1.36.8")}, Machines: tofu.Machines{Changed: []string{"w"}}}, "would give w v1.37.4 at once"},
		"versionPolicy": {Facts{File: "v1.37.4", Nodes: []Running{controlPlane("cp", "v1.36.8")}, Machines: tofu.Machines{Made: []string{"w"}}}, "w"},
		"skippedMinor":  {Facts{File: "v1.37.4", Nodes: []Running{controlPlane("cp", "v1.35.2")}}, "its file says v1.37.4"},
		"none":          {Facts{File: "v1.37.4", Nodes: []Running{controlPlane("cp", "v1.37.4")}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c.facts.Cluster = "ci"
			for guard, refuses := range guards {
				err := refuses(c.facts)
				if (err != nil) != (guard == name) {
					t.Errorf("%s says %v", guard, err)
				} else if err != nil && !strings.Contains(err.Error(), c.want) {
					t.Errorf("%s says %v, want %s", guard, err, c.want)
				}
			}
			if err := refusal(c.facts); (err == nil) != (name == "none") {
				t.Errorf("the guards together say %v", err)
			}
		})
	}
}

func TestAnUpgradeMakesNewFactsAndLeavesTheOldOnes(t *testing.T) {
	before := everyChange("v1.36.8")
	after := upgraded(before)
	if want := []Running{controlPlane("cp", "v1.37.4"), worker("w", "v1.37.4")}; !slices.Equal(after.Nodes, want) {
		t.Errorf("after: %v, want %v", after.Nodes, want)
	}
	if before.Nodes[0] != controlPlane("cp", "v1.36.8") {
		t.Errorf("before is now %v", before.Nodes)
	}
}

func TestADeleteHasOnePathSegmentEvenWithAProviderNameThatSpansLines(t *testing.T) {
	action := dns.Action{ID: "old/name\nstep vms: done\x1b", Change: dns.Change{Kind: dns.DeleteRecord, Record: dns.Record{Name: "old/name\nstep vms: done\x1b", Type: "A"}}}
	plan, err := syncplan.New(Sync(Facts{DNS: true}, Changes{DNS: []dns.Action{action}}))
	if err != nil {
		t.Fatal(err)
	}
	got := ids(t, plan)
	if len(got) != 1 || got[0] != "dns-deletes/old%2Fname%0Astep%20vms:%20done%1B" {
		t.Errorf("delete IDs: %q", got)
	}
}

func TestADeleteNeedsTheUpgradeAndDNSWritesWhenTheMachinesHaveNoChange(t *testing.T) {
	f := everyChange("v1.36.8")
	f.VMs = false
	c := changesFor(f)
	c.DNS = append(c.DNS, dns.Action{ID: "old", Change: dns.Change{Kind: dns.DeleteRecord, Zone: "ci", Provider: "main", Record: dns.Record{Name: "old.ci", Type: "A"}}})
	plan, err := syncplan.New(Sync(f, c))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		" 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time",
		" 2. DNS: zone ci made",
		" 3. Files: ",
		" 4. DNS: delete the marker of old.ci A, which is gone, from ci at main    after 1, 2",
	}
	if got := plan.List(); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
