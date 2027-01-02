// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// scriptedExec answers command lines from a script and records every one asked.
type scriptedExec struct {
	answers map[string]string
	failing map[string]bool
	asked   []string
}

func (s *scriptedExec) exec(_ context.Context, _, tool string, args ...string) (string, error) {
	line := tool + " " + strings.Join(args, " ")
	s.asked = append(s.asked, line)
	if s.failing[line] {
		return s.answers[line], &ToolError{Tool: tool, Args: args, Stderr: "failed", ExitCode: 1}
	}
	return s.answers[line], nil
}

// settings are a folder of the kernel's network settings, as a new link has them.
func settings(t *testing.T, all string) string {
	t.Helper()
	dir := t.TempDir()
	for path, value := range map[string]string{
		"ipv4/conf/a8s0/rp_filter": "2", "ipv4/conf/a8s0/forwarding": "1", "ipv4/conf/a8s0/accept_redirects": "1",
		"ipv6/conf/a8s0/disable_ipv6": "0", "ipv4/conf/all/rp_filter": all,
	} {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o700))
		must(t, os.WriteFile(filepath.Join(dir, path), []byte(value+"\n"), 0o600))
	}
	return dir
}

func TestASecuredLinkHoldsItsKernelSettings(t *testing.T) {
	run := &scriptedExec{}
	sys := &Linux{Tools: iproute.Tools{Exec: run.exec}, Sysctl: settings(t, "0")}
	must(t, sys.SecureLink(context.Background(), "a8s0"))
	for path, want := range map[string]string{
		"ipv4/conf/a8s0/rp_filter": "1", "ipv4/conf/a8s0/forwarding": "1", "ipv4/conf/a8s0/accept_redirects": "0", "ipv6/conf/a8s0/disable_ipv6": "1",
	} {
		if got, err := readSetting(filepath.Join(sys.Sysctl, path)); err != nil || got != want {
			t.Errorf("%s is %q, %v; want %s", path, got, err, want)
		}
	}
}

func TestALinkIsSecuredWhereTheFilterForEveryInterfaceIsLooseAndThatIsLeft(t *testing.T) {
	sys := &Linux{Tools: iproute.Tools{Exec: (&scriptedExec{}).exec}, Sysctl: settings(t, "2")}
	must(t, sys.SecureLink(context.Background(), "a8s0"))
	for path, want := range map[string]string{"ipv4/conf/a8s0/rp_filter": "1", "ipv4/conf/all/rp_filter": "2"} {
		if got, err := readSetting(filepath.Join(sys.Sysctl, path)); err != nil || got != want {
			t.Errorf("%s is %q, %v; want %s", path, got, err, want)
		}
	}
}

func TestALinkIsSecuredOnAKernelWithoutIPv6(t *testing.T) {
	sys := &Linux{Tools: iproute.Tools{Exec: (&scriptedExec{}).exec}, Sysctl: settings(t, "0")}
	must(t, os.RemoveAll(filepath.Join(sys.Sysctl, "ipv6")))
	must(t, sys.SecureLink(context.Background(), "a8s0"))
}

// A link inherits the workstation's DNS over TLS and DNSSEC, and the namespace's server has neither.
func TestALinkAsksItsResolverWithNoTLSAndNoDNSSEC(t *testing.T) {
	run := &scriptedExec{}
	sys := &Linux{Tools: iproute.Tools{Exec: run.exec}}
	must(t, sys.SetDomainRouting(context.Background(), "a8s0", linkSpec("198.51.100.1/24").Resolver, "dev.u1000.autark8s.internal"))
	want := []string{
		"resolvectl llmnr a8s0 no",
		"resolvectl mdns a8s0 no",
		"resolvectl dnsovertls a8s0 no",
		"resolvectl dnssec a8s0 no",
		"resolvectl default-route a8s0 no",
		"resolvectl dns a8s0 198.51.100.1:10053",
		"resolvectl domain a8s0 ~dev.u1000.autark8s.internal",
	}
	if !slices.Equal(run.asked, want) {
		t.Errorf("asked %q, want %q", run.asked, want)
	}
}

func TestNamesOnAWorkstationWithoutResolvedAreUnsupported(t *testing.T) {
	run := &scriptedExec{failing: map[string]bool{"resolvectl llmnr a8s0 no": true}}
	err := (&Linux{Tools: iproute.Tools{Exec: run.exec}}).SetDomainRouting(context.Background(), "a8s0", linkSpec("198.51.100.1/24").Resolver, "dev.u1000.autark8s.internal")
	wantError(t, err, protocol.CodeUnsupported, "systemd-resolved")
}
