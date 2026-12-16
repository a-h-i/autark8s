// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
	"software.sslmate.com/src/go-pkcs12"
)

// fakeIssuer is one running mock server: it serves the keystore and the configuration its files held as it started.
type fakeIssuer struct {
	server *httptest.Server
	// listens is the address its environment gives it.
	listens string
	jwk     map[string]string
	users   []oidcMapping
}

// fakeOIDC is every OIDC service's mock server, by unit.
type fakeOIDC struct {
	mu      sync.Mutex
	running map[string]*fakeIssuer
	starts  int
	// stolen: the key a server gives its issuer is another's, as when a request for another path came first.
	stolen map[string]string
	// broken: no server starts.
	broken bool
}

func (o *fakeOIDC) start(unit string, ct Container) error {
	o.stop(unit)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.broken {
		return &protocol.Error{Code: protocol.CodeInternal, Message: "the mock server exited"}
	}
	env := map[string]string{"SERVER_HOSTNAME": "0.0.0.0", "SERVER_PORT": "8080"}
	for _, variable := range ct.Env {
		name, value, _ := strings.Cut(variable, "=")
		env[name] = value
	}
	text, err := os.ReadFile(hostPath(ct, env["JSON_CONFIG_PATH"]))
	if err != nil {
		return err
	}
	var config struct {
		HTTPServer struct {
			SSL struct{ KeystoreFile, KeystorePassword string }
		}
		TokenProvider struct {
			KeyProvider struct{ InitialKeys string }
		}
		TokenCallbacks []struct {
			IssuerID        string
			RequestMappings []oidcMapping
		}
	}
	if err := json.Unmarshal(text, &config); err != nil {
		return err
	}
	keystore, err := os.ReadFile(hostPath(ct, config.HTTPServer.SSL.KeystoreFile))
	if err != nil {
		return err
	}
	key, leaf, above, err := pkcs12.DecodeChain(keystore, config.HTTPServer.SSL.KeystorePassword)
	if err != nil {
		return err
	}
	pair := tls.Certificate{PrivateKey: key, Certificate: [][]byte{leaf.Raw}}
	for _, ca := range above {
		pair.Certificate = append(pair.Certificate, ca.Raw)
	}
	if len(config.TokenCallbacks) != 1 || config.TokenCallbacks[0].IssuerID != oidcIssuer {
		return fmt.Errorf("the configuration is not of one issuer")
	}
	i := &fakeIssuer{listens: net.JoinHostPort(env["SERVER_HOSTNAME"], env["SERVER_PORT"]), users: config.TokenCallbacks[0].RequestMappings}
	if err := json.Unmarshal([]byte(config.TokenProvider.KeyProvider.InitialKeys), &i.jwk); err != nil {
		return err
	}
	if o.stolen != nil {
		i.jwk = o.stolen
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /"+oidcIssuer+"/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "kid": oidcIssuer, "n": i.jwk["n"], "e": i.jwk["e"]}}})
	})
	i.server = httptest.NewUnstartedServer(mux)
	i.server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	i.server.StartTLS()
	o.starts++
	o.running[unit] = i
	return nil
}

func (o *fakeOIDC) stop(unit string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if i := o.running[unit]; i != nil {
		i.server.Close()
		delete(o.running, unit)
	}
}

func (o *fakeOIDC) stopAll() {
	o.mu.Lock()
	defer o.mu.Unlock()
	for unit, i := range o.running {
		i.server.Close()
		delete(o.running, unit)
	}
}

// unit is the running mock server of a unit.
func (o *fakeOIDC) unit(unit string) *fakeIssuer {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.running[unit]
}

// signIn is the claims of the token a name gets at the sign-in page, or nil when the server fails to answer one.
func (i *fakeIssuer) signIn(name string) map[string]any {
	for _, m := range i.users {
		pattern, err := regexp.Compile("^(?:" + m.Match + ")$")
		switch {
		case m.Parameter == "subject" && err == nil && pattern.MatchString(name), m.Match == "*":
			if m.Claims["exp"] != nil {
				return nil
			}
			return m.Claims
		}
	}
	return map[string]any{"sub": name}
}

// dialOIDC connects to the mock server that listens on an address of a namespace.
func (c *fakeContainers) dialOIDC(ctx context.Context, network, address string) (net.Conn, error) {
	c.mu.Lock()
	var at string
	for unit := range c.units {
		if i := c.oidc.unit(unit); i != nil && i.listens == address {
			at = i.server.Listener.Addr().String()
		}
	}
	c.mu.Unlock()
	if at == "" {
		return nil, fmt.Errorf("dial tcp %s: connection refused", address)
	}
	return (&net.Dialer{}).DialContext(ctx, network, at)
}
