// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// workstationWith is a Linux whose `ip` lists links of these aliases, each name to its alias.
func workstationWith(t *testing.T, aliases map[string]string) (*Linux, *scriptedExec) {
	t.Helper()
	var links []map[string]string
	for name, alias := range aliases {
		links = append(links, map[string]string{"ifname": name, "ifalias": alias})
	}
	slices.SortFunc(links, func(a, b map[string]string) int { return strings.Compare(a["ifname"], b["ifname"]) })
	listed, err := json.Marshal(links)
	must(t, err)
	run := &scriptedExec{answers: map[string]string{"ip -details -json link show": string(listed), "ip -json -4 address show": "[]"}, failing: map[string]bool{}}
	return &Linux{Tools: iproute.Tools{Exec: run.exec}}, run
}

// changes are the calls that set something.
func changes(run *scriptedExec) []string {
	return slices.DeleteFunc(slices.Clone(run.asked), func(line string) bool { return strings.HasPrefix(line, "ip ") })
}

func TestARepairGivesEveryUsersLinksPlainDNSAndNoOtherInterface(t *testing.T) {
	sys, run := workstationWith(t, map[string]string{
		"a8s0": protocol.LinkOwner{UID: 1000, Namespace: "dev", NetNS: 7}.Alias(),
		"a8s1": protocol.LinkOwner{UID: 1001, Namespace: "lab", NetNS: 8}.Alias(),
		"a8s2": "",
		"a8s3": "somebody's",
		"eth0": "",
	})
	repaired, err := sys.RepairLinks(context.Background())
	must(t, err)
	if want := []string{"a8s0", "a8s1"}; !slices.Equal(repaired, want) {
		t.Errorf("repaired %q, want %q", repaired, want)
	}
	want := []string{"resolvectl dnsovertls a8s0 no", "resolvectl dnssec a8s0 no", "resolvectl dnsovertls a8s1 no", "resolvectl dnssec a8s1 no"}
	if got := changes(run); !slices.Equal(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
}

func TestALinkThatCannotBeRepairedIsNamedAndStopsNoOther(t *testing.T) {
	sys, run := workstationWith(t, map[string]string{
		"a8s0": protocol.LinkOwner{UID: 1000, Namespace: "dev", NetNS: 7}.Alias(),
		"a8s1": protocol.LinkOwner{UID: 1000, Namespace: "lab", NetNS: 8}.Alias(),
	})
	run.failing["resolvectl dnsovertls a8s0 no"] = true
	repaired, err := sys.RepairLinks(context.Background())
	if err == nil || !strings.Contains(err.Error(), "a8s0") || strings.Contains(err.Error(), "a8s1") {
		t.Errorf("the error is %v", err)
	}
	if want := []string{"a8s1"}; !slices.Equal(repaired, want) {
		t.Errorf("repaired %q, want %q", repaired, want)
	}
	want := []string{"resolvectl dnsovertls a8s0 no", "resolvectl dnsovertls a8s1 no", "resolvectl dnssec a8s1 no"}
	if got := changes(run); !slices.Equal(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
}
