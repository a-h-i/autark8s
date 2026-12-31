// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import "testing"

func TestASubnetIsReadFromNetworkAndGateway(t *testing.T) {
	for _, c := range []struct {
		text, cidr, gateway, want string
	}{
		{text: "192.0.2.0/28=192.0.2.1", cidr: "192.0.2.0/28", gateway: "192.0.2.1"},
		{text: "2001:db8::/64=2001:db8::1", cidr: "2001:db8::/64", gateway: "2001:db8::1"},
		{text: "192.0.2.5/28=192.0.2.1", cidr: "192.0.2.5/28", gateway: "192.0.2.1"},
		{text: "192.0.2.0/28", want: `subnet "192.0.2.0/28": write it as <network>/<mask>=<gateway>`},
		{text: "192.0.2.0=192.0.2.1", want: `subnet "192.0.2.0=192.0.2.1": write it as <network>/<mask>=<gateway>`},
		{text: "192.0.2.0/28=", want: `subnet "192.0.2.0/28=": write it as <network>/<mask>=<gateway>`},
	} {
		got, err := ParseSubnet(c.text)
		switch {
		case c.want != "":
			if err == nil || err.Error() != c.want {
				t.Errorf("%s: %v", c.text, err)
			}
		case err != nil || got.CIDR() != c.cidr || got.Gateway != c.gateway:
			t.Errorf("%s: %v, %+v", c.text, err, got)
		}
	}
}

func TestABlockIsReadFromACIDRAndABareAddressIsOneAddress(t *testing.T) {
	for _, c := range []struct{ text, cidr, want string }{
		{text: "192.0.2.8/30", cidr: "192.0.2.8/30"},
		{text: "192.0.2.9/30", cidr: "192.0.2.9/30"},
		{text: "192.0.2.2", cidr: "192.0.2.2/32"},
		{text: "2001:db8::1", cidr: "2001:db8::1/128"},
		{text: "192.0.2", want: `address "192.0.2" is not an IPv4 address or block`},
		{text: "192.0.2.2/33", want: `address "192.0.2.2/33" is not an IPv4 address or block`},
		{text: "fe80::1%eth0", want: `address "fe80::1%eth0" is not an IPv4 address or block`},
	} {
		got, err := ParseBlock(c.text)
		switch {
		case c.want != "":
			if err == nil || err.Error() != c.want {
				t.Errorf("%s: %v", c.text, err)
			}
		case err != nil || got.CIDR() != c.cidr:
			t.Errorf("%s: %v, %+v", c.text, err, got)
		}
	}
}
