// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// afterItsRequest tells the race detector that a request is handled after it was sent: it follows read and not recvmsg.
func afterItsRequest(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = os.ReadFile("/proc/self/comm")
		handler.ServeHTTP(w, r)
	})
}

// serving runs the daemon's server, with its limits but the idle time, on a socket of the test's own.
func serving(t *testing.T, sys System, idle time.Duration) string {
	t.Helper()
	// t.TempDir holds the test's name, which can take a socket path past the kernel's limit of 108 bytes.
	dir, err := os.MkdirTemp("", "netd")
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "net.sock")
	listener, err := net.Listen("unix", socket)
	must(t, err)
	limits := DefaultLimits
	limits.Idle = idle
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = Serve(ctx, listener, afterItsRequest(NewHandler(NewManager(sys))), limits) }()
	t.Cleanup(cancel)
	return socket
}

// ownNetNS is a network namespace of the user running the test, held by a process that ends with it.
func ownNetNS(t *testing.T) *os.File {
	t.Helper()
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		t.Skipf("this machine gives a user no network namespace: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	file, err := os.Open(filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "ns", "net"))
	must(t, err)
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func TestTheLinkRequestsOverTheSocket(t *testing.T) {
	sys := newFakeSystem()
	client := protocol.NewNetClient(serving(t, sys, time.Minute))
	ctx, uid := context.Background(), uint32(os.Getuid())
	netns := ownNetNS(t)
	for range 2 {
		link, err := client.MakeLink(ctx, "dev", netns, linkSpec("198.51.100.1/24"))
		must(t, err)
		if link.Name != "a8s0" || link.Suffix != protocol.NamespaceSuffix("dev", uid) {
			t.Errorf("the link is %+v", link)
		}
	}
	var held syscall.Stat_t
	must(t, syscall.Fstat(int(netns.Fd()), &held))
	if owner, _ := protocol.ParseLinkAlias(sys.links["a8s0"].Alias); owner != (protocol.LinkOwner{UID: uid, Namespace: "dev", NetNS: held.Ino}) {
		t.Errorf("the link is marked %+v", owner)
	}
	must(t, client.RemoveLink(ctx, "dev"))
	must(t, client.RemoveLink(ctx, "dev"))
	if len(sys.links) != 0 {
		t.Errorf("links left after removal: %v", sys.links)
	}
}

func TestOnlyADescriptorOfAUsersOwnNetworkNamespaceMakesALink(t *testing.T) {
	sys := newFakeSystem()
	client := protocol.NewNetClient(serving(t, sys, time.Minute))
	open := func(path string) *os.File {
		file, err := os.Open(path)
		must(t, err)
		t.Cleanup(func() { _ = file.Close() })
		return file
	}
	disguised := filepath.Join(t.TempDir(), "net:[4026531840]")
	must(t, os.WriteFile(disguised, nil, 0o600))
	read, write, err := os.Pipe()
	must(t, err)
	defer read.Close()
	defer write.Close()
	for name, file := range map[string]*os.File{
		"the workstation's own": open("/proc/self/ns/net"), "a user namespace": open("/proc/self/ns/user"),
		"a file with a namespace's name": open(disguised), "a folder": open(t.TempDir()), "a pipe": read,
	} {
		_, err := client.MakeLink(context.Background(), "dev", file, linkSpec("198.51.100.1/24"))
		t.Run(name, func(t *testing.T) { wantError(t, err, protocol.CodeRefused, "not a network namespace of yours") })
	}
	_, err = client.MakeLink(context.Background(), "dev", nil, linkSpec("198.51.100.1/24"))
	wantError(t, err, protocol.CodeInvalid, "without the descriptor")
	if len(sys.links) != 0 {
		t.Errorf("links were made: %v", sys.links)
	}
}

// openFiles counts the descriptors this process, which is the daemon too, holds.
func openFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	must(t, err)
	return len(entries)
}

func TestTheDaemonKeepsNoDescriptorItWasSent(t *testing.T) {
	socket := serving(t, newFakeSystem(), time.Minute)
	file, err := os.Open("/proc/self/ns/net")
	must(t, err)
	defer file.Close()
	before := openFiles(t)
	for range 20 {
		conn, err := net.Dial("unix", socket)
		must(t, err)
		rights := syscall.UnixRights(int(file.Fd()), int(file.Fd()))
		for range 3 {
			_, _, err = conn.(*net.UnixConn).WriteMsgUnix([]byte("G"), rights, nil)
			must(t, err)
		}
		must(t, conn.Close())
	}
	for deadline := time.Now().Add(5 * time.Second); openFiles(t) > before; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d descriptors are open, %d before the requests", openFiles(t), before)
		}
	}
}

func TestTheServerTakesNothingButItsRequests(t *testing.T) {
	socket := serving(t, newFakeSystem(), time.Minute)
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	cases := []struct {
		name, method, path, body string
		status                   int
		reason                   string
	}{
		{name: "reading a link", method: "GET", path: "/v1/links/dev", status: http.StatusMethodNotAllowed},
		{name: "every link", method: "DELETE", path: "/v1/links/", status: http.StatusNotFound},
		{name: "an earlier build's network", method: "PUT", path: "/v1/networks/0", body: `{"gateways":["198.51.100.1/24"]}`, status: http.StatusNotFound},
		{name: "an earlier build's uplink", method: "PUT", path: "/v1/networks/0/uplinks/1", status: http.StatusNotFound},
		{name: "another version", method: "PUT", path: "/v2/links/dev", body: `{}`, status: http.StatusNotFound},
		{name: "a field the request does not have", method: "PUT", path: "/v1/links/dev", body: `{"gateways":["198.51.100.1/24"],"name":"eth0"}`, status: http.StatusBadRequest, reason: "unknown field"},
		{name: "a gateway that is not an address", method: "PUT", path: "/v1/links/dev", body: `{"gateways":["eth0; reboot"]}`, status: http.StatusBadRequest, reason: "the request's body"},
		{name: "a body over 64 KiB", method: "PUT", path: "/v1/links/dev", body: strings.Repeat(" ", 64<<10) + "{}", status: http.StatusBadRequest, reason: "the request's body"},
		{name: "no body", method: "PUT", path: "/v1/links/dev", status: http.StatusBadRequest, reason: "the request's body"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			request, err := http.NewRequest(c.method, "http://autark8s-dev"+c.path, strings.NewReader(c.body))
			must(t, err)
			response, err := client.Do(request)
			must(t, err)
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			if response.StatusCode != c.status || !strings.Contains(string(body), c.reason) {
				t.Errorf("got HTTP %d %s, want %d with %q", response.StatusCode, body, c.status, c.reason)
			}
		})
	}
}

func TestARequestWithNoKnownCallerIsRefused(t *testing.T) {
	recorder := httptest.NewRecorder()
	NewHandler(NewManager(newFakeSystem())).ServeHTTP(recorder, httptest.NewRequest("DELETE", "/v1/links/dev", nil))
	if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), "the caller's user is not known") {
		t.Errorf("got HTTP %d %s", recorder.Code, recorder.Body)
	}
}

func TestALogLineCannotBeForgedThroughThePath(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	request := httptest.NewRequest("GET", "/x%0APUT%20/v1/links/dev%20uid=0:%20200", nil)
	NewHandler(NewManager(newFakeSystem())).ServeHTTP(httptest.NewRecorder(), request)
	if lines := strings.Count(logged.String(), "\n"); lines != 1 {
		t.Errorf("one request logged %d lines:\n%s", lines, logged.String())
	}
}

func TestACallerThatLeavesDoesNotCutItsRequestShort(t *testing.T) {
	sys := newFakeSystem()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	uid := uint32(os.Getuid())
	_, err := NewManager(sys).MakeLink(context.Background(), uid, "dev", NetNS{Inode: 7, Owner: uid}, linkSpec("198.51.100.1/24"))
	must(t, err)
	sys.before = func(ctx context.Context, _ string) error {
		close(entered)
		<-release
		done <- ctx.Err()
		return nil
	}
	conn, err := net.Dial("unix", serving(t, sys, time.Minute))
	must(t, err)
	_, err = conn.Write([]byte("DELETE /v1/links/dev HTTP/1.1\r\nHost: autark8s-dev\r\n\r\n"))
	must(t, err)
	<-entered
	must(t, conn.Close())
	time.Sleep(200 * time.Millisecond)
	close(release)
	must(t, <-done)
}

func TestTheDaemonClosesAConnectionOverItsCap(t *testing.T) {
	socket := serving(t, newFakeSystem(), time.Minute)
	for range 32 {
		conn, err := net.Dial("unix", socket)
		must(t, err)
		defer conn.Close()
		_, err = conn.Write([]byte("PUT /v1/links/dev HTTP/1.1\r\n"))
		must(t, err)
	}
	extra, err := net.Dial("unix", socket)
	must(t, err)
	defer extra.Close()
	must(t, extra.SetReadDeadline(time.Now().Add(5*time.Second)))
	if _, err := extra.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("connection 33 was not closed at once: %v", err)
	}
}

const namespaceVar = "AUTARK8S_DEV_NETD_TEST_IN_NAMESPACE"

// inNamespace runs the test again as root of a private user and network namespace, where the workstation's network is
// out of reach, and says whether this run is that one.
func inNamespace(t *testing.T) bool {
	t.Helper()
	if os.Getenv(namespaceVar) != "" {
		return true
	}
	unshare := []string{"unshare", "--user", "--map-root-user", "--net"}
	probe := "ip link add name p type veth peer name q && nft list ruleset && echo 1 >/proc/sys/net/ipv4/conf/p/rp_filter && unshare --net true && nsenter --version && ping -V"
	if out, err := exec.Command(unshare[0], append(unshare[1:], "sh", "-c", probe)...).CombinedOutput(); err != nil {
		t.Skipf("this machine gives no private network namespace with links and their settings: %v: %s", err, out)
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

// anotherNetNS is a network namespace that ends with the test, and the tools of it.
func anotherNetNS(t *testing.T) (NetNS, iproute.Tools) {
	t.Helper()
	holder := exec.Command("sleep", "60")
	holder.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET, Pdeathsig: syscall.SIGKILL}
	must(t, holder.Start())
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	path := filepath.Join("/proc", strconv.Itoa(holder.Process.Pid), "ns", "net")
	file, err := os.Open(path)
	must(t, err)
	t.Cleanup(func() { _ = file.Close() })
	netns, err := openNetNS(file)
	must(t, err)
	return netns, iproute.Tools{Exec: func(ctx context.Context, stdin, tool string, args ...string) (string, error) {
		return iproute.RunTool(ctx, stdin, "nsenter", append([]string{"--net=" + path, "--", tool}, args...)...)
	}}
}

// realKernel is the System of a private network namespace.
func realKernel(t *testing.T) *Linux {
	t.Helper()
	sys := &Linux{Sysctl: "/proc/sys/net", Tools: iproute.Tools{Exec: func(ctx context.Context, stdin, tool string, args ...string) (string, error) {
		if tool == "udevadm" || tool == "resolvectl" {
			return "", nil // they would reach the workstation's own daemons
		}
		return iproute.RunTool(ctx, stdin, tool, args...)
	}}}
	must(t, sys.BringUp(context.Background(), "lo", ""))
	setKernel(t, "ipv4/conf/default/rp_filter", "0")
	return sys
}

func setKernel(t *testing.T, setting, value string) {
	t.Helper()
	must(t, os.WriteFile("/proc/sys/net/"+setting, []byte(value), 0))
}

// TestALinkOnARealKernel makes a link between two private network namespaces, and sends through it.
func TestALinkOnARealKernel(t *testing.T) {
	if !inNamespace(t) {
		return
	}
	ctx, sys := context.Background(), realKernel(t)
	setKernel(t, "ipv4/ip_forward", "1")
	netns, inside := anotherNetNS(t)

	// What a daemon killed before it marked its link leaves, the inside end included.
	must(t, sys.Run(ctx, "ip", "link", "add", "name", "a8s0", "type", "veth", "peer", "name", protocol.InsideLink, "netns", fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), netns.File.Fd())))

	m := NewManager(sys)
	first, err := m.MakeLink(ctx, netns.Owner, "dev", netns, linkSpec("198.51.100.1/24", "203.0.113.1/26"))
	must(t, err)
	link, err := m.MakeLink(ctx, netns.Owner, "dev", netns, linkSpec("198.51.100.1/24"))
	must(t, err)
	if link != first {
		t.Errorf("the second request answered %+v, the first %+v", link, first)
	}
	must(t, inside.AddBridge(ctx, protocol.InsideBridge))
	must(t, inside.AddAddress(ctx, protocol.InsideBridge, netip.MustParsePrefix("198.51.100.1/24")))
	must(t, inside.AddAddress(ctx, protocol.InsideLink, link.Inside))
	must(t, inside.BringUp(ctx, protocol.InsideLink, ""))
	routes, err := sys.Routes(ctx)
	must(t, err)
	var led []string
	for _, route := range routes {
		if route.Dev == link.Name && route.Via == link.Inside.Addr() {
			led = append(led, route.Dst.String())
		}
	}
	if !reflect.DeepEqual(led, []string{"198.51.100.0/24"}) {
		t.Errorf("the link leads to %v", led)
	}
	must(t, sys.Run(ctx, "ping", "-c1", "-W2", "198.51.100.1"))
	must(t, inside.Run(ctx, "ping", "-c1", "-W2", "-I", "198.51.100.1", link.Workstation.Addr().String()))

	// A source the link does not lead back to is dropped, and nothing is forwarded.
	must(t, inside.AddAddress(ctx, "lo", netip.MustParsePrefix("10.99.0.1/32")))
	must(t, sys.Run(ctx, "ip", "link", "add", "name", "lan", "type", "dummy"))
	must(t, sys.AddAddress(ctx, "lan", netip.MustParsePrefix("10.99.0.2/24")))
	must(t, sys.BringUp(ctx, "lan", ""))
	must(t, inside.Run(ctx, "ip", "route", "add", "10.99.0.0/24", "via", link.Workstation.Addr().String()))
	must(t, inside.Run(ctx, "ping", "-c1", "-W2", "-I", "198.51.100.1", "10.99.0.2"))
	if err := inside.Run(ctx, "ping", "-c1", "-W1", "-I", "10.99.0.1", link.Workstation.Addr().String()); err == nil {
		t.Error("the workstation answered a source the link does not lead back to")
	}
	if out, err := inside.Exec(ctx, "", "ping", "-c1", "-W1", "-I", "198.51.100.1", "10.99.0.3"); err == nil || strings.Contains(out, "Destination Host Unreachable") {
		t.Errorf("the workstation forwarded: %v %s", err, out)
	}

	must(t, m.RemoveLink(ctx, netns.Owner, "dev"))
	links, err := inside.Links(ctx)
	must(t, err)
	if _, left := iproute.LinkNamed(links, protocol.InsideLink); left {
		t.Error("the link's inside end is left")
	}
}

// TestNothingIsForwardedToOrFromALinkOnARealKernel sends between a link and another network of the workstation's, whose
// forwarding is on, over IPv4 and IPv6.
func TestNothingIsForwardedToOrFromALinkOnARealKernel(t *testing.T) {
	if !inNamespace(t) {
		return
	}
	ctx, sys := context.Background(), realKernel(t)
	setKernel(t, "ipv4/ip_forward", "0")
	netns, inside := anotherNetNS(t)
	beside, lan := anotherNetNS(t)
	link, err := NewManager(sys).MakeLink(ctx, netns.Owner, "dev", netns, linkSpec("198.51.100.1/24"))
	must(t, err)

	must(t, sys.Run(ctx, "ip", "link", "add", "name", "lan", "type", "veth", "peer", "name", "eth0", "netns", fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), beside.File.Fd())))
	setKernel(t, "ipv6/conf/"+link.Name+"/disable_ipv6", "0")
	for _, end := range []struct {
		tools      iproute.Tools
		name       string
		addresses  []string
		next4, to6 string
	}{
		{sys.Tools, "lan", []string{"10.99.0.1/24", "fd00:99::1/64"}, "", ""},
		{sys.Tools, link.Name, []string{"fd00:18::1/64"}, "", ""},
		{inside, protocol.InsideLink, []string{link.Inside.String(), "198.51.100.1/32", "fd00:18::2/64"}, link.Workstation.Addr().String(), "fd00:18::1"},
		{lan, "eth0", []string{"10.99.0.2/24", "fd00:99::2/64"}, "10.99.0.1", "fd00:99::1"},
	} {
		must(t, end.tools.BringUp(ctx, end.name, ""))
		for _, address := range end.addresses {
			line := []string{"address", "add", address, "dev", end.name}
			if strings.Contains(address, ":") {
				line = append(line, "nodad")
			}
			must(t, end.tools.Run(ctx, "ip", line...))
		}
		if end.next4 == "" {
			continue
		}
		must(t, end.tools.Run(ctx, "ip", "route", "add", "default", "via", end.next4))
		must(t, end.tools.Run(ctx, "ip", "-6", "route", "add", "default", "via", end.to6))
		_, err := end.tools.Exec(ctx, "table inet seen { chain input { type filter hook input priority 0; icmp type echo-request counter; icmpv6 type echo-request counter; }; }", "nft", "-f", "-")
		must(t, err)
	}
	// As Docker or libvirt started after the link does; the kernel then turns the link's own forwarding on too.
	setKernel(t, "ipv4/ip_forward", "1")
	setKernel(t, "ipv6/conf/all/forwarding", "1")

	seen := func(at iproute.Tools) int {
		t.Helper()
		out, err := at.Exec(ctx, "", "nft", "list", "table", "inet", "seen")
		must(t, err)
		total := 0
		for _, match := range regexp.MustCompile(`packets (\d+)`).FindAllStringSubmatch(out, -1) {
			count, _ := strconv.Atoi(match[1])
			total += count
		}
		return total
	}
	ways := []struct {
		what     string
		from, to iproute.Tools
		address  string
	}{
		{"IPv4 to the namespace", lan, inside, "198.51.100.1"},
		{"IPv6 to the namespace", lan, inside, "fd00:18::2"},
		{"IPv4 from the namespace", inside, lan, "10.99.0.2"},
		{"IPv6 from the namespace", inside, lan, "fd00:99::2"},
	}
	arrive := func(want bool) {
		t.Helper()
		for _, way := range ways {
			before := seen(way.to)
			_ = way.from.Run(ctx, "ping", "-c2", "-i0.2", "-W1", way.address)
			if got := seen(way.to) > before; got != want {
				t.Errorf("%s: arrived %v, want %v", way.what, got, want)
			}
		}
	}
	arrive(false)
	must(t, sys.RemoveForwardRules(ctx))
	arrive(true)
	must(t, sys.StopForwarding(ctx))
	arrive(false)

	// A route that came after the daemon read them is not taken over.
	must(t, sys.Run(ctx, "ip", "route", "add", "203.0.113.0/24", "dev", "lan"))
	wantError(t, sys.AddRoute(ctx, link.Name, netip.MustParsePrefix("203.0.113.0/24"), link.Inside.Addr()), protocol.CodeConflict, "has a route for 203.0.113.0/24 already")
	must(t, NewManager(sys).RemoveLink(ctx, netns.Owner, "dev"))
	if rules, err := sys.Exec(ctx, "", "nft", "list", "ruleset"); err != nil || strings.TrimSpace(rules) != "" {
		t.Errorf("after the last link nftables holds %q, %v", rules, err)
	}
}
