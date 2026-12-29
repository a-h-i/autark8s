// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

var (
	devDNS   = netip.MustParseAddrPort("198.51.100.1:10053")
	devUnit  = "autark8s-dev-dns-dev.service"
	ctxTests = context.Background()

	devSuffix = suffixOf("dev")
	labZone   = "lab." + devSuffix
)

// suffixOf is the domain every name of this user's namespace is under.
func suffixOf(namespace string) string {
	return fmt.Sprintf("%s.u%d.autark8s.internal", namespace, os.Getuid())
}

// routesToDNS holds that the workstation sends the names of namespace dev's suffix to its DNS service.
func (w *world) routesToDNS() {
	w.t.Helper()
	if link, ok := w.netd.link("dev"); !ok || link.Resolver != devDNS {
		w.t.Errorf("the link's resolver is %v", link.Resolver)
	}
}

func (w *world) dnsFolder(namespace string) string {
	return filepath.Join(w.dir, "state", "services", namespace, "dns")
}

func (w *world) showDNS(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.Service(ctxTests, namespace, protocol.ServiceDNS)
	if err != nil {
		w.t.Fatalf("show the DNS service of %s: %v", namespace, err)
	}
	return s
}

func (w *world) mustZone(namespace, zone string) []string {
	w.t.Helper()
	zones, err := w.client.AddZone(ctxTests, namespace, zone)
	if err != nil {
		w.t.Fatalf("add zone %s to %s: %v", zone, namespace, err)
	}
	return zones
}

// assertNoNamespace holds that nothing of a namespace is left: no record, network, service unit or files.
func (w *world) assertNoNamespace(name string) {
	w.t.Helper()
	if listed := w.list(); len(listed) != 0 {
		w.t.Errorf("namespaces left: %+v", listed)
	}
	if held := w.insides.names(); len(held) != 0 || len(w.netd.links) != 0 {
		w.t.Errorf("networks left: %v, links %v", held, w.netd.links)
	}
	if w.containers.running(serviceUnit(name, protocol.ServiceDNS)) {
		w.t.Error("the DNS service's unit is left running")
	}
	if _, err := os.Stat(filepath.Join(w.dir, "state", "services", name)); !errors.Is(err, os.ErrNotExist) {
		w.t.Errorf("the services' folder is left: %v", err)
	}
}

func TestANamespaceIsCreatedWithItsDNSService(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24", "192.0.2.1/28")
	if !w.containers.running(devUnit) {
		t.Fatal("the DNS service does not run")
	}
	w.routesToDNS()
	if ns.Suffix != devSuffix {
		t.Errorf("the namespace's suffix is %q, want %q", ns.Suffix, devSuffix)
	}
	s := w.showDNS("dev")
	want := protocol.Service{Namespace: "dev", Kind: protocol.ServiceDNS, State: protocol.ServiceRunning, Unit: devUnit,
		Files: w.dnsFolder("dev"), Image: DNSImage, Address: "198.51.100.1:10053", Zones: []string{devSuffix}}
	if s.Key == nil || s.Key.Name != "dev" || s.Key.Algorithm != "hmac-sha256" {
		t.Fatalf("the key is %+v", s.Key)
	}
	if secret, err := base64.StdEncoding.DecodeString(s.Key.Secret); err != nil || len(secret) != 32 {
		t.Errorf("the secret is %d bytes: %v", len(secret), err)
	}
	s.Key = nil
	if !equalService(s, want) {
		t.Errorf("the service is %+v, want %+v", s, want)
	}
	conf := w.containers.lastChecked()
	for _, part := range []string{
		"listen-on port 53 { 198.51.100.1; 127.0.0.1; };",
		"listen-on port 10053 { 198.51.100.1; };",
		"allow-recursion { 198.51.100.0/24; 192.0.2.0/28; 198.18.0.0/15; };",
		"forwarders { " + internetResolver + "; };",
		`zone "internal" { type primary;`,
		`zone "` + devSuffix + `" { type primary; file "/var/lib/bind/` + devSuffix + `.db"; update-policy { grant "dev" zonesub ANY; }; allow-transfer { key "dev"; }; };`,
	} {
		if !strings.Contains(conf, part) {
			t.Errorf("named.conf lacks %q:\n%s", part, conf)
		}
	}
	for path, mode := range map[string]os.FileMode{
		w.dnsFolder("dev"):                                  0o700 | os.ModeDir,
		filepath.Join(w.dnsFolder("dev"), "etc"):            0o700 | os.ModeDir,
		filepath.Join(w.dnsFolder("dev"), "etc/key.conf"):   0o600,
		filepath.Join(w.dnsFolder("dev"), "etc/named.conf"): 0o600,
	} {
		if info, err := os.Stat(path); err != nil || info.Mode() != mode {
			t.Errorf("%s: %v, want %v (%v)", path, info.Mode(), mode, err)
		}
	}
	key, err := os.ReadFile(filepath.Join(w.dnsFolder("dev"), "etc/key.conf"))
	if err != nil || !strings.Contains(string(key), `key "dev"`) {
		t.Errorf("key.conf: %s, %v", key, err)
	}
}

func equalService(a, b protocol.Service) bool {
	return a.Namespace == b.Namespace && a.Kind == b.Kind && a.State == b.State && a.Unit == b.Unit && a.Files == b.Files &&
		a.Image == b.Image && a.Address == b.Address && slices.Equal(a.Zones, b.Zones)
}

func TestANewServerResolvesThroughItsNamespacesGateway(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24", "192.0.2.1/28")
	s := w.mustServer(w.spec("dev", "web", "192.0.2.5"))
	if s.Resolver != netip.MustParseAddr("198.51.100.1") {
		t.Errorf("the server resolves through %s", s.Resolver)
	}
	again, err := w.client.CreateServer(ctxTests, w.spec("dev", "web", "192.0.2.5"))
	if err != nil || again.ID != s.ID {
		t.Errorf("the same request again: %+v, %v", again, err)
	}
	named := w.spec("dev", "db", "192.0.2.6")
	named.Resolver = netip.MustParseAddr("1.1.1.1")
	if s := w.mustServer(named); s.Resolver != named.Resolver {
		t.Errorf("a server that names its resolver has %s", s.Resolver)
	}
}

func TestACreateNeedsTheImageAndPullsIt(t *testing.T) {
	w := newWorld(t)
	delete(w.containers.images, DNSImage)
	w.mustCreate("dev", "198.51.100.1/24")
	if w.containers.pulls != 1 || !w.containers.running(devUnit) {
		t.Fatalf("%d pulls; runs %v", w.containers.pulls, w.containers.running(devUnit))
	}
	w.containers.registry = false
	w.mustCreate("ci", "203.0.113.1/24")
	if w.containers.pulls != 1 {
		t.Errorf("an image present was pulled again: %d pulls", w.containers.pulls)
	}
}

func TestACreateThatCannotStartItsDNSServiceLeavesNothing(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(w *world)
		code    protocol.ErrorCode
		reason  string
	}{
		{name: "no Podman", prepare: func(w *world) { w.containers.missing = true }, code: protocol.CodeUnsupported, reason: "Podman is not installed"},
		{name: "no image and no registry", prepare: func(w *world) {
			delete(w.containers.images, DNSImage)
			w.containers.registry = false
		}, code: protocol.CodeUnavailable, reason: "could not be pulled"},
		{name: "a service that never answers", prepare: func(w *world) { w.containers.silent = true }, code: protocol.CodeInternal, reason: "did not answer on 198.51.100.1:10053"},
		{name: "a configuration BIND refuses", prepare: func(w *world) {
			w.containers.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "named-checkconf refused the configuration"}
		}, code: protocol.CodeInternal, reason: "refused the configuration"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.prepare(w)
			_, err := w.create("dev", "198.51.100.1/24")
			if code(err) != c.code || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("the create answered %v, want %s with %q", err, c.code, c.reason)
			}
			w.assertNoNamespace("dev")
		})
	}
}

func TestAnOfflineCreateWorksWithTheImagePresent(t *testing.T) {
	w := newWorld(t)
	w.containers.registry = false
	w.mustCreate("dev", "198.51.100.1/24")
	if w.containers.pulls != 0 || !w.containers.running(devUnit) {
		t.Fatalf("%d pulls; runs %v", w.containers.pulls, w.containers.running(devUnit))
	}
}

func TestZonesAreAddedAndRemovedOneAtATime(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	appsZone := "apps.example." + devSuffix
	if zones := w.mustZone("dev", "lab"); !slices.Equal(zones, []string{devSuffix, labZone}) {
		t.Fatalf("zones %v", zones)
	}
	if zones := w.mustZone("dev", appsZone); !slices.Equal(zones, []string{devSuffix, appsZone, labZone}) {
		t.Fatalf("zones %v", zones)
	}
	for _, held := range []string{"lab", labZone, devSuffix} {
		w.mustZone("dev", held)
	}
	if reloads := w.containers.reloads(devUnit); reloads != 2 {
		t.Errorf("the service read its configuration again %d times, want 2", reloads)
	}
	conf := w.containers.lastChecked()
	if !strings.Contains(conf, `zone "`+labZone+`" { type primary; file "/var/lib/bind/`+labZone+`.db"; update-policy { grant "dev" zonesub ANY; }; allow-transfer { key "dev"; }; };`) {
		t.Errorf("named.conf:\n%s", conf)
	}
	zoneFile := filepath.Join(w.dnsFolder("dev"), "zones", labZone+".db")
	if text, err := os.ReadFile(zoneFile); err != nil || !strings.Contains(string(text), "ns IN A 198.51.100.1") {
		t.Fatalf("the zone's file: %s, %v", text, err)
	}
	if err := os.WriteFile(zoneFile+".jnl", []byte("journal"), 0o600); err != nil {
		t.Fatal(err)
	}

	zones, err := w.client.RemoveZone(ctxTests, "dev", "lab")
	if err != nil || !slices.Equal(zones, []string{devSuffix, appsZone}) {
		t.Fatalf("removed: %v, %v", zones, err)
	}
	if _, err := w.client.RemoveZone(ctxTests, "dev", labZone); err != nil {
		t.Fatalf("removed again: %v", err)
	}
	for _, file := range []string{zoneFile, zoneFile + ".jnl"} {
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is left: %v", file, err)
		}
	}
	if strings.Contains(w.containers.lastChecked(), `zone "`+labZone+`"`) {
		t.Error("named.conf still serves the removed zone")
	}
	w.routesToDNS()
	if listed, err := w.client.Zones(ctxTests, "dev"); err != nil || !slices.Equal(listed, []string{devSuffix, appsZone}) {
		t.Errorf("listed %v, %v", listed, err)
	}
}

func TestAZoneOutsideTheNamespacesSuffixIsRefusedWithTheSuffix(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustCreate("ci", "203.0.113.1/24")
	another := fmt.Sprintf("dev.u%d.autark8s.internal", os.Getuid()+1)
	for _, zone := range []string{suffixOf("ci"), "x." + suffixOf("ci"), another, "x." + another, "x" + devSuffix, strings.TrimPrefix(devSuffix, "dev."),
		"dev.internal", "internal", "autark8s.internal"} {
		if _, err := w.client.AddZone(ctxTests, "dev", zone); code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "lab."+devSuffix) {
			t.Errorf("%q added: %v", zone, err)
		}
		if _, err := w.client.RemoveZone(ctxTests, "dev", zone); code(err) != protocol.CodeRefused {
			t.Errorf("%q removed: %v", zone, err)
		}
	}
	if zones, err := w.client.Zones(ctxTests, "dev"); err != nil || !slices.Equal(zones, []string{devSuffix}) {
		t.Errorf("zones %v, %v", zones, err)
	}
}

func TestTheSuffixAndTheServicesNamesAreKept(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.client.RemoveZone(ctxTests, "dev", devSuffix); code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "goes with its namespace") {
		t.Errorf("the suffix removed: %v", err)
	}
	for _, zone := range []string{"acme", "s3", "s3." + devSuffix, "bucket.s3", "registry", "x.registry." + devSuffix, "oidc", "x.oidc." + devSuffix} {
		if _, err := w.client.AddZone(ctxTests, "dev", zone); code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "service") {
			t.Errorf("%q added: %v", zone, err)
		}
	}
	if zones := w.mustZone("dev", "s3.lab"); !slices.Contains(zones, "s3."+labZone) {
		t.Errorf("a service's label deeper under the suffix: %v", zones)
	}
}

func TestAZonesName(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	for _, zone := range []string{"LAB", "lab..x", "-lab", "lab-", "lab.", labZone + ".", "lab_x", strings.Repeat("a", 64), strings.Repeat("a", 64) + "." + devSuffix} {
		if _, err := w.client.AddZone(ctxTests, "dev", zone); code(err) != protocol.CodeInvalid {
			t.Errorf("%q: %v", zone, err)
		}
	}
}

func TestANamespaceWhoseNamesTheNetworkDaemonRefusesIsNotCreated(t *testing.T) {
	w := newWorld(t)
	w.netd.refuse(&protocol.Error{Code: protocol.CodeUnsupported, Message: "systemd-resolved does not answer for a8s0"})
	_, err := w.create("dev", "198.51.100.1/24")
	if code(err) != protocol.CodeUnsupported || source(err) != protocol.SourceNetd || !strings.Contains(err.Error(), "systemd-resolved does not answer") {
		t.Fatalf("answered %v", err)
	}
	w.assertNoNamespace("dev")
}

func TestTheSecretIsShownOnlyByShow(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustCreate("ci", "203.0.113.1/24")
	dev, ci := w.showDNS("dev"), w.showDNS("ci")
	if dev.Key.Secret == ci.Key.Secret || ci.Key.Name != "ci" {
		t.Errorf("two namespaces' keys: %+v, %+v", dev.Key, ci.Key)
	}
	for _, path := range []string{protocol.ServicesPath, protocol.ServicesPath + "?namespace=dev"} {
		body := w.rawGet(path)
		if strings.Contains(body, dev.Key.Secret) || strings.Contains(body, ci.Key.Secret) || strings.Contains(body, `"secret"`) {
			t.Errorf("GET %s carries a secret: %s", path, body)
		}
		if !strings.Contains(body, `"name":"dev"`) {
			t.Errorf("GET %s lacks the key's name: %s", path, body)
		}
	}
	for _, s := range []func() (protocol.Service, error){
		func() (protocol.Service, error) { return w.client.StartService(ctxTests, "dev", protocol.ServiceDNS) },
		func() (protocol.Service, error) { return w.client.StopService(ctxTests, "dev", protocol.ServiceDNS) },
	} {
		if got, err := s(); err != nil || got.Key.Secret != "" {
			t.Errorf("a start or stop answers %+v, %v", got.Key, err)
		}
	}
}

// rawGet reads an answer of the engine as it is sent.
func (w *world) rawGet(path string) string {
	w.t.Helper()
	client := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(w.dir, "engine.sock"))
	}}}
	answer, err := client.Get("http://engine" + path)
	if err != nil {
		w.t.Fatal(err)
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(answer.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(body)
}

func TestTheDNSServiceStopsStartsAndGoesWithItsNamespace(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", labZone)
	stopped, err := w.client.StopService(ctxTests, "dev", protocol.ServiceDNS)
	if err != nil || stopped.State != protocol.ServiceStopped || w.containers.running(devUnit) {
		t.Fatalf("stopped: %+v, %v", stopped, err)
	}
	started, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS)
	if err != nil || started.State != protocol.ServiceRunning || !slices.Equal(started.Zones, []string{devSuffix, labZone}) {
		t.Fatalf("started: %+v, %v", started, err)
	}
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); err != nil || w.containers.reloads(devUnit) != 1 {
		t.Fatalf("a start of a running service: %v, %d reloads", err, w.containers.reloads(devUnit))
	}
	err = w.client.RemoveService(ctxTests, "dev", protocol.ServiceDNS)
	if code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "autark8s-dev namespace rm dev") {
		t.Fatalf("a removal of the DNS service: %v", err)
	}
	if _, err := w.client.StartService(ctxTests, "dev", "ftp"); code(err) != protocol.CodeInvalid {
		t.Errorf("a kind that does not exist: %v", err)
	}
	if err := w.client.RemoveNamespace(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	w.assertNoNamespace("dev")
	if services, err := w.client.Services(ctxTests, ""); err != nil || len(services) != 0 {
		t.Errorf("services left: %+v, %v", services, err)
	}
	w.mustCreate("dev", "198.51.100.1/24")
	if zones, _ := w.client.Zones(ctxTests, "dev"); !slices.Equal(zones, []string{devSuffix}) {
		t.Errorf("a namespace made again under the same name has zones %v", zones)
	}
}

func TestAfterARestartTheDNSServiceRunsBeforeAnyServer(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", labZone)
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.insides.reboot()
	w.machines.reboot()
	w.containers.reboot()
	w.restart()
	if listed, err := w.client.Services(ctxTests, "dev"); err != nil || listed[0].State != protocol.ServiceStopped {
		t.Fatalf("listed after a reboot: %+v, %v", listed, err)
	}
	dnsFirst := false
	w.machines.whenStarting = func(string) { dnsFirst = w.containers.running(devUnit) }
	if _, err := w.client.StartServer(ctxTests, s.ID); err != nil {
		t.Fatal(err)
	}
	if !dnsFirst {
		t.Error("the server started before its namespace's DNS service")
	}
	if _, err := w.client.Namespace(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	w.routesToDNS()
}

func TestANetworkMadeAgainUnderARunningServiceRestartsIt(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", labZone)
	if w.containers.reloads(devUnit) != 1 {
		t.Fatalf("%d reloads", w.containers.reloads(devUnit))
	}
	w.insides.reboot()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	if !w.containers.running(devUnit) || w.containers.reloads(devUnit) != 0 {
		t.Errorf("the service was not started again: runs %v, %d reloads", w.containers.running(devUnit), w.containers.reloads(devUnit))
	}
	w.routesToDNS()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil || w.containers.reloads(devUnit) != 1 {
		t.Errorf("a network that is there: %v; %d reloads", err, w.containers.reloads(devUnit))
	}
}

func TestANamespaceRecordedWithoutItsDNSServiceGetsOneWhenItsNetworkIsMade(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.engine.store.db.Exec("DELETE FROM services"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.Service(ctxTests, "dev", protocol.ServiceDNS); code(err) != protocol.CodeNotFound {
		t.Fatalf("a namespace without its service: %v", err)
	}
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	if s := w.showDNS("dev"); s.State != protocol.ServiceRunning || s.Key.Secret == "" {
		t.Errorf("after namespace up: %+v", s)
	}
}

func TestAVSwitchsSubnetsMayRecurse(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "lan", 4000, "192.0.2.1/28")
	if conf := w.containers.lastChecked(); !strings.Contains(conf, "allow-recursion { 198.51.100.0/24; 192.0.2.0/28; 198.18.0.0/15; };") || w.containers.reloads(devUnit) != 1 {
		t.Errorf("after the vSwitch's create, %d reloads:\n%s", w.containers.reloads(devUnit), conf)
	}
	if err := w.client.RemoveVSwitch(ctxTests, v.ID); err != nil {
		t.Fatal(err)
	}
	if conf := w.containers.lastChecked(); !strings.Contains(conf, "allow-recursion { 198.51.100.0/24; 198.18.0.0/15; };") {
		t.Errorf("after the vSwitch's removal:\n%s", conf)
	}
}

func TestServiceNamesHoldForEveryNamespace(t *testing.T) {
	unitName := regexp.MustCompile(`^[a-zA-Z0-9:_.\\-]+\.service$`)
	containerName := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	longest := "a" + strings.Repeat("b-", (protocol.MaxNamespaceName-2)/2) + "c"
	for _, kind := range protocol.ServiceKinds {
		if strings.Contains(string(kind), "-") {
			t.Errorf("the kind %q has a hyphen, so %s could be another kind's unit", kind, serviceUnit("x", kind))
		}
		for _, namespace := range []string{"a", "a-b", longest} {
			unit := serviceUnit(namespace, kind)
			if !unitName.MatchString(unit) || len(unit) > 255 || !containerName.MatchString(strings.TrimSuffix(unit, ".service")) {
				t.Errorf("namespace %s, kind %s: %q", namespace, kind, unit)
			}
		}
	}
}

func TestAServerStartsOnlyOnceItsNamespacesDNSServiceRuns(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(w *world)
	}{
		{name: "the user's session ended", break_: func(w *world) { w.containers.reboot() }},
		{name: "named crashed and systemd gave up", break_: func(w *world) { w.containers.fail(devUnit) }},
		{name: "an earlier start made the network, and the service did not start", break_: func(w *world) {
			w.insides.reboot()
			w.containers.reboot()
			w.containers.silent = true
			if _, err := w.client.MakeNetwork(ctxTests, "dev"); code(err) != protocol.CodeInternal {
				w.t.Fatalf("namespace up with a service that never answers: %v", err)
			}
			w.containers.silent = false
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			if _, err := w.client.StopServer(ctxTests, s.ID); err != nil {
				t.Fatal(err)
			}
			c.break_(w)
			dnsFirst := false
			w.machines.whenStarting = func(string) { dnsFirst = w.containers.answers(ctxTests, devDNS) == nil }
			if _, err := w.client.StartServer(ctxTests, s.ID); err != nil {
				t.Fatal(err)
			}
			if !dnsFirst {
				t.Error("the VM started while nothing answered on the DNS service's port")
			}
		})
	}
}

func TestARemovedZoneIsFinishedByRepeatingAndComesBackEmpty(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustZone("dev", labZone)
	zones := filepath.Join(w.dnsFolder("dev"), "zones")
	records, journal := filepath.Join(zones, labZone+".db"), filepath.Join(zones, labZone+".db.jnl")
	if err := os.WriteFile(records, []byte("updated records"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, []byte("journal"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.containers.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "named-checkconf refused the configuration"}
	if _, err := w.client.RemoveZone(ctxTests, "dev", labZone); code(err) != protocol.CodeInternal {
		t.Fatalf("a removal BIND refuses: %v", err)
	}
	if zones, _ := w.client.Zones(ctxTests, "dev"); !slices.Equal(zones, []string{devSuffix, labZone}) {
		t.Fatalf("a failed removal forgot the zone: %v", zones)
	}
	w.containers.refuse = nil
	if zones, err := w.client.RemoveZone(ctxTests, "dev", labZone); err != nil || !slices.Equal(zones, []string{devSuffix}) {
		t.Fatalf("the removal repeated: %v, %v", zones, err)
	}
	for _, file := range []string{records, journal} {
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is left: %v", file, err)
		}
	}
	w.routesToDNS()

	if err := os.WriteFile(journal, []byte("a journal left by a removal cut off"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.mustZone("dev", labZone)
	if text, err := os.ReadFile(records); err != nil || string(text) != zoneFile(labZone, netip.MustParseAddr("198.51.100.1")) {
		t.Errorf("the zone added again holds %q, %v; want it empty", text, err)
	}
	if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the zone added again has a journal: %v", err)
	}
}

func TestEveryRequestPullsAMissingImageWhileOthersGoOn(t *testing.T) {
	type world2 struct {
		*world
		stopped, running protocol.Server
		lan              protocol.ProviderVSwitch
	}
	for name, request := range map[string]func(w world2) error{
		"namespace create": func(w world2) error {
			_, err := w.engine.Create(ctxTests, "new", protocol.NamespaceSpec{Gateways: prefixes("192.0.2.33/28")})
			return err
		},
		"namespace up": func(w world2) error { _, err := w.engine.MakeNetwork(ctxTests, "dev"); return err },
		"server create": func(w world2) error {
			_, err := w.engine.CreateServer(ctxTests, w.spec("dev", "db", "198.51.100.12"))
			return err
		},
		"server start": func(w world2) error { _, err := w.engine.StartServer(ctxTests, w.stopped.ID); return err },
		"server reset": func(w world2) error { _, err := w.engine.ResetServer(ctxTests, w.running.ID); return err },
		"service start": func(w world2) error {
			_, err := w.engine.StartService(ctxTests, "dev", protocol.ServiceDNS)
			return err
		},
		"zone add": func(w world2) error { _, err := w.engine.AddZone(ctxTests, "dev", "new"); return err },
		"zone rm":  func(w world2) error { _, err := w.engine.RemoveZone(ctxTests, "dev", labZone); return err },
		"vswitch create": func(w world2) error {
			_, err := w.engine.CreateVSwitch(ctxTests, protocol.ProviderVSwitchSpec{
				Namespace: "dev", Name: "wan", VLAN: 4001, Gateways: prefixes("192.0.2.17/28"),
			})
			return err
		},
		"vswitch rm": func(w world2) error { return w.engine.RemoveVSwitch(ctxTests, w.lan.ID) },
	} {
		t.Run(name, func(t *testing.T) {
			w := world2{world: newWorld(t)}
			w.mustCreate("dev", "198.51.100.1/24")
			w.mustCreate("other", "203.0.113.1/24")
			w.running = w.mustServer(w.spec("dev", "api", "198.51.100.11"))
			w.stopped = w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			if _, err := w.client.StopServer(ctxTests, w.stopped.ID); err != nil {
				t.Fatal(err)
			}
			w.lan = w.mustVSwitch("dev", "lan", 4000, "192.0.2.1/28")
			if _, err := w.client.AddZone(ctxTests, "dev", labZone); err != nil {
				t.Fatal(err)
			}
			delete(w.containers.images, DNSImage)
			w.containers.pulling, w.containers.release = make(chan struct{}), make(chan struct{})
			pulling := w.containers.pulling
			done := make(chan error, 1)
			go func() { done <- request(w) }()
			select {
			case <-pulling:
			case err := <-done:
				t.Fatalf("answered without pulling the missing image: %v", err)
			}
			ctx, cancel := within()
			defer cancel()
			if _, err := w.client.StopService(ctx, "other", protocol.ServiceDNS); err != nil {
				t.Errorf("another namespace's change while the image is pulled: %v", err)
			}
			close(w.containers.release)
			if err := <-done; err != nil {
				t.Fatalf("the request after the pull: %v", err)
			}
		})
	}
}

func TestHostileNamesAreRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	for _, zone := range []string{
		"a/b", "../etc", "..", `a"b`, "a;b", "a{b", "a\nb", "a b", "a/b." + devSuffix, "x\n." + devSuffix, labZone + ".", "Lab", strings.Repeat("a", 64),
		strings.Repeat("a", 63) + "." + strings.Repeat("a", 63) + "." + strings.Repeat("a", 63) + "." + strings.Repeat("a", 63), ".lab", "",
	} {
		if _, err := w.engine.AddZone(ctxTests, "dev", zone); code(err) != protocol.CodeInvalid {
			t.Errorf("zone %q: %v", zone, err)
		}
	}
	if zones, _ := w.client.Zones(ctxTests, "dev"); !slices.Equal(zones, []string{devSuffix}) {
		t.Errorf("zones made: %v", zones)
	}
	if conf := w.containers.lastChecked(); strings.Count(conf, "zone ") != 2 {
		t.Errorf("BIND was given another zone:\n%s", conf)
	}
	for _, name := range []string{"a/b", "..", "a.b", `a"b`, "a;b", "a b", "A", "a\nb", "-a", "a-", strings.Repeat("a", protocol.MaxNamespaceName+1)} {
		if _, err := w.engine.Create(ctxTests, name, protocol.NamespaceSpec{Gateways: []netip.Prefix{netip.MustParsePrefix("203.0.113.1/24")}}); code(err) != protocol.CodeInvalid {
			t.Errorf("namespace %q: %v", name, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(w.dir, "state", "services"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "dev" {
		t.Errorf("the services' folder holds %v, %v", entries, err)
	}
}

func TestTheConfigurationOpensNoControlChannelAndAnswersOnlyItsRanges(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24", "192.0.2.1/28")
	conf := w.containers.lastChecked()
	for _, part := range []string{"controls { };", "allow-query { 198.51.100.0/24; 192.0.2.0/28; 198.18.0.0/15; 127.0.0.1; };"} {
		if !strings.Contains(conf, part) {
			t.Errorf("named.conf lacks %q:\n%s", part, conf)
		}
	}
}

func TestANamespaceWhoseRemovalFailsKeepsItsDNSServiceAndKey(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	key := w.showDNS("dev").Key.Secret
	w.netd.removeFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"}
	if err := w.client.RemoveNamespace(ctxTests, "dev"); err == nil {
		t.Fatal("the removal succeeded")
	}
	if s := w.showDNS("dev"); s.State != protocol.ServiceRunning || s.Key.Secret != key {
		t.Errorf("after a failed removal: %s, the key kept %v", s.State, s.Key.Secret == key)
	}
	w.netd.removeFailure = nil
	if err := w.client.RemoveNamespace(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	w.assertNoNamespace("dev")
}

func TestAPrunedImageIsPulledAgainForAChange(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	delete(w.containers.images, DNSImage)
	v := w.mustVSwitch("dev", "lan", 4000, "192.0.2.1/28")
	w.mustZone("dev", labZone)
	if w.containers.pulls != 1 {
		t.Errorf("%d pulls", w.containers.pulls)
	}
	if err := w.client.RemoveVSwitch(ctxTests, v.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAVSwitchMadeWhoseRangesTheDNSServiceRefusesSaysItWasMade(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.containers.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "named-checkconf refused the configuration"}
	_, err := w.createVSwitch("dev", "lan", 4000, "192.0.2.1/28")
	if err == nil || !regexp.MustCompile(`vSwitch vsw-[0-9a-f]{4} was made, but namespace dev's DNS service did not take its ranges: .*create it again`).MatchString(err.Error()) {
		t.Fatalf("answered %v", err)
	}
	listed, _ := w.client.VSwitches(ctxTests, "dev")
	if len(listed) != 1 || listed[0].State != protocol.VSwitchCreated {
		t.Fatalf("listed %+v", listed)
	}
	w.containers.refuse = nil
	again, err := w.createVSwitch("dev", "lan", 4000, "192.0.2.1/28")
	if err != nil || again.ID != listed[0].ID || !strings.Contains(w.containers.lastChecked(), "192.0.2.0/28;") {
		t.Fatalf("created again: %+v, %v", again, err)
	}
}

func TestAVSwitchMadeWhoseRangesCannotBeWrittenSaysItWasMade(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	etc := filepath.Join(w.services.folder("dev", protocol.ServiceDNS), "etc")
	if err := errors.Join(os.RemoveAll(etc), os.WriteFile(etc, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	_, err := w.createVSwitch("dev", "lan", 4000, "192.0.2.1/28")
	if code(err) != protocol.CodeInternal || !regexp.MustCompile(`vSwitch vsw-[0-9a-f]{4} was made, but namespace dev's DNS service did not take its ranges: .*not a directory\. To finish, create it again`).MatchString(err.Error()) {
		t.Fatalf("answered %v", err)
	}
	listed, _ := w.client.VSwitches(ctxTests, "dev")
	if len(listed) != 1 || listed[0].State != protocol.VSwitchCreated {
		t.Fatalf("listed %+v", listed)
	}
	if err := os.Remove(etc); err != nil {
		t.Fatal(err)
	}
	if again, err := w.createVSwitch("dev", "lan", 4000, "192.0.2.1/28"); err != nil || again.ID != listed[0].ID {
		t.Fatalf("created again: %+v, %v", again, err)
	}
}

func TestAServiceSystemdGaveUpOnIsListedFailedAndStartsAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.containers.fail(devUnit)
	if s := w.showDNS("dev"); s.State != protocol.ServiceFailed {
		t.Errorf("listed %s", s.State)
	}
	if s, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); err != nil || s.State != protocol.ServiceRunning {
		t.Errorf("started: %+v, %v", s, err)
	}
}

func TestADNSServiceSystemdIsStartingAgainIsUsedOnlyOnceItAnswers(t *testing.T) {
	for _, comesBack := range []bool{true, false} {
		t.Run(fmt.Sprintf("it answers again %v", comesBack), func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			if _, err := w.client.StopServer(ctxTests, s.ID); err != nil {
				t.Fatal(err)
			}
			w.containers.restarting(devUnit, devDNS, comesBack)
			dnsFirst := false
			w.machines.whenStarting = func(string) { dnsFirst = w.containers.answers(ctxTests, devDNS) == nil }
			if _, err := w.client.StartServer(ctxTests, s.ID); err != nil {
				t.Fatal(err)
			}
			if !dnsFirst {
				t.Error("the VM started while nothing answered on the DNS service's port")
			}
		})
	}
}

func TestChangesWhileSystemdStartsTheDNSServiceAgainAreReadAsItStarts(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.containers.restarting(devUnit, devDNS, false)
	if _, err := w.client.AddZone(ctxTests, "dev", labZone); err != nil {
		t.Errorf("a zone added: %v", err)
	}
	if _, err := w.createVSwitch("dev", "lan", 4000, "192.0.2.1/28"); err != nil {
		t.Errorf("a vSwitch created: %v", err)
	}
	if conf := w.containers.lastChecked(); !strings.Contains(conf, `zone "`+labZone+`"`) || !strings.Contains(conf, "192.0.2.0/28;") {
		t.Errorf("the configuration written:\n%s", conf)
	}
	if s, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); err != nil || s.State != protocol.ServiceRunning {
		t.Errorf("started: %+v, %v", s, err)
	}
}

func TestAFailedStartLeavesNothingStartingBehindItsError(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceDNS); err != nil {
		t.Fatal(err)
	}
	w.containers.startFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "systemd-run could not start the unit"}
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); code(err) != protocol.CodeInternal {
		t.Fatalf("the start: %v", err)
	}
	if w.containers.running(devUnit) {
		t.Error("systemd is left starting the unit behind the error")
	}
}

func TestANetworkMadeAgainUnderAServiceWithACertificateRestartsIt(t *testing.T) {
	for _, kind := range []protocol.ServiceKind{protocol.ServiceS3, protocol.ServiceRegistry, protocol.ServiceOIDC} {
		t.Run(string(kind), func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			if _, err := w.client.StartService(ctxTests, "dev", kind); err != nil {
				t.Fatal(err)
			}
			var started []string
			w.containers.whenStarted = func(unit string) { started = append(started, unit) }
			w.insides.reboot()
			if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
				t.Fatal(err)
			}
			if want := []string{devUnit, serviceUnit("dev", protocol.ServiceACME), serviceUnit("dev", kind)}; !slices.Equal(started, want) {
				t.Errorf("started %v, not %v", started, want)
			}
		})
	}
}

func TestAServiceWithACertificateWhoseImageIsMissingFailsAndSaysHowToPullIt(t *testing.T) {
	for kind, image := range map[protocol.ServiceKind]string{protocol.ServiceS3: S3Image, protocol.ServiceRegistry: RegistryImage, protocol.ServiceOIDC: OIDCImage} {
		t.Run(string(kind), func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			if _, err := w.client.StartService(ctxTests, "dev", kind); err != nil {
				t.Fatal(err)
			}
			w.insides.reboot()
			w.containers.reboot()
			delete(w.containers.images, image)
			var logged bytes.Buffer
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)
			if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
				t.Errorf("namespace up: %v", err)
			}
			if want := image + " is not on this workstation: run autark8s-dev service start " + string(kind) + " --namespace dev, which pulls it"; !strings.Contains(logged.String(), want) {
				t.Errorf("namespace up logged %q", logged.String())
			}
			if s, err := w.client.Service(ctxTests, "dev", kind); err != nil || s.State != protocol.ServiceFailed {
				t.Errorf("it is %s, %v", s.State, err)
			}
			if s, err := w.client.StartService(ctxTests, "dev", kind); err != nil || s.State != protocol.ServiceRunning {
				t.Errorf("started again it is %s, %v", s.State, err)
			}
		})
	}
}

func TestAStartThatFailsLeavesARunningServiceRunning(t *testing.T) {
	for _, kind := range []protocol.ServiceKind{protocol.ServiceS3, protocol.ServiceRegistry, protocol.ServiceOIDC} {
		t.Run(string(kind), func(t *testing.T) {
			w := oidcWorld(t)
			started, err := w.client.StartService(ctxTests, "dev", kind)
			if err != nil {
				t.Fatal(err)
			}
			w.engine.now = func() time.Time { return started.CertificateEnds.Add(-certificateRenewal + time.Hour) }
			w.containers.acme.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "no certificate now"}
			var logged bytes.Buffer
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)

			if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
				t.Errorf("namespace up: %v", err)
			}
			if !strings.Contains(logged.String(), "the start of namespace dev's "+serviceName(kind)+" service failed") || !strings.Contains(logged.String(), "no certificate now") {
				t.Errorf("namespace up logged %q", logged.String())
			}
			if _, err := w.client.StartService(ctxTests, "dev", kind); err == nil || !strings.Contains(err.Error(), "no certificate now. The "+serviceName(kind)+" service still runs") {
				t.Errorf("service start: %v", err)
			}
			if s, err := w.client.Service(ctxTests, "dev", kind); err != nil || s.State != protocol.ServiceRunning || !s.CertificateEnds.Equal(*started.CertificateEnds) {
				t.Errorf("after the failed renewals it is %s, its certificate ends %v, %v", s.State, s.CertificateEnds, err)
			}
			if err := w.containers.Stop(ctxTests, serviceUnit("dev", kind)); err != nil {
				t.Fatal(err)
			}
			if s, err := w.client.Service(ctxTests, "dev", kind); err != nil || s.State != protocol.ServiceStopped {
				t.Errorf("once its unit ended it is %s, %v", s.State, err)
			}
		})
	}
}

func TestAKindANewerEngineRecordedIsRefused(t *testing.T) {
	w := s3World(t)
	if _, err := w.engine.store.db.Exec("INSERT INTO services (namespace, kind, secret) VALUES ('dev', 'mail', '')"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.Services(ctxTests, "dev"); code(err) != protocol.CodeInternal || !strings.Contains(err.Error(), `"mail"`) || !strings.Contains(err.Error(), "run a newer engine") {
		t.Errorf("service ls: %v", err)
	}
}

func TestNoZoneTakesAServicesName(t *testing.T) {
	w := s3World(t)
	for _, kind := range protocol.ServiceKinds {
		for _, name := range aboutOf(kind, devSuffix).Names {
			zone := strings.TrimPrefix(name, "*.")
			if _, err := w.client.AddZone(ctxTests, "dev", zone); code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "names the namespace's") {
				t.Errorf("zone %s, a name of the %s service: %v", zone, serviceName(kind), err)
			}
		}
	}
}

func TestAServiceThatCannotBeShownSaysWhy(t *testing.T) {
	w := oidcWorld(t)
	w.startS3("dev")
	git := w.startGit("dev")
	if err := os.WriteFile(filepath.Join(git.Files, "data", gitHostKeyFile), []byte("no key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.engine.store.db.Exec("ALTER TABLE ca RENAME TO moved"); err != nil {
		t.Fatal(err)
	}
	for kind, why := range map[protocol.ServiceKind]string{protocol.ServiceGit: "host key", protocol.ServiceOIDC: "no such table: ca"} {
		if _, err := w.client.Service(ctxTests, "dev", kind); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("service show %s: %v", kind, err)
		}
	}
	if s := w.showS3("dev"); s.State != protocol.ServiceRunning {
		t.Errorf("the S3 service, which shows neither, is %s", s.State)
	}
}

func TestAKindTheEngineDoesNotHaveFailsByItsName(t *testing.T) {
	defer func() {
		if said := fmt.Sprint(recover()); !strings.Contains(said, `"mail"`) {
			t.Errorf("it says %s", said)
		}
	}()
	serviceName("mail")
}

func TestNamespaceUpWarnsOfAServiceWhoseStartFailed(t *testing.T) {
	const retry = " To try again, run autark8s-dev service start s3 --namespace dev"
	for name, c := range map[string]struct {
		before func(w *world, ends time.Time)
		want   func(ends time.Time) string
	}{
		"a renewal that fails": {
			func(w *world, ends time.Time) {
				w.engine.now = func() time.Time { return ends.Add(-certificateRenewal + time.Hour) }
			},
			func(ends time.Time) string {
				return "no certificate now. The S3 service still runs. Its certificate ends " + ends.UTC().Format(time.DateTime+" MST") + "." + retry
			},
		},
		"a certificate that ended": {
			func(w *world, ends time.Time) { w.engine.now = func() time.Time { return ends.Add(time.Hour) } },
			func(ends time.Time) string {
				return "no certificate now. The S3 service still runs. Its certificate ended " + ends.UTC().Format(time.DateTime+" MST") + "." + retry
			},
		},
		"a CA that was replaced": {
			func(w *world, _ time.Time) {
				w.netd.mu.Lock()
				defer w.netd.mu.Unlock()
				w.netd.trusted = nil
			},
			func(time.Time) string {
				return "no certificate now. The S3 service still runs. Its certificate is from a CA that was replaced: clients that trust this workstation's store refuse it." + retry
			},
		},
		"a renewal that fails with an error of a tool's": {
			func(w *world, ends time.Time) {
				w.engine.now = func() time.Time { return ends.Add(-certificateRenewal + time.Hour) }
				w.containers.acme.refuse = errors.New("no certificate now")
			},
			func(ends time.Time) string {
				return "no certificate now. The S3 service still runs. Its certificate ends " + ends.UTC().Format(time.DateTime+" MST") + "." + retry
			},
		},
		"a service that is down": {
			func(w *world, _ time.Time) {
				w.containers.startFailure, w.containers.failing = &protocol.Error{Code: protocol.CodeInternal, Message: "no certificate now"}, S3Image
				if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceS3); err != nil {
					w.t.Fatal(err)
				}
			},
			func(time.Time) string { return "no certificate now." + retry },
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := s3World(t)
			ends := *w.startS3("dev").CertificateEnds
			if ns, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil || ns.Warnings != nil {
				t.Fatalf("with every service up it warns of %+v, %v", ns.Warnings, err)
			}
			w.containers.acme.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "no certificate now"}
			c.before(w, ends)
			ns, err := w.client.MakeNetwork(ctxTests, "dev")
			want := []protocol.ServiceWarning{{Kind: protocol.ServiceS3, Message: "the S3 service's start failed: " + c.want(ends)}}
			if err != nil || !slices.Equal(ns.Warnings, want) {
				t.Errorf("it warns of %+v, %v, not of %+v", ns.Warnings, err, want)
			}
		})
	}
}

func TestNamespaceUpSucceedsWhenWhatItWarnsOfCannotBeRead(t *testing.T) {
	for name, c := range map[string]struct {
		breaks func(w *world)
		want   string
	}{
		"the service's state": {
			func(w *world) { w.containers.unreadable = devS3Unit },
			"systemctl --user show: exit status 1",
		},
		"its certificate": {
			func(w *world) {
				w.containers.acme.refuse = errors.New("no certificate now")
				if _, err := w.engine.store.db.Exec("UPDATE certificates SET chain = X'00' WHERE kind = 's3'"); err != nil {
					w.t.Fatal(err)
				}
			},
			"no certificate now. The S3 service still runs",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := oidcWorld(t)
			w.startS3("dev")
			if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceOIDC); err != nil {
				t.Fatal(err)
			}
			c.breaks(w)
			ns, err := w.client.MakeNetwork(ctxTests, "dev")
			want := []protocol.ServiceWarning{{Kind: protocol.ServiceS3,
				Message: "the S3 service's start failed: " + c.want + ". To try again, run autark8s-dev service start s3 --namespace dev"}}
			if err != nil || !slices.Equal(ns.Warnings, want) {
				t.Errorf("it warns of %+v, %v, not of %+v", ns.Warnings, err, want)
			}
			if !w.containers.running(devOIDCUnit) {
				t.Error("the OIDC service, which comes after, was not started")
			}
		})
	}
}

func TestAStartThatFailsStopsAServiceSystemdKeepsRestarting(t *testing.T) {
	w := s3World(t)
	started := w.startS3("dev")
	w.engine.now = func() time.Time { return started.CertificateEnds.Add(-certificateRenewal + time.Hour) }
	w.containers.acme.refuse = &protocol.Error{Code: protocol.CodeInternal, Message: "no certificate now"}
	w.containers.mu.Lock()
	w.containers.units[devS3Unit].state = protocol.ServiceStarting
	w.containers.mu.Unlock()
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceS3); err == nil || !strings.Contains(err.Error(), "no certificate now") || strings.Contains(err.Error(), "still runs") {
		t.Errorf("service start: %v", err)
	}
	if s := w.showS3("dev"); s.State != protocol.ServiceFailed || w.containers.running(devS3Unit) {
		t.Errorf("it is %s, and its unit is there: %t", s.State, w.containers.running(devS3Unit))
	}
}

func TestAServiceNotUpWhenTheRequestsTimeEndsIsStopped(t *testing.T) {
	for _, kind := range protocol.ServiceKinds {
		t.Run(string(kind), func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			if _, err := w.client.StopService(ctxTests, "dev", protocol.ServiceDNS); err != nil {
				t.Fatal(err)
			}
			ctx := w.endsAsStarts(serviceUnit("dev", kind))
			w.containers.silent = kind == protocol.ServiceDNS
			if _, err := w.engine.StartService(ctx, "dev", kind); err == nil {
				t.Error("the start succeeded")
			}
			want := protocol.ServiceFailed
			if kind == protocol.ServiceDNS {
				want = protocol.ServiceStopped
			}
			if s, err := w.client.Service(ctxTests, "dev", kind); err != nil || s.State != want {
				t.Errorf("it is %s, not %s, %v", s.State, want, err)
			}
			w.containers.whenStarted, w.containers.silent = nil, false
			if s, err := w.client.StartService(ctxTests, "dev", kind); err != nil || s.State != protocol.ServiceRunning {
				t.Errorf("started again it is %s, %v", s.State, err)
			}
		})
	}
}

func TestAnOIDCServiceNotUpWithItsNewUserWhenTheRequestsTimeEndsIsStopped(t *testing.T) {
	w := oidcWorld(t)
	ctx := w.endsAsStarts(devOIDCUnit)
	if _, err := w.engine.AddUser(ctx, "dev", "ada", protocol.UserSpec{}); err == nil {
		t.Error("the user was added")
	}
	if s, err := w.client.Service(ctxTests, "dev", protocol.ServiceOIDC); err != nil || s.State != protocol.ServiceFailed {
		t.Errorf("it is %s, %v", s.State, err)
	}
}

func TestADNSServiceSystemdStartsAgainIsStoppedWhenTheRequestsTimeEnds(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.containers.restarting(devUnit, devDNS, false)
	ctx, cancel := context.WithCancel(ctxTests)
	defer cancel()
	w.containers.whenAsked = cancel
	if _, err := w.engine.StartService(ctx, "dev", protocol.ServiceDNS); err == nil {
		t.Error("the start succeeded")
	}
	if s, err := w.client.Service(ctxTests, "dev", protocol.ServiceDNS); err != nil || s.State != protocol.ServiceStopped {
		t.Errorf("it is %s, %v", s.State, err)
	}
}

func TestAnOIDCServiceIsStoppedWhenTheRequestsTimeEndsAsItLosesAUser(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("ada", protocol.UserSpec{})
	ctx, cancel := context.WithCancel(ctxTests)
	defer cancel()
	w.containers.whenStopping = func(string) { cancel() }
	if _, err := w.engine.RemoveUser(ctx, "dev", "ada"); err == nil {
		t.Error("the removal succeeded")
	}
	if s, err := w.client.Service(ctxTests, "dev", protocol.ServiceOIDC); err != nil || s.State != protocol.ServiceFailed {
		t.Errorf("it is %s, %v", s.State, err)
	}
}

// endsAsStarts is a request's context that ends as a unit's container starts.
func (w *world) endsAsStarts(unit string) context.Context {
	ctx, cancel := context.WithCancel(ctxTests)
	w.t.Cleanup(cancel)
	w.containers.whenStarted = func(started string) {
		if started == unit {
			cancel()
		}
	}
	return ctx
}

func TestADNSStartWithoutTheNetworkDaemonLeavesTheACMEServiceRunning(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startACME("dev")
	w.stop()
	w.start(filepath.Join(w.dir, "nothing.sock"))
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceDNS); err != nil {
		t.Errorf("service start dns: %v", err)
	}
	if s := w.showACME("dev"); s.State != protocol.ServiceRunning {
		t.Errorf("the ACME service is %s", s.State)
	}
}
