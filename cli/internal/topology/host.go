// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Host is what the commands read from a host's topology file.
type Host struct {
	Name    string
	Region  string
	Address string
	// LibvirtURI is where OpenTofu makes the host's VMs.
	LibvirtURI string
	// ServerNumber is the provider_id when it is a server's number, else 0.
	ServerNumber int
	CPUs         CPUs
	VolumeGroups []string          // sorted
	Storage      *Storage          // nil when the file has no storage block
	DriveTypes   map[string]string // nvme, ssd or hdd, by drive id
}

// AtHetzner says whether the host is a server of Hetzner Robot.
func (h Host) AtHetzner() bool { return strings.HasSuffix(h.Region, ".hetzner") }

// CPUs are the CPU numbers of a host's exclusive and shared pools.
type CPUs struct {
	Exclusive []int `yaml:"exclusive"`
	Shared    []int `yaml:"shared"`
}

// Storage is a host's storage block.
type Storage struct {
	Arrays       map[string]Array  `yaml:"arrays"`
	System       Volume            `yaml:"system"`
	VolumeGroups map[string]Volume `yaml:"volume_groups"`
}

// Array is a RAID array over drives, by their ids.
type Array struct {
	RAID   string   `yaml:"raid"`
	Drives []string `yaml:"drives"`
}

// Volume is the system's storage or a volume group, on a drive or an array.
type Volume struct {
	On        string `yaml:"on"`
	Encrypted bool   `yaml:"encrypted"`
}

// ParseHostAddress reads the name, from the path, and the address of a host's topology file.
func ParseHostAddress(path string, raw []byte) (Host, error) {
	host := Host{Name: strings.TrimSuffix(filepath.Base(path), ".yaml")}
	document, err := yamledit.Parse(raw)
	if err == nil && len(document.Docs()) > 1 {
		err = errors.New("expected one YAML document")
	}
	if err == nil {
		err = document.Docs()[0].Get("address").Decode(&host.Address)
	}
	if err != nil {
		return Host{}, fmt.Errorf("%s: %w", path, err)
	}
	return host, nil
}

// CheckIPv4 refuses an address that is not an IPv4 address.
func CheckIPv4(address string) error {
	if addr, err := netip.ParseAddr(address); err != nil || !addr.Is4() {
		return fmt.Errorf("address %q is not an IPv4 address", address)
	}
	return nil
}

// ReadHostText is the text of the host's topology file, refused when its name is wrong or it is missing.
func ReadHostText(root, host string) ([]byte, error) {
	raw, err := ReadNamed(root, HostKind, host)
	if errors.Is(err, os.ErrNotExist) {
		return nil, NoHostFile(host)
	}
	return raw, err
}

// HostParts judges the named top-level fields of the text of a host's topology file, and gives what they state; it neither
// judges nor gives another field. The path is relative to the project.
func HostParts(path string, raw []byte, parts ...string) (Host, error) {
	parts = append([]string{"name"}, parts...)
	if _, err := validate(path, raw, schema("host", parts...)); err != nil {
		return Host{}, err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return Host{}, err
	}
	root := file.Docs()[0]
	if slices.Contains(parts, "provider_id") {
		if err := checkServerNumber(path, root); err != nil {
			return Host{}, err
		}
	}
	return hostOf(path, root, parts...)
}

// CheckOtherHostParts judges what HostParts does not for the named fields: each other field, and one the schema does not know.
func CheckOtherHostParts(path string, raw []byte, parts ...string) error {
	_, err := validate(path, raw, compile("host", func(schema map[string]any) { spare(schema, parts) }))
	if err != nil || slices.Contains(parts, "provider_id") {
		return err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	return checkServerNumber(path, file.Docs()[0])
}

// hostOf decodes the named fields of the host's topology file at path.
func hostOf(path string, root *yamledit.Node, parts ...string) (Host, error) {
	h := Host{DriveTypes: map[string]string{}}
	var hardware struct {
		Drives []struct {
			ID   string `yaml:"id"`
			Type string `yaml:"type"`
		} `yaml:"drives"`
	}
	fields := map[string]any{"name": &h.Name, "region": &h.Region, "address": &h.Address, "libvirt_uri": &h.LibvirtURI, "cpus": &h.CPUs, "storage": &h.Storage, "hardware": &hardware}
	for _, part := range parts {
		into, read := fields[part]
		if !read {
			continue
		}
		if err := root.Get(part).Decode(into); err != nil {
			return Host{}, fmt.Errorf("%s: %s: %w", path, part, err)
		}
	}
	if slices.Contains(parts, "provider_id") {
		h.ServerNumber, _ = serverNumber(root.Get("provider_id"))
	}
	if h.Storage != nil {
		h.VolumeGroups = slices.Sorted(maps.Keys(h.Storage.VolumeGroups))
	}
	for _, d := range hardware.Drives {
		h.DriveTypes[d.ID] = d.Type
	}
	return h, nil
}

// checkServerNumber refuses a provider_id that is no server's number in the file of a host at Hetzner.
func checkServerNumber(path string, root *yamledit.Node) error {
	id := root.Get("provider_id")
	region, _ := root.Get("region").Text()
	if _, ok := serverNumber(id); ok || !id.Exists() || !(Host{Region: region}).AtHetzner() {
		return nil
	}
	return &RuleError{strings.TrimSuffix(filepath.Base(path), ".yaml") + ": provider_id must be a positive decimal server number"}
}

// serverNumber reads the digits of a provider_id as they are written, so that a leading zero makes no octal number.
func serverNumber(id *yamledit.Node) (int, bool) {
	var value any
	var written string
	if id.Decode(&value) != nil || id.Decode(&written) != nil {
		return 0, false
	}
	switch value.(type) {
	case int, string:
	default:
		return 0, false
	}
	n, err := strconv.Atoi(written)
	if err != nil || n < 1 || strings.HasPrefix(written, "+") {
		return 0, false
	}
	return n, true
}
