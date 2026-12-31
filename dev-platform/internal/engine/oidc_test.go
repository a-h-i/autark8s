// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const devOIDCUnit = "autark8s-dev-oidc-dev.service"

// oidcWorld is a world with namespace dev and its running OIDC service.
func oidcWorld(t *testing.T) *world {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startOIDC("dev")
	return w
}

func (w *world) startOIDC(namespace string) protocol.Service {
	w.t.Helper()
	s, err := w.client.StartService(ctxTests, namespace, protocol.ServiceOIDC)
	if err != nil {
		w.t.Fatalf("service start oidc: %v", err)
	}
	return s
}

func (w *world) mustUser(name string, spec protocol.UserSpec) []protocol.User {
	w.t.Helper()
	users, err := w.client.AddUser(ctxTests, "dev", name, spec)
	if err != nil {
		w.t.Fatalf("user add %s: %v", name, err)
	}
	return users
}

// issuer is the running mock server of a unit.
func (w *world) issuer(unit string) *fakeIssuer {
	w.t.Helper()
	i := w.containers.oidc.unit(unit)
	if i == nil {
		w.t.Fatalf("%s does not run", unit)
	}
	return i
}

// issuerChain is the chain the OIDC service of dev sends.
func (w *world) issuerChain() []*x509.Certificate {
	w.t.Helper()
	conn, err := tls.Dial("tcp", w.issuer(devOIDCUnit).server.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		w.t.Fatal(err)
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates
}

func TestStartingOIDCMakesTheACMEServiceAndServesItsCertificateAtItsName(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	started := w.startOIDC("dev")
	if started.State != protocol.ServiceRunning || started.Address != "198.51.100.1:8444" || started.Issuer != "https://oidc."+devSuffix+":8444/default" {
		t.Errorf("started %+v", started)
	}
	if !slices.Equal(started.Made, []protocol.ServiceKind{protocol.ServiceACME}) || !w.containers.running(devACMEUnit) {
		t.Errorf("the start says it made %v, and the ACME service runs: %t", started.Made, w.containers.running(devACMEUnit))
	}
	chain := w.issuerChain()
	if len(chain) != 3 || !slices.Equal(chain[0].DNSNames, []string{"oidc." + devSuffix}) || len(chain[0].IPAddresses) != 0 {
		t.Errorf("it serves %d certificates, the first for %v and %v", len(chain), chain[0].DNSNames, chain[0].IPAddresses)
	}
	if started.CertificateEnds == nil || !started.CertificateEnds.Equal(chain[0].NotAfter) || started.Root != w.showCA().Certificate {
		t.Errorf("its certificate ends %v and it says %v; it shows the user's root: %t", chain[0].NotAfter, started.CertificateEnds, started.Root == w.showCA().Certificate)
	}
	if at := w.containers.s3.point("oidc." + devSuffix); at != netip.MustParseAddr("198.51.100.1") {
		t.Errorf("its name is at %v", at)
	}
	if again := w.startOIDC("dev"); len(again.Made) != 0 || w.containers.oidc.starts != 1 {
		t.Errorf("started again it says it made %v, after %d starts of its container", again.Made, w.containers.oidc.starts)
	}
}

func TestAUsersTokenCarriesTheClaimsItsOwnerGave(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("alice", protocol.UserSpec{Roles: []string{"ops", "admin", "ops"}, Email: "alice@example.com"})
	w.mustUser("bob", protocol.UserSpec{Roles: []string{"developer"}})
	users := w.mustUser("c.d", protocol.UserSpec{})
	if want := []protocol.User{{Name: "alice", Roles: []string{"admin", "ops"}, Email: "alice@example.com"}, {Name: "bob", Roles: []string{"developer"}}, {Name: "c.d"}}; !reflect.DeepEqual(users, want) {
		t.Errorf("the users are %+v", users)
	}
	for name, want := range map[string]map[string]any{
		"alice":   {"sub": "alice", "preferred_username": "alice", "roles": []any{"admin", "ops"}, "email": "alice@example.com", "email_verified": true},
		"bob":     {"sub": "bob", "preferred_username": "bob", "roles": []any{"developer"}},
		"c.d":     {"sub": "c.d", "preferred_username": "c.d"},
		"mallory": nil,
		"Alice":   nil,
		"cxd":     nil,
		"":        nil,
	} {
		if got := w.issuer(devOIDCUnit).signIn(name); !reflect.DeepEqual(got, want) {
			t.Errorf("%q signs in with %v, not %v", name, got, want)
		}
	}
}

func TestAUserAddedOrRemovedTakesEffectAndTheKeyStays(t *testing.T) {
	w := oidcWorld(t)
	key := w.issuer(devOIDCUnit).jwk["n"]
	if w.issuer(devOIDCUnit).signIn("alice") != nil {
		t.Error("a new service signs alice in")
	}
	w.mustUser("alice", protocol.UserSpec{Roles: []string{"admin"}})
	starts := w.containers.oidc.starts
	w.mustUser("alice", protocol.UserSpec{Roles: []string{"admin"}})
	if w.issuer(devOIDCUnit).signIn("alice") == nil || w.containers.oidc.starts != starts {
		t.Errorf("alice signs in: %t; adding alice again started it %d more times", w.issuer(devOIDCUnit).signIn("alice") != nil, w.containers.oidc.starts-starts)
	}
	for _, other := range []protocol.UserSpec{{}, {Roles: []string{"admin"}, Email: "alice@example.com"}} {
		if _, err := w.client.AddUser(ctxTests, "dev", "alice", other); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "user rm alice --namespace dev") {
			t.Errorf("alice added as %+v: %v", other, err)
		}
	}
	for range 2 {
		if users, err := w.client.RemoveUser(ctxTests, "dev", "alice"); err != nil || len(users) != 0 {
			t.Errorf("removed: %v, %v", users, err)
		}
	}
	if w.issuer(devOIDCUnit).signIn("alice") != nil || w.issuer(devOIDCUnit).jwk["n"] != key {
		t.Error("alice still signs in, or the key is another")
	}
}

func TestUsersThatCannotBeReadFailTheOIDCServiceAlone(t *testing.T) {
	w := s3World(t)
	if _, err := w.engine.store.db.Exec("ALTER TABLE oidc_users RENAME TO moved"); err != nil {
		t.Fatal(err)
	}
	w.startS3("dev")
	w.startRegistry("dev")
	w.mustBucket("state", false)
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceOIDC); err == nil || !strings.Contains(err.Error(), "no such table: oidc_users") {
		t.Errorf("service start oidc: %v", err)
	}
}

func TestAStoppedOIDCServiceTakesItsUsersAsItStarts(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.client.AddUser(ctxTests, "dev", "alice", protocol.UserSpec{}); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "service start oidc --namespace dev") {
		t.Errorf("a user of a namespace without the service: %v", err)
	}
	w.startOIDC("dev")
	w.stopService(protocol.ServiceOIDC)
	w.mustUser("alice", protocol.UserSpec{})
	if w.containers.running(devOIDCUnit) {
		t.Error("a user added started a stopped service")
	}
	w.startOIDC("dev")
	if w.issuer(devOIDCUnit).signIn("alice") == nil {
		t.Error("alice does not sign in")
	}
}

func TestAUserRemovedWhileTheServiceCannotStartDoesNotSignIn(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("alice", protocol.UserSpec{})
	w.containers.oidc.broken = true
	_, err := w.client.RemoveUser(ctxTests, "dev", "alice")
	if err == nil || !strings.Contains(err.Error(), "user alice is removed in the record") || !strings.Contains(err.Error(), "is stopped") || !strings.Contains(err.Error(), "service start oidc --namespace dev") {
		t.Errorf("the removal says %v", err)
	}
	if s, err := w.client.Service(ctxTests, "dev", protocol.ServiceOIDC); err != nil || s.State != protocol.ServiceFailed {
		t.Errorf("the service is %s, %v", s.State, err)
	}
	w.containers.oidc.broken = false
	w.startOIDC("dev")
	if w.issuer(devOIDCUnit).signIn("alice") != nil {
		t.Error("alice still signs in")
	}
}

func TestAUserRemovedWhileSystemdRestartsTheServiceNoLongerSignsIn(t *testing.T) {
	for _, state := range []protocol.ServiceState{protocol.ServiceStopping, protocol.ServiceStarting} {
		w := oidcWorld(t)
		w.mustUser("alice", protocol.UserSpec{})
		w.containers.units[devOIDCUnit].state = state
		if _, err := w.client.RemoveUser(ctxTests, "dev", "alice"); err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		if w.issuer(devOIDCUnit).signIn("alice") != nil {
			t.Errorf("a user removed while the service is %s still signs in", state)
		}
	}
}

func TestAServiceStartedWhileItsUnitStopsRuns(t *testing.T) {
	w := oidcWorld(t)
	w.containers.units[devOIDCUnit].state = protocol.ServiceStopping
	if s, err := w.client.StartService(ctxTests, "dev", protocol.ServiceOIDC); err != nil || s.State != protocol.ServiceRunning {
		t.Errorf("it is %s, %v", s.State, err)
	}
}

func TestAUserRemovedWhoseRunningServiceIsNotTouchedIsNotToldItStopped(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("alice", protocol.UserSpec{})
	if _, err := w.engine.store.db.Exec("ALTER TABLE certificates RENAME TO moved"); err != nil {
		t.Fatal(err)
	}
	_, err := w.client.RemoveUser(ctxTests, "dev", "alice")
	if err == nil || !strings.Contains(err.Error(), "user alice is removed in the record, but the engine could not confirm that namespace dev's OIDC service took it") ||
		!strings.Contains(err.Error(), "no such table: certificates") || !strings.Contains(err.Error(), "service start oidc --namespace dev") || strings.Contains(err.Error(), "is stopped") {
		t.Errorf("the removal says %v", err)
	}
	if !w.containers.running(devOIDCUnit) {
		t.Error("the service does not run")
	}
}

func TestAUserRemovedFromTheServiceWhoseStateCannotBeRecordedIsNotToldItFailed(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("alice", protocol.UserSpec{})
	if _, err := w.engine.store.db.Exec("CREATE TRIGGER refuse BEFORE UPDATE OF failed ON services BEGIN SELECT RAISE(ABORT, 'disk full'); END"); err != nil {
		t.Fatal(err)
	}
	_, err := w.client.RemoveUser(ctxTests, "dev", "alice")
	if err == nil || !strings.Contains(err.Error(), "user alice is removed in the record, but the engine could not confirm that namespace dev's OIDC service took it: ") ||
		!strings.Contains(err.Error(), "disk full") || !strings.Contains(err.Error(), "service start oidc --namespace dev") {
		t.Errorf("the removal says %v", err)
	}
	if !w.containers.running(devOIDCUnit) || w.issuer(devOIDCUnit).signIn("alice") != nil {
		t.Error("the service does not run without alice")
	}
}

func TestTheSigningKeyOutlastsARestartAndIsOneNamespaces(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("alice", protocol.UserSpec{})
	key := w.issuer(devOIDCUnit).jwk["n"]
	w.insides.reboot()
	w.containers.reboot()
	if _, err := w.client.MakeNetwork(ctxTests, "dev"); err != nil {
		t.Fatal(err)
	}
	if i := w.issuer(devOIDCUnit); i.jwk["n"] != key || i.signIn("alice") == nil {
		t.Error("after a restart of the workstation it has another key, or no alice")
	}
	w.mustCreate("ops", "203.0.113.1/24")
	w.startOIDC("ops")
	if w.issuer("autark8s-dev-oidc-ops.service").jwk["n"] == key {
		t.Error("two namespaces have one key")
	}
	if err := w.client.RemoveService(ctxTests, "dev", protocol.ServiceOIDC); err != nil {
		t.Fatal(err)
	}
	if at := w.containers.s3.point("oidc." + devSuffix); at.IsValid() || w.containers.running(devOIDCUnit) {
		t.Errorf("after its removal its name is at %v, and it runs: %t", at, w.containers.running(devOIDCUnit))
	}
	w.startOIDC("dev")
	if i := w.issuer(devOIDCUnit); i.jwk["n"] == key || i.signIn("alice") != nil {
		t.Error("a service made again has the removed one's key or users")
	}
}

func TestAServiceThatSignsWithAnotherKeyDoesNotCount(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.mustCreate("ops", "203.0.113.1/24")
	w.startOIDC("ops")
	w.containers.oidc.stolen = w.issuer("autark8s-dev-oidc-ops.service").jwk
	if _, err := w.client.StartService(ctxTests, "dev", protocol.ServiceOIDC); err == nil || !strings.Contains(err.Error(), "not the engine's") {
		t.Errorf("the start: %v", err)
	}
	if w.containers.running(devOIDCUnit) {
		t.Error("it runs on")
	}
	w.containers.oidc.stolen = nil
	w.startOIDC("dev")
}

func TestAnOIDCStartReplacesACertificateNearItsEnd(t *testing.T) {
	w := oidcWorld(t)
	first := w.issuerChain()[0]
	w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal - time.Hour) }
	w.startOIDC("dev")
	if !w.issuerChain()[0].Equal(first) || w.containers.oidc.starts != 1 {
		t.Errorf("a start with over 10 days left replaced the certificate, or started the container again (%d starts)", w.containers.oidc.starts)
	}
	w.engine.now = func() time.Time { return first.NotAfter.Add(-certificateRenewal + time.Hour) }
	w.mustUser("alice", protocol.UserSpec{})
	if !w.issuerChain()[0].Equal(first) {
		t.Error("a user added took a new certificate")
	}
	if w.startOIDC("dev"); w.issuerChain()[0].Equal(first) || w.issuer(devOIDCUnit).signIn("alice") == nil {
		t.Error("a start with under 10 days left serves the old certificate, or lost alice")
	}
}

func TestAUsersNameRolesAndEmailHaveLimits(t *testing.T) {
	w := oidcWorld(t)
	long := strings.Repeat("a", 65)
	for _, name := range []string{"-a", ".a", "a b", "a/b", "${client_id}", "a*", "ä", long} {
		if _, err := w.client.AddUser(ctxTests, "dev", name, protocol.UserSpec{}); code(err) != protocol.CodeInvalid {
			t.Errorf("user %q: %v", name, err)
		}
		if _, err := w.client.RemoveUser(ctxTests, "dev", name); code(err) != protocol.CodeInvalid {
			t.Errorf("user %q removed: %v", name, err)
		}
	}
	for _, role := range []string{"", "a b", "${subject}", "-a", "a,b", long} {
		if _, err := w.client.AddUser(ctxTests, "dev", "alice", protocol.UserSpec{Roles: []string{role}}); code(err) != protocol.CodeInvalid {
			t.Errorf("role %q: %v", role, err)
		}
	}
	many := make([]string, 33)
	for i := range many {
		many[i] = "r" + strings.Repeat("x", i)
	}
	if _, err := w.client.AddUser(ctxTests, "dev", "alice", protocol.UserSpec{Roles: many}); code(err) != protocol.CodeInvalid {
		t.Errorf("33 roles: %v", err)
	}
	for _, email := range []string{"alice", "a b@example.com", "${subject}@example.com", "a@", "a@b@c", "a@" + strings.Repeat("b", 253)} {
		if _, err := w.client.AddUser(ctxTests, "dev", "alice", protocol.UserSpec{Email: email}); code(err) != protocol.CodeInvalid {
			t.Errorf("email %q: %v", email, err)
		}
	}
	w.mustUser("Alice.B_c-d@example.com", protocol.UserSpec{Roles: many[:32], Email: "a.b+c@mail.example.com"})
	w.mustUser(long[1:], protocol.UserSpec{Roles: []string{"team:ops/read"}, Email: "a@localhost"})
}

func TestTheSigningKeyAndTheKeystorePasswordAreInTheUsersOwnFilesAlone(t *testing.T) {
	w := oidcWorld(t)
	w.mustUser("alice", protocol.UserSpec{})
	folder := filepath.Join(w.services.Dir, "dev", "oidc", "etc")
	text, err := os.ReadFile(filepath.Join(folder, oidcConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		HTTPServer struct {
			SSL struct{ KeystorePassword string }
		}
	}
	if err := json.Unmarshal(text, &config); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if info, err := entry.Info(); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, %v", entry.Name(), info.Mode(), err)
		}
	}
	w.containers.mu.Lock()
	ct := w.containers.units[devOIDCUnit].container
	w.containers.mu.Unlock()
	shown := w.rawGet(protocol.ServicePath("dev", protocol.ServiceOIDC))
	listed, users := w.rawGet(protocol.ServicesPath), w.rawGet(protocol.UsersPath("dev"))
	private := w.issuer(devOIDCUnit).jwk["d"]
	recorded, err := w.engine.recordedService(ctxTests, "dev", protocol.ServiceOIDC)
	if err != nil {
		t.Fatal(err)
	}
	w.containers.oidc.broken = true
	_, failure := w.client.AddUser(ctxTests, "dev", "bob", protocol.UserSpec{})
	if failure == nil {
		t.Fatal("a server that does not start did not fail the change")
	}
	for what, secret := range map[string]string{"the signing key": private, "the recorded key": recorded.Secret, "the keystore's password": config.HTTPServer.SSL.KeystorePassword} {
		if len(secret) < 32 {
			t.Fatalf("%s is %d long", what, len(secret))
		}
		for where, text := range map[string]string{"show": shown, "the list": listed, "the users": users, "a failure": failure.Error(),
			"the container's command and environment": strings.Join(append(ct.Command, ct.Env...), " ")} {
			if strings.Contains(text, secret) {
				t.Errorf("%s carries %s", where, what)
			}
		}
	}
}
