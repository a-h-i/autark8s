// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package report

import (
	"fmt"
	"io"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// ZoneAdded prints a zone that would be added.
func ZoneAdded(w io.Writer, name string, zone project.DNSZone) {
	fmt.Fprintf(w, "would add dns.zones.%s (%s) to %s\n", name, Zone(zone), project.File)
}

// ParentAdded prints a parent that would be added, and that it is taken to exist.
func ParentAdded(w io.Writer, name, provider string) {
	fmt.Fprintf(w, "info: %s is not in %s; it will be added at %s (assumed to exist there)\n", name, project.File, provider)
	ZoneAdded(w, name, project.DNSZone{Provider: provider})
}

// Zone is what dns.zones states of a zone, on one line.
func Zone(zone project.DNSZone) string {
	if zone.Parent != "" {
		return "provider: " + zone.Provider + ", parent: " + zone.Parent
	}
	return "provider: " + zone.Provider
}

// NoZones refuses a parent for a zone whose provider's driver can't make zones.
func NoZones(zone, provider string) error {
	return fmt.Errorf("the driver of %s %w: make the zone %s at %s yourself and omit --parent", provider, dns.ErrNoZones, zone, provider)
}
