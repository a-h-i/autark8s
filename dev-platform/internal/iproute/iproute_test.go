// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package iproute

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func prefixes(texts ...string) []netip.Prefix {
	var parsed []netip.Prefix
	for _, text := range texts {
		parsed = append(parsed, netip.MustParsePrefix(text))
	}
	return parsed
}

// answering is an Exec that prints one text for every command.
func answering(text string) Exec {
	return func(context.Context, string, string, ...string) (string, error) { return text, nil }
}

func TestRoutesReadsDefaultSubnetHostAndLocalRoutes(t *testing.T) {
	// The output of iproute2 7.0.0, cut to the fields a reader could meet.
	routes, err := Tools{Exec: answering(`[
{"dst":"default","gateway":"192.168.1.254","dev":"enp13s0","protocol":"dhcp","metric":100,"flags":[]},
{"dst":"172.17.0.0/16","dev":"docker0","protocol":"kernel","scope":"link","flags":["linkdown"]},
{"dst":"10.8.0.5","gateway":"10.8.0.1","dev":"tun0","table":"51820","flags":[]},
{"type":"local","dst":"198.51.100.1","dev":"a8s0","table":"local","protocol":"kernel","scope":"host","flags":[]}
]`)}.Routes(context.Background())
	must(t, err)
	want := []Route{
		{Dst: netip.MustParsePrefix("0.0.0.0/0"), Via: netip.MustParseAddr("192.168.1.254"), Dev: "enp13s0"},
		{Dst: netip.MustParsePrefix("172.17.0.0/16"), Dev: "docker0"},
		{Dst: netip.MustParsePrefix("10.8.0.5/32"), Via: netip.MustParseAddr("10.8.0.1"), Dev: "tun0"},
		{Dst: netip.MustParsePrefix("198.51.100.1/32"), Dev: "a8s0", Type: "local"},
	}
	if !reflect.DeepEqual(routes, want) {
		t.Errorf("got  %+v\nwant %+v", routes, want)
	}
}

func TestOutputThatIsNotWhatIPPrintsIsAnError(t *testing.T) {
	for _, text := range []string{"", "not JSON", `[{"dst":"no address","dev":"x"}]`} {
		if _, err := (Tools{Exec: answering(text)}).Routes(context.Background()); err == nil {
			t.Errorf("%q read as routes", text)
		}
	}
}

const namespaceVar = "AUTARK8S_DEV_IPROUTE_TEST_IN_NAMESPACE"

// inNamespace runs the test again as root of a private user and network namespace, and says whether this run is that one.
func inNamespace(t *testing.T) bool {
	t.Helper()
	if os.Getenv(namespaceVar) != "" {
		return true
	}
	unshare := []string{"--user", "--map-root-user", "--net"}
	probe := "ip link add name p type bridge vlan_filtering 1 && ip link add link p name p.4000 type vlan id 4000 && ip tuntap add dev pt mode tap user 0 && bridge vlan show"
	if out, err := exec.Command("unshare", append(unshare, "sh", "-c", probe)...).CombinedOutput(); err != nil {
		t.Skipf("this machine gives no private network namespace with bridges, VLANs and taps: %v: %s", err, out)
	}
	cmd := exec.Command("unshare", append(unshare, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")...)
	cmd.Env = append(os.Environ(), namespaceVar+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("in the namespace: %v\n%s", err, out)
	}
	return false
}

// TestLinksOnARealKernel makes, reads and removes a bridge, a VLAN interface and taps on the kernel of a private namespace.
func TestLinksOnARealKernel(t *testing.T) {
	if !inNamespace(t) {
		return
	}
	ctx := context.Background()
	tools := Tools{Exec: RunTool}
	carries := func(port string) bool {
		t.Helper()
		out, err := RunTool(ctx, "", "bridge", "-json", "vlan", "show", "dev", port)
		must(t, err)
		return strings.Contains(out, `"vlan":4000`)
	}
	links := func() []Link {
		t.Helper()
		found, err := tools.Links(ctx)
		must(t, err)
		slices.SortFunc(found, func(a, b Link) int { return strings.Compare(a.Name, b.Name) })
		return found
	}

	must(t, tools.AddBridge(ctx, "br0"))
	must(t, tools.AddAddress(ctx, "br0", netip.MustParsePrefix("198.51.100.1/24")))
	must(t, tools.AddBridgeVLAN(ctx, "br0", 4000))
	must(t, tools.AddVLAN(ctx, "br0.4000", "br0", 4000))
	must(t, tools.AddAddress(ctx, "br0.4000", netip.MustParsePrefix("192.0.2.1/29")))
	for _, tap := range []string{"h1", "h2"} {
		must(t, tools.AddTap(ctx, tap, 0))
		must(t, tools.BringUp(ctx, tap, "br0"))
	}
	must(t, tools.AddPortVLAN(ctx, "h1", 4000))

	want := []Link{
		{Name: "br0", Kind: "bridge", Addresses: prefixes("198.51.100.1/24")},
		{Name: "br0.4000", Kind: "vlan", Parent: "br0", VLAN: 4000, Addresses: prefixes("192.0.2.1/29")},
		{Name: "h1", Kind: "tun", Master: "br0"},
		{Name: "h2", Kind: "tun", Master: "br0"},
		{Name: "lo"},
	}
	if got := links(); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if !carries("br0") || !carries("h1") || carries("h2") {
		t.Errorf("VLAN 4000 is carried by the bridge %v, h1 %v, h2 %v; want the bridge and h1", carries("br0"), carries("h1"), carries("h2"))
	}

	must(t, tools.DeletePortVLAN(ctx, "h1", 4000))
	must(t, tools.DeleteLink(ctx, "br0.4000"))
	must(t, tools.DeleteBridgeVLAN(ctx, "br0", 4000))
	if carries("br0") || carries("h1") {
		t.Error("VLAN 4000 is still carried after it was taken off")
	}
	must(t, tools.DeleteAddress(ctx, "br0", netip.MustParsePrefix("198.51.100.1/24")))
	for _, link := range []string{"h1", "h2", "br0"} {
		must(t, tools.DeleteLink(ctx, link))
	}
	if got := links(); !reflect.DeepEqual(got, []Link{{Name: "lo"}}) {
		t.Errorf("after the removals the links are %+v", got)
	}
}
