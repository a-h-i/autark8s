// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const namespaceVar = "AUTARK8S_DEV_NETD_TEST_IN_NAMESPACE"

// namespaceExec runs the kernel's tools for real and hides the ones that would reach the workstation's own daemons.
func namespaceExec(ctx context.Context, stdin, tool string, args ...string) (string, error) {
	switch tool {
	case "ip", "bridge", "nft":
		return RunTool(ctx, stdin, tool, args...)
	}
	return "", &ToolError{Tool: tool, Args: args, Missing: true}
}

// inNamespace runs the test again as root of a private user and network namespace, where the workstation's network is out of reach, and says whether this run is that one.
func inNamespace(t *testing.T) bool {
	t.Helper()
	if os.Getenv(namespaceVar) != "" {
		return true
	}
	unshare := []string{"unshare", "--user", "--map-root-user", "--net"}
	probe := "ip link add name p type bridge && ip link add link p name p.4000 type vlan id 4000 && ip tuntap add dev pt mode tap user 0 && bridge vlan show && nft list ruleset"
	if out, err := exec.Command(unshare[0], append(unshare[1:], "sh", "-c", probe)...).CombinedOutput(); err != nil {
		t.Skipf("this machine gives no private network namespace with bridges, VLANs, taps and nftables: %v: %s", err, out)
	}
	cmd := exec.Command(unshare[0], append(unshare[1:], os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")...)
	cmd.Env = append(os.Environ(), namespaceVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("in the namespace: %v\n%s", err, out)
	}
	t.Logf("in the namespace:\n%s", out)
	return false
}

// TestTheRequestsOnARealKernel runs the requests on the kernel of a private namespace.
func TestTheRequestsOnARealKernel(t *testing.T) {
	if !inNamespace(t) {
		return
	}

	ctx := context.Background()
	forwarding := filepath.Join(t.TempDir(), "ip_forward")
	must(t, os.WriteFile(forwarding, []byte("1\n"), 0o600))
	sys := &Linux{Exec: namespaceExec, UFWConfig: filepath.Join(t.TempDir(), "ufw.conf"), ForwardingFile: forwarding}
	m := NewManager(sys)
	tool := func(name string, args ...string) string {
		t.Helper()
		out, err := RunTool(ctx, "", name, args...)
		must(t, err)
		return out
	}

	// A bridge and a tap as a daemon killed between making and marking them leaves them.
	tool("ip", "link", "add", "name", "a8s0", "type", "bridge")
	tool("ip", "tuntap", "add", "dev", "a8s0-h1", "mode", "tap", "user", "0")

	// A tap as a daemon killed between marking it and joining it to the bridge leaves it.
	tool("ip", "tuntap", "add", "dev", "a8s0-h2", "mode", "tap", "user", "0")
	tool("ip", "link", "set", "dev", "a8s0-h2", "alias", uplinkAlias(0))

	// Every request twice: the second finds what the first made.
	for range 2 {
		_, err := m.CreateNetwork(ctx, 0, 0, networkSpec("198.51.100.1/24"))
		must(t, err)
		for _, host := range []int{1, 2} {
			_, err = m.CreateUplink(ctx, 0, host, 0)
			must(t, err)
		}
		_, err = m.CreateVSwitch(ctx, 0, 4000, 0, vswitchSpec("192.0.2.1/29"))
		must(t, err)
		must(t, m.Attach(ctx, 0, 4000, 1, 0))
	}

	links, err := sys.Links(ctx)
	must(t, err)
	slices.SortFunc(links, func(a, b Link) int { return strings.Compare(a.Name, b.Name) })
	want := []Link{
		{Name: "a8s0", Kind: "bridge", Alias: networkAlias(0), VLANFiltering: true, Addresses: prefixes("198.51.100.1/24")},
		{Name: "a8s0-h1", Kind: "tun", Master: "a8s0", Alias: uplinkAlias(0)},
		{Name: "a8s0-h2", Kind: "tun", Master: "a8s0", Alias: uplinkAlias(0)},
		{Name: "a8s0.4000", Kind: "vlan", Parent: "a8s0", VLAN: 4000, Alias: vswitchAlias, Addresses: prefixes("192.0.2.1/29")},
		{Name: "lo"},
	}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("the links are\n%+v, want\n%+v", links, want)
	}
	if attached := tool("bridge", "-json", "vlan", "show", "dev", "a8s0-h1"); !strings.Contains(attached, `"vlan":4000`) {
		t.Errorf("host 1's tap carries %s", attached)
	}
	forwarded := tool("nft", "list", "table", "ip6", "autark8s_dev_0")
	for _, part := range []string{
		"type filter hook forward priority filter; policy accept;",
		`iifname "a8s0" counter packets 0 bytes 0 drop`,
		`iifname "a8s0.*" counter packets 0 bytes 0 drop`,
	} {
		if !strings.Contains(forwarded, part) {
			t.Errorf("the IPv6 table lacks %q:\n%s", part, forwarded)
		}
	}
	if own := tool("bridge", "-json", "vlan", "show", "dev", "a8s0"); !strings.Contains(own, `"vlan":4000`) {
		t.Errorf("the bridge itself carries %s", own)
	}
	if other := tool("bridge", "-json", "vlan", "show", "dev", "a8s0-h2"); strings.Contains(other, `"vlan":4000`) {
		t.Errorf("host 2's tap carries %s", other)
	}
	table := tool("nft", "list", "table", "ip", "autark8s_dev_0")
	for _, part := range []string{
		"192.0.2.0/29, 198.51.100.0/24",
		"ip saddr @sources ip daddr != @sources masquerade",
		`iifname "a8s0" ip saddr != @sources counter packets 0 bytes 0 drop`,
		`iifname "a8s0.*" ip saddr != @sources counter packets 0 bytes 0 drop`,
	} {
		if !strings.Contains(table, part) {
			t.Errorf("the NAT table lacks %q:\n%s", part, table)
		}
	}

	_, err = m.CreateNetwork(ctx, 1, 0, networkSpec("198.51.100.129/25"))
	wantError(t, err, protocol.CodeConflict, "overlaps the route 198.51.100.0/24 on a8s0")

	must(t, m.Detach(ctx, 0, 4000, 1, 0))
	if detached := tool("bridge", "-json", "vlan", "show", "dev", "a8s0-h1"); strings.Contains(detached, `"vlan":4000`) {
		t.Errorf("after detaching, host 1's tap carries %s", detached)
	}

	must(t, m.RemoveNetwork(ctx, 0, 0))
	must(t, m.RemoveNetwork(ctx, 0, 0))
	links, err = sys.Links(ctx)
	must(t, err)
	if !reflect.DeepEqual(links, []Link{{Name: "lo"}}) {
		t.Errorf("after removal the links are %+v", links)
	}
	if rules := tool("nft", "list", "ruleset"); strings.TrimSpace(rules) != "" {
		t.Errorf("after removal nftables holds:\n%s", rules)
	}
}
