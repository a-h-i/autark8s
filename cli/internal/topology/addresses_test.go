// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import "testing"

func TestAddressRulesNameEachBreach(t *testing.T) {
	mask := func(m int) *int { return &m }
	public := []Subnet{{IP: "192.0.2.0", Mask: mask(29), Gateway: "192.0.2.1"}}
	v6 := Subnet{IP: "2001:db8::", Mask: mask(64), Gateway: "fe80::1"}
	blocks := func(b ...AddressBlock) map[string][]AddressBlock { return map[string][]AddressBlock{"small": b} }
	for name, c := range map[string]struct {
		subnets []Subnet
		held    map[string][]AddressBlock
		added   map[string][]AddressBlock
		want    string
	}{
		"a wider block over the reserved addresses": {public, nil, blocks(AddressBlock{"192.0.2.0", 31}),
			"192.0.2.0/31 holds 192.0.2.0, the network address of 192.0.2.0/29: choose another address\n" +
				"192.0.2.0/31 holds 192.0.2.1, the gateway of 192.0.2.0/29: choose another address"},
		"a held block that is wrong is not judged": {public, blocks(AddressBlock{"192.0.2.1", 32}), blocks(AddressBlock{"192.0.2.2", 32}), ""},
		"only IPv6 subnets":                        {[]Subnet{v6}, nil, blocks(AddressBlock{"192.0.2.2", 32}), "vSwitch public has no IPv4 subnet, so small can't have a public address on it"},
		"an IPv6 block":                            {public, nil, blocks(AddressBlock{"2001:db8::2", 128}), "2001:db8::2/128 is not an IPv4 block"},
		"no blocks without a subnet":               {nil, nil, blocks(), ""},
		"outside blocks overlap and count": {public, map[string][]AddressBlock{"t": {{"203.0.113.2", 32}}}, blocks(AddressBlock{"203.0.113.0", 27}),
			"203.0.113.0/27 is outside the vSwitch's subnets\n" +
				"203.0.113.0/27 overlaps 203.0.113.2/32, which cluster t holds\n" +
				"32 public addresses for cluster small: at most 31"},
	} {
		err := CheckAddresses("public", c.subnets, c.held, c.added)
		if got := text(err); got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, c.want)
		}
	}
	for name, c := range map[string]struct {
		subnets []Subnet
		want    string
	}{
		"a link-local IPv6 gateway": {[]Subnet{v6}, ""},
		"an IPv4 gateway of an IPv6 subnet": {[]Subnet{{IP: "2001:db8::", Mask: mask(64), Gateway: "192.0.2.1"}},
			"gateway 192.0.2.1 is not an IPv6 address, as its subnet 2001:db8::/64 is"},
		"a gateway with a newline": {[]Subnet{{IP: "192.0.2.0", Mask: mask(29), Gateway: "bad\nnext"}},
			"gateway bad?next is not an IP address"},
		"a zone with a newline": {[]Subnet{{IP: "192.0.2.0", Mask: mask(29), Gateway: "fe80::1%a\nb"}},
			"gateway fe80::1%a?b is not an IP address"},
		"a subnet address with a newline": {[]Subnet{{IP: "bad\n", Mask: mask(29), Gateway: "192.0.2.1"}},
			"subnet bad?/29 is not an IP address with a mask"},
		"listed twice": {append(public, public...), "subnet 192.0.2.0/29 is listed twice"},
	} {
		if got := text(CheckSubnets(c.subnets)); got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, c.want)
		}
	}
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
