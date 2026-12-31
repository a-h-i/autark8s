// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// The limits of the address rules, which the OpenTofu module holds too.
const (
	minSubnetMask       = 24
	maxSubnetMask       = 30
	maxClusterAddresses = 31
	maxRoutingSubnets   = 43
)

// AddressError is every breach of the address rules that was found, one line each.
type AddressError struct{ Faults []error }

func (e *AddressError) Error() string { return errors.Join(e.Faults...).Error() }

func addressError(faults []error) error {
	if len(faults) == 0 {
		return nil
	}
	return &AddressError{faults}
}

// InFile puts the file before each breach of an AddressError, and before any other error once.
func InFile(path string, err error) error {
	var breaches *AddressError
	if !errors.As(err, &breaches) {
		return fmt.Errorf("%s: %w", path, err)
	}
	lines := make([]error, len(breaches.Faults))
	for i, fault := range breaches.Faults {
		lines[i] = fmt.Errorf("%s: %w", path, fault)
	}
	return errors.Join(lines...)
}

// CheckSubnets refuses subnets that break an address rule.
func CheckSubnets(subnets []Subnet) error { return addressError(subnetFaults(subnets)) }

// CheckAddresses refuses a block of added that breaks an address rule, alone or beside those of held, which are not judged.
func CheckAddresses(vswitch string, subnets []Subnet, held, added map[string][]AddressBlock) error {
	return addressError(blockFaults(vswitch, subnets, held, added))
}

// CheckVSwitchAddresses refuses every breach of the address rules by a vSwitch's subnets and blocks.
func CheckVSwitchAddresses(vswitch string, subnets []Subnet, blocks map[string][]AddressBlock) error {
	return addressError(append(subnetFaults(subnets), blockFaults(vswitch, subnets, nil, blocks)...))
}

// CheckVSwitchFile is CheckVSwitchAddresses for the text of a vSwitch file that its schema takes, with the file before each breach.
func CheckVSwitchFile(path string, raw []byte) error {
	var file struct {
		Subnets  []Subnet `yaml:"subnets"`
		Clusters map[string]struct {
			Addresses []AddressBlock `yaml:"addresses"`
		} `yaml:"clusters"`
	}
	document, err := yamledit.Parse(raw)
	if err == nil {
		err = document.Docs()[0].Decode(&file)
	}
	if err == nil {
		blocks := map[string][]AddressBlock{}
		for name, on := range file.Clusters {
			blocks[name] = on.Addresses
		}
		err = CheckVSwitchAddresses(strings.TrimSuffix(filepath.Base(path), ".yaml"), file.Subnets, blocks)
	}
	if err != nil {
		return InFile(path, err)
	}
	return nil
}

func subnetFaults(subnets []Subnet) []error {
	var faults []error
	report := func(format string, args ...any) { faults = append(faults, fmt.Errorf(format, args...)) }
	seen := map[netip.Prefix]bool{}
	routed := 0
	for _, s := range subnets {
		if s.Mask == nil {
			report("subnet %s has no mask", printable.Text(s.IP))
			continue
		}
		p, err := netip.ParsePrefix(s.CIDR())
		if err != nil {
			report("subnet %s is not an IP address with a mask", printable.Text(s.CIDR()))
			continue
		}
		if seen[p] {
			report("subnet %s is listed twice", s.CIDR())
			continue
		}
		seen[p] = true
		if p.Addr().Is4() {
			routed++
		}
		if p.Masked() != p {
			report("subnet %s is not aligned: the /%d there is %s", s.CIDR(), p.Bits(), p.Masked())
		}
		inRange := p.Bits() >= minSubnetMask && p.Bits() <= maxSubnetMask
		if p.Addr().Is4() && !inRange {
			report("subnet %s: the mask must be %d to %d", s.CIDR(), minSubnetMask, maxSubnetMask)
		}
		gateway, err := netip.ParseAddr(s.Gateway)
		switch {
		case err != nil || gateway.Zone() != "":
			report("gateway %s is not an IP address", printable.Text(s.Gateway))
		case !p.Addr().Is4():
			// The provider may route an IPv6 subnet through a link-local gateway.
			if !gateway.Is6() {
				report("gateway %s is not an IPv6 address, as its subnet %s is", s.Gateway, s.CIDR())
			}
		case !p.Masked().Contains(gateway):
			report("gateway %s is outside its subnet %s", s.Gateway, s.CIDR())
		case inRange && gateway == p.Masked().Addr():
			report("gateway %s is the network address of %s: use another address in it", s.Gateway, s.CIDR())
		case inRange && gateway == broadcast(p):
			report("gateway %s is the broadcast address of %s: use another address in it", s.Gateway, s.CIDR())
		}
	}
	if routed > maxRoutingSubnets {
		report("%d IPv4 subnets: at most %d", routed, maxRoutingSubnets)
	}
	return faults
}

// broadcast is the last address of an IPv4 prefix.
func broadcast(p netip.Prefix) netip.Addr {
	network := p.Masked().Addr().As4()
	last := binary.BigEndian.Uint32(network[:]) | uint32(uint64(1)<<(32-p.Bits())-1)
	return netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, last)))
}

// routedSubnet is an IPv4 subnet with the addresses a cluster's block may not hold.
type routedSubnet struct {
	Subnet
	prefix netip.Prefix
}

// heldBlock is an IPv4 block that a cluster has.
type heldBlock struct {
	cluster, cidr string
	prefix        netip.Prefix
}

// size is the number of addresses in the block.
func (b heldBlock) size() uint64 { return uint64(1) << (32 - b.prefix.Bits()) }

func blockFaults(vswitch string, subnets []Subnet, held, added map[string][]AddressBlock) []error {
	var faults []error
	report := func(format string, args ...any) { faults = append(faults, fmt.Errorf(format, args...)) }
	var routed []routedSubnet
	for _, s := range subnets {
		if s.Mask == nil {
			continue
		}
		if p, err := netip.ParsePrefix(s.CIDR()); err == nil && p.Addr().Is4() {
			routed = append(routed, routedSubnet{s, p.Masked()})
		}
	}
	var taken []heldBlock
	sizes := map[string]uint64{}
	take := func(cluster string, b AddressBlock) (heldBlock, bool) {
		p, err := netip.ParsePrefix(b.CIDR())
		if err != nil || !p.Addr().Is4() {
			return heldBlock{}, false
		}
		return heldBlock{cluster, b.CIDR(), p.Masked()}, true
	}
	for _, c := range slices.Sorted(maps.Keys(held)) {
		for _, b := range held[c] {
			if block, ok := take(c, b); ok {
				taken = append(taken, block)
				sizes[c] += block.size()
			}
		}
	}
	for _, c := range slices.Sorted(maps.Keys(added)) {
		if len(added[c]) == 0 {
			continue
		}
		if len(routed) == 0 {
			kind := "subnet"
			if len(subnets) > 0 {
				kind = "IPv4 subnet"
			}
			report("vSwitch %s has no %s, so %s can't have a public address on it", vswitch, kind, c)
			continue
		}
		for _, b := range added[c] {
			block, ok := take(c, b)
			if !ok {
				report("%s is not an IPv4 block", b.CIDR())
				continue
			}
			if typed, _ := netip.ParseAddr(b.IP); typed != block.prefix.Addr() {
				report("%s is not aligned: the /%d there is %s", b.CIDR(), b.Prefix, block.prefix)
			}
			reserved, inside := reservedFaults(block, b, routed)
			faults = append(faults, reserved...)
			if !inside {
				report("%s is outside the vSwitch's subnets", block.cidr)
			}
			for _, other := range taken {
				if other.prefix.Overlaps(block.prefix) {
					report("%s overlaps %s, which cluster %s holds", block.cidr, other.cidr, other.cluster)
				}
			}
			taken = append(taken, block)
			sizes[c] += block.size()
		}
	}
	for _, c := range slices.Sorted(maps.Keys(added)) {
		if len(added[c]) > 0 && sizes[c] > maxClusterAddresses {
			report("%d public addresses for cluster %s: at most %d", sizes[c], c, maxClusterAddresses)
		}
	}
	return faults
}

// reservedFaults refuses a block that holds an address its subnet keeps for itself, and says whether a subnet takes the block.
func reservedFaults(block heldBlock, typed AddressBlock, subnets []routedSubnet) (faults []error, inside bool) {
	for _, s := range subnets {
		if s.prefix.Bits() > block.prefix.Bits() || !s.prefix.Contains(block.prefix.Addr()) {
			continue
		}
		inside = true
		gateway, _ := netip.ParseAddr(s.Gateway)
		for _, reserved := range []struct {
			what    string
			address netip.Addr
		}{{"network address", s.prefix.Addr()}, {"gateway", gateway}, {"broadcast address", broadcast(s.prefix)}} {
			switch {
			case !block.prefix.Contains(reserved.address):
			case block.prefix.IsSingleIP():
				faults = append(faults, fmt.Errorf("%s is the %s of %s: choose another address", typed.IP, reserved.what, s.CIDR()))
			default:
				faults = append(faults, fmt.Errorf("%s holds %s, the %s of %s: choose another address", block.cidr, reserved.address, reserved.what, s.CIDR()))
			}
		}
	}
	return faults, inside
}
