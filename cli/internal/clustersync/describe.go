// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// kubernetesTitle says from which versions to which the upgrade goes.
func kubernetesTitle(f Facts) string {
	return fmt.Sprintf("Kubernetes %s -> %s, one component and one node at a time", f.From(), f.File)
}

// filesTitle counts the files that are written and removed.
func filesTitle(changes []entail.Change) string {
	removed := 0
	for _, c := range changes {
		if c.Action == entail.Remove {
			removed++
		}
	}
	var counts []string
	if written := len(changes) - removed; written > 0 {
		counts = append(counts, fmt.Sprintf("%d written", written))
	}
	if removed > 0 {
		counts = append(counts, fmt.Sprintf("%d removed", removed))
	}
	return "Files: " + strings.Join(counts, ", ")
}

// dnsTitle is the title of the DNS step and its lines; a zone that is its only change is in the title.
func dnsTitle(changes []dns.Change) (title string, lines []string) {
	zones, records, deletes := zoneLines(changes), []string{}, []string{}
	for _, c := range changes {
		switch c.Kind {
		case dns.WriteRecord, dns.ChangeAddresses:
			records = append(records, recordLine(c))
		case dns.DeleteRecord:
			deletes = append(deletes, recordLine(c))
		}
	}
	lines = slices.Concat(zones, records, deletes)
	if len(lines) == 1 && len(zones) == 1 {
		return "DNS: " + zones[0], nil
	}
	return "DNS", lines
}

// zoneLines say what becomes of each zone, in one line for each.
func zoneLines(changes []dns.Change) []string {
	type place struct{ zone, app string }
	var order []place
	done := map[place][]string{}
	for _, c := range changes {
		var what string
		switch c.Kind {
		case dns.MakeZone:
			what = "made"
		case dns.DelegateZone:
			what = "delegated"
			if len(c.Held) > 0 && !slices.Equal(c.Held, c.Record.Values) {
				what = "delegated to other name servers"
			}
		case dns.GrantZone:
			what = "granted to " + printable.Text(c.Writer)
		default:
			continue
		}
		at := place{zone: c.Zone}
		if c.App {
			at.app = "app "
		}
		if done[at] == nil {
			order = append(order, at)
		}
		done[at] = append(done[at], what)
	}
	var lines []string
	for _, at := range order {
		lines = append(lines, fmt.Sprintf("%szone %s %s", at.app, printable.Text(at.zone), list(done[at])))
	}
	return lines
}

// recordLine says what becomes of a record. What a provider holds is made printable.
func recordLine(c dns.Change) string {
	record, held := c.Record.Name+" "+c.Record.Type, strings.Join(c.Held, ", ")
	values := strings.Join(c.Record.Values, ", ")
	var line string
	switch {
	case c.Kind == dns.DeleteRecord && held == "":
		line = fmt.Sprintf("delete the marker of %s, which is gone, from %s at %s", record, c.Zone, c.Provider)
	case c.Kind == dns.DeleteRecord:
		line = fmt.Sprintf("DELETE %s %s from %s at %s", record, held, c.Zone, c.Provider)
	case c.Kind == dns.ChangeAddresses:
		line = fmt.Sprintf("change %s to %s, from %s", record, values, held)
	case held != "":
		line = fmt.Sprintf("mark %s %s, which exists, as the cluster's", record, values)
	default:
		line = fmt.Sprintf("write %s %s", record, values)
	}
	return printable.Text(line)
}
