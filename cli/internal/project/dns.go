// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// DNS is the project's DNS: its providers, its infra domain and its app zones.
type DNS struct {
	// Infra is the domain every cluster's infra zone is under, the provider that serves it, and the zone of Zones that
	// sync delegates it from when it makes the domain's zone.
	Infra struct {
		Zone     string `yaml:"zone"`
		Provider string `yaml:"provider"`
		Parent   string `yaml:"parent"`
	} `yaml:"infra"`
	Providers map[string]DNSProvider `yaml:"providers"`
	// Zones are the app zones, by name.
	Zones map[string]DNSZone `yaml:"zones"`

	hasACMEEmail bool // a leftover acme_email key, also one with no value
}

// DNSProvider is one account at a DNS provider.
type DNSProvider struct {
	// Driver is the <driver> of autark8s-dns-<driver>.
	Driver string `yaml:"driver"`
	// Settings go to the driver as they are.
	Settings map[string]any `yaml:"settings"`
	// Credentials is the encrypted file of the driver's credentials, relative to the project's root.
	Credentials string `yaml:"credentials"`
	// Image is the repository of the driver's image, without a tag; empty for a driver the platform publishes.
	Image string `yaml:"image"`
}

// DNSZone is an app zone. A zone with a parent is made by sync and delegated from it; one without exists already.
type DNSZone struct {
	Provider string `yaml:"provider"`
	Parent   string `yaml:"parent"`
}

var (
	dnsLabel           = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	dnsDriver          = regexp.MustCompile(`^[a-z0-9]+$`)
	dnsCredentialsFile = regexp.MustCompile(`^dns/[^/]+\.sops\.ya?ml$`)
	dnsImage           = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?(/[a-z0-9._-]+)+$`)
)

// ParseDNS is dns of the settings, the value of the project file, and refuses one that uses a name it does not state. A project with no DNS gives an empty one.
func ParseDNS(settings *yamledit.Node) (DNS, error) {
	var file struct {
		DNS DNS `yaml:"dns"`
	}
	var keys struct {
		DNS map[string]any `yaml:"dns"`
	}
	err := settings.Decode(&file)
	if err == nil {
		err = settings.Decode(&keys)
	}
	if err != nil {
		return DNS{}, fmt.Errorf("%s: %w", File, err)
	}
	d := file.DNS
	_, d.hasACMEEmail = keys.DNS["acme_email"]
	if err := d.check(); err != nil {
		return DNS{}, fmt.Errorf("%s: %w", File, err)
	}
	return d, nil
}

// Stated says the project states a DNS provider or zone.
func (d DNS) Stated() bool {
	return d.Infra.Zone != "" || len(d.Providers) > 0 || len(d.Zones) > 0
}

// WrittenProviders are the providers of the zones that a cluster naming appZones writes, sorted.
func (d DNS) WrittenProviders(appZones []string) []string {
	var names []string
	if d.Infra.Zone != "" && d.Infra.Provider != "" {
		names = append(names, d.Infra.Provider)
	}
	for _, zone := range appZones {
		if z, ok := d.Zones[zone]; ok {
			names = append(names, z.Provider)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

const (
	// DNSWriterFile is the name of the file with a provider's writer credentials in a cluster's controllers folder.
	DNSWriterFile = "dns-%s.sops.yaml"
	// DNSNamespace holds the bridge, each external-dns and their Secrets.
	DNSNamespace = "external-dns"
)

// DNSCredentialsPath is the file of the project's own credentials for the provider, relative to the project's root, as a command makes it.
func DNSCredentialsPath(provider string) string { return "dns/" + provider + ".sops.yaml" }

// DNSWriterPath is the file of the cluster's writer at the provider, relative to the project's root.
func DNSWriterPath(cluster, provider string) string {
	return path.Join("kubernetes", cluster, "controllers", fmt.Sprintf(DNSWriterFile, provider))
}

// DNSWriterSecret is the name of the Secret that file holds, in DNSNamespace.
func DNSWriterSecret(provider string) string { return "dns-" + provider }

// Held is a zone at a provider, with the name that the records written to it stay under.
type Held struct{ Name, Writes, Provider string }

// CheckSharedNames refuses two providers that hold one name: both external-dns would write every name under it.
func CheckSharedNames(held []Held) error {
	for i, a := range held {
		for _, b := range held[i+1:] {
			if a.Provider == b.Provider {
				continue
			}
			for _, n := range []string{a.Name, a.Writes} {
				if n == b.Name || n == b.Writes {
					return fmt.Errorf("dns.zones: %s at %s and %s at %s hold the same name %s: each name needs one provider", a.Name, a.Provider, b.Name, b.Provider, n)
				}
			}
		}
	}
	return nil
}

// CheckInfraName refuses a project that states no dns.infra.zone, and an api_hostname that is not below the cluster's
// infra zone, `<cluster>.<dns.infra.zone>`.
func (d DNS) CheckInfraName(cluster, apiHostname string) error {
	if d.Infra.Zone == "" {
		return fmt.Errorf("%s states no dns.infra.zone: add `dns: {infra: {zone: <the domain your clusters' names are under>}}` to it", File)
	}
	if zone := cluster + "." + d.Infra.Zone; !strings.HasSuffix(strings.ToLower(apiHostname), "."+zone) {
		return fmt.Errorf("api_hostname %s is not below the cluster's infra zone %s: give the cluster an api_hostname below it, or change dns.infra.zone in %s", apiHostname, zone, File)
	}
	return nil
}

func (d DNS) check() error {
	for _, name := range slices.Sorted(maps.Keys(d.Providers)) {
		p := d.Providers[name]
		switch {
		case !dnsLabel.MatchString(name):
			return fmt.Errorf("dns.providers.%s: a provider's name is lower-case letters, digits and dashes", name)
		case !dnsDriver.MatchString(p.Driver):
			return fmt.Errorf("dns.providers.%s.driver: %q is not a driver's name, such as azure or rfc2136", name, p.Driver)
		case !dnsCredentialsFile.MatchString(p.Credentials):
			return fmt.Errorf("dns.providers.%s.credentials: %q is not a file in dns/ named *.sops.yaml", name, p.Credentials)
		case p.Image != "" && !dnsImage.MatchString(p.Image):
			return fmt.Errorf("dns.providers.%s.image: %q is not an image's repository without a tag or digest, such as registry.example.com/acme/adi-driver-acme: sync tags it with the driver's version", name, p.Image)
		}
	}
	if d.hasACMEEmail {
		return fmt.Errorf("dns.acme_email was moved to certificates.issuers.%s.acme.email: run `autark8s update`, or move it to certificates.issuers.%s if already on this release", LetsEncryptDNS01, LetsEncryptDNS01)
	}
	if d.Infra.Zone != "" {
		if err := CheckZoneName(d.Infra.Zone); err != nil {
			return fmt.Errorf("dns.infra.zone: %w", err)
		}
	}
	if d.Infra.Provider != "" {
		if d.Infra.Zone == "" {
			return fmt.Errorf("dns.infra.provider needs dns.infra.zone")
		}
		if err := d.checkProvider("dns.infra.provider", d.Infra.Provider); err != nil {
			return err
		}
	}
	if err := d.checkInfraParent(); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(d.Zones)) {
		z := d.Zones[name]
		if err := CheckZoneName(name); err != nil {
			return fmt.Errorf("dns.zones: %w", err)
		}
		if err := d.checkProvider("dns.zones."+name+".provider", z.Provider); err != nil {
			return err
		}
		if name == d.Infra.Zone && d.Infra.Provider != "" && z.Provider != d.Infra.Provider {
			return fmt.Errorf("dns.infra has the zone %s at %s, and dns.zones.%s has it at %s: keep one provider for the zone", name, d.Infra.Provider, name, z.Provider)
		}
		if z.Parent == "" {
			continue
		}
		if err := d.checkParent("dns.zones."+name+".parent", name, z.Parent); err != nil {
			return err
		}
	}
	return nil
}

// checkInfraParent refuses a dns.infra.parent that can't hold the domain's delegation, or that the domain's own entry in dns.zones contradicts.
func (d DNS) checkInfraParent() error {
	infra := d.Infra
	if infra.Parent == "" {
		return nil
	}
	if infra.Provider == "" {
		return fmt.Errorf("dns.infra.parent needs dns.infra.provider")
	}
	if err := d.checkParent("dns.infra.parent", infra.Zone, infra.Parent); err != nil {
		return err
	}
	app := d.Zones[infra.Zone]
	if app.Parent != "" && app.Parent != infra.Parent {
		return fmt.Errorf("dns.infra.parent is %s, and dns.zones.%s has the parent %s: state the same parent, or take the parent out of dns.zones.%s", infra.Parent, infra.Zone, app.Parent, infra.Zone)
	}
	return nil
}

// checkParent refuses a parent, stated at key, that is not a zone of dns.zones above the zone.
func (d DNS) checkParent(key, zone, parent string) error {
	if _, ok := d.Zones[parent]; !ok {
		return fmt.Errorf("%s: %s is not in dns.zones", key, parent)
	}
	if !strings.HasSuffix(zone, "."+parent) {
		return fmt.Errorf("%s: %s is not below %s", key, zone, parent)
	}
	return nil
}

func (d DNS) checkProvider(key, name string) error {
	if _, ok := d.Providers[name]; !ok {
		return fmt.Errorf("%s: %q is not in dns.providers", key, name)
	}
	return nil
}

// CheckZoneName refuses a name that is not lower-case labels with no trailing dot.
func CheckZoneName(name string) error {
	labels := strings.Split(name, ".")
	if len(name) > 253 || len(labels) < 2 {
		return fmt.Errorf("%q is not a zone's name, such as infra.example.com", name)
	}
	for _, l := range labels {
		if !dnsLabel.MatchString(l) {
			return fmt.Errorf("%q is not a zone's name: lower-case labels, with no trailing dot", name)
		}
	}
	return nil
}
