// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// RegistryImage is zot 2.1.24, the full image, which alone has the mirrors, pinned by digest; the digest is of an image
// index.
const RegistryImage = "ghcr.io/project-zot/zot@sha256:d8e106547699efc16c0267d7ff29efd7b17d93ecfc8c3b4d76437c2a690d9030"

// RegistryPort is the port the registry listens on, on its namespace's first gateway.
const RegistryPort = 5000

// The registry's folders: its configuration, mounted read-only, and what it holds.
const (
	registryConfDir = "/etc/zot"
	registryDataDir = "/var/lib/registry"
)

// The files of the configuration folder.
const (
	registryConfigFile = "config.json"
	registryUsersFile  = "htpasswd"
	registryCertFile   = "cert.pem"
	registryKeyFile    = "key.pem"
)

// registryLabel is the label right under a namespace's suffix that names its registry.
const registryLabel = "registry"

// registryMirrors are the public registries a registry mirrors, each under the path of its name, and their URLs.
var registryMirrors = []struct{ Path, URL string }{
	{"docker.io", "https://index.docker.io"},
	{"ghcr.io", "https://ghcr.io"},
	{"quay.io", "https://quay.io"},
	{"registry.k8s.io", "https://registry.k8s.io"},
}

const (
	// registryMirrorKeeps is how long a mirror keeps an image that no one pulls.
	registryMirrorKeeps = 30 * 24 * time.Hour
	// registrySweep is how often the registry looks for what to drop, and the least age of what it drops.
	registrySweep = time.Hour
	// registryUpstreamLimit is how long a mirror waits for its public registry to say what a tag is, before it serves what
	// it holds or says that it has nothing.
	registryUpstreamLimit = 30 * time.Second
	// registryAnswerLimit bounds one request: a first pull is answered once the whole image was fetched.
	registryAnswerLimit = time.Hour
	// registryReadyLimit bounds the wait for a registry to serve its certificate and take the namespace's credential.
	registryReadyLimit = 30 * time.Second
)

// registryAddress is where a namespace's registry listens: its first gateway, on the registry's port.
func registryAddress(ns namespaceRecord) netip.AddrPort {
	return netip.AddrPortFrom(ns.Gateways[0].Addr(), RegistryPort)
}

// registryName is the name of a registry under its namespace's suffix.
func registryName(suffix string) string { return registryLabel + "." + suffix }

// registryUser is the one user of a namespace's registry: no secret, and the same each time the registry is made.
func registryUser(namespace string) string { return "autark8s-dev-" + namespace }

// registryContainer runs zot on a network of its own that brings it the registry's port alone, and from which it
// reaches the registries it mirrors.
func registryContainer(folder string, ns namespaceRecord) Container {
	return Container{
		Image: RegistryImage,
		Mounts: []Mount{
			{Host: filepath.Join(folder, "etc"), Path: registryConfDir, ReadOnly: true},
			{Host: filepath.Join(folder, "data"), Path: registryDataDir},
		},
		Command: []string{"/usr/local/bin/zot-linux-amd64", "serve", registryConfDir + "/" + registryConfigFile},
		Network: &OwnNetwork{TCP: []netip.AddrPort{registryAddress(ns)}, Outward: true},
	}
}

// registryConfig is zot's configuration: everyone reads, one user writes outside the mirrors' paths, and no one writes
// under them. Its one extension is the mirrors.
func registryConfig(user string) (string, error) {
	read := []string{"read"}
	access := map[string]any{"**": map[string]any{"anonymousPolicy": read, "defaultPolicy": read,
		"policies": []any{map[string]any{"users": []string{user}, "actions": []string{"read", "create", "update", "delete"}}}}}
	keeps, sweep := registryMirrorKeeps.String(), registrySweep.String()
	recent := map[string]any{"pulledWithin": keeps, "pushedWithin": keeps}
	stores := map[string]any{}
	var mirrors []any
	for _, m := range registryMirrors {
		access[m.Path+"/**"] = map[string]any{"anonymousPolicy": read, "defaultPolicy": read}
		mirrors = append(mirrors, map[string]any{"urls": []string{m.URL}, "onDemand": true, "tlsVerify": true, "manifestCheckTimeout": registryUpstreamLimit.String(),
			"content": []any{map[string]any{"prefix": "**", "destination": "/" + m.Path}}})
		// An index none of whose platforms was pulled is dropped at the age of gcDelay, whatever the retention says.
		stores["/"+m.Path] = map[string]any{"rootDirectory": registryDataDir + "/" + m.Path, "gc": true, "gcDelay": keeps, "gcInterval": sweep,
			"retention": map[string]any{"delay": sweep, "policies": []any{
				map[string]any{"repositories": []string{"**"}, "deleteReferrers": true, "deleteUntagged": true, "keepUntagged": recent,
					"keepTags": []any{map[string]any{"patterns": []string{".*"}, "pulledWithin": keeps, "pushedWithin": keeps}}},
			}}}
	}
	text, err := json.MarshalIndent(map[string]any{
		"distSpecVersion": "1.1.1",
		"storage": map[string]any{
			"rootDirectory": registryDataDir + "/pushed", "gc": true, "gcDelay": sweep, "gcInterval": sweep,
			"retention": map[string]any{"delay": sweep, "policies": []any{
				map[string]any{"repositories": []string{"**"}, "deleteReferrers": true, "deleteUntagged": true},
			}},
			"subPaths": stores,
		},
		"http": map[string]any{
			"address": "0.0.0.0", "port": strconv.Itoa(RegistryPort), "compat": []string{"docker2s2"},
			"readTimeout": registryAnswerLimit.String(), "writeTimeout": registryAnswerLimit.String(),
			"tls":           map[string]any{"cert": registryConfDir + "/" + registryCertFile, "key": registryConfDir + "/" + registryKeyFile},
			"auth":          map[string]any{"htpasswd": map[string]any{"path": registryConfDir + "/" + registryUsersFile}},
			"accessControl": map[string]any{"repositories": access},
		},
		"log":        map[string]any{"level": "info"},
		"extensions": map[string]any{"sync": map[string]any{"enable": true, "registries": mirrors}},
	}, "", "  ")
	return string(text) + "\n", err
}

// registryUsers is the file zot reads its one user from: the one held, when it is for the password, and otherwise a new
// one.
func registryUsers(held, user, password string) (string, error) {
	hash, named := strings.CutPrefix(strings.TrimSpace(held), user+":")
	if named && bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil {
		return held, nil
	}
	made, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return user + ":" + string(made) + "\n", err
}

// registryRecord is the record of a namespace's registry, made with a new password when it is missing.
func (e *Engine) registryRecord(ctx context.Context, name string) (serviceRecord, error) {
	rec, found, err := e.store.service(ctx, name, protocol.ServiceRegistry)
	if err != nil || found {
		return rec, err
	}
	rec = serviceRecord{Namespace: name, Kind: protocol.ServiceRegistry, Secret: rand.Text()}
	return rec, e.store.inTx(ctx, func(tx storeTx) error { return tx.insertService(ctx, rec) })
}

// registryFiles writes the files a registry reads. A running one whose configuration or user changes is stopped first;
// a new certificate alone is written beside it, and it serves that one without a restart.
func (e *Engine) registryFiles(ctx context.Context, ns namespaceRecord, rec serviceRecord, certificate certificateRecord) error {
	folder := e.services.folder(ns.Name, protocol.ServiceRegistry)
	etc := filepath.Join(folder, "etc")
	config, err := registryConfig(registryUser(ns.Name))
	if err != nil {
		return err
	}
	held, err := os.ReadFile(filepath.Join(etc, registryUsersFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	users, err := registryUsers(string(held), registryUser(ns.Name), rec.Secret)
	if err != nil {
		return err
	}
	settings := map[string]string{registryConfigFile: config, registryUsersFile: users}
	if !holdsFiles(etc, settings) {
		if err := e.services.Containers.Stop(ctx, serviceUnit(ns.Name, protocol.ServiceRegistry)); err != nil {
			return err
		}
		for _, dir := range []string{etc, filepath.Join(folder, "data")} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
		}
		if err := writeFiles(etc, settings); err != nil {
			return err
		}
	}
	chain, key, err := certificate.files()
	if err != nil {
		return err
	}
	served := map[string]string{registryCertFile: chain, registryKeyFile: key}
	if holdsFiles(etc, served) {
		return nil
	}
	return writeFiles(etc, served)
}

// registryStart starts or restarts a namespace's registry, with a certificate that is not near its end. A running one
// that does not come to serve its certificate is started again.
func (e *Engine) registryStart(ctx context.Context, ns namespaceRecord, restart bool) error {
	present, err := e.services.Containers.Present(ctx, RegistryImage)
	if err != nil {
		return err
	}
	if !present {
		return imageMissing(protocol.ServiceRegistry, ns.Name)
	}
	rec, err := e.registryRecord(ctx, ns.Name)
	if err != nil {
		return err
	}
	suffix := e.suffix(ns.Name)
	certificate, err := e.certificate(ctx, ns, protocol.ServiceRegistry, serviceNames(protocol.ServiceRegistry, suffix))
	if err != nil {
		return err
	}
	if err := e.registryFiles(ctx, ns, rec, certificate); err != nil {
		return err
	}
	if err := e.namesPoint(ctx, ns, protocol.ServiceRegistry, ns.Gateways[0].Addr()); err != nil {
		return err
	}
	ca, _, err := e.store.ca(ctx)
	if err != nil {
		return err
	}
	server := RegistryServer{At: registryAddress(ns), Name: registryName(suffix), Root: ca.Root, Chain: certificate.Chain,
		User: registryUser(ns.Name), Password: rec.Secret}
	ready := func(ctx context.Context) error { return e.services.Registry.Ready(ctx, server) }
	up := func(restart bool) (bool, error) {
		return e.unitUp(ctx, serviceUnit(ns.Name, protocol.ServiceRegistry),
			registryContainer(e.services.folder(ns.Name, protocol.ServiceRegistry), ns), []netip.AddrPort{server.At}, restart, ready)
	}
	started, err := up(restart)
	if err != nil || started || ready(ctx) == nil {
		return err
	}
	_, err = up(true)
	return err
}

// RegistryServer is a registry as the engine reaches it: its address, its name, the root its certificate chains to, the
// certificate it is to serve, and the namespace's credential.
type RegistryServer struct {
	At   netip.AddrPort
	Name string
	// Root is the root's certificate in DER, and Chain the certificate it serves, with the CAs below the root.
	Root, Chain    []byte
	User, Password string
}

// RegistryClient asks a registry whether it is ready.
type RegistryClient struct {
	// Dial connects to a registry's address.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Limit bounds the wait for a registry to be ready.
	Limit time.Duration
}

// Ready waits until the registry serves its certificate and takes the credential, and fails when it does not in time.
func (c RegistryClient) Ready(ctx context.Context, server RegistryServer) error {
	ctx, cancel := context.WithTimeout(ctx, c.Limit)
	defer cancel()
	var last error
	for {
		err := c.ask(ctx, server)
		if err == nil {
			return nil
		}
		if last == nil || ctx.Err() == nil {
			last = err
		}
		select {
		case <-ctx.Done():
			return fail(protocol.CodeInternal, "the registry did not serve its certificate and take the namespace's credential on %s within %s: %v",
				server.At, c.Limit, last)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// ask sends the registry one request with the credential, on a connection of its own.
func (c RegistryClient) ask(ctx context.Context, server RegistryServer) error {
	root, err := x509.ParseCertificate(server.Root)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://%s:%d/v2/", server.Name, server.At.Port()), nil)
	if err != nil {
		return err
	}
	request.SetBasicAuth(server.User, server.Password)
	client := http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return c.Dial(ctx, network, server.At.String())
			},
			TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: server.Name},
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	answer, err := client.Do(request)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("it answered %s", answer.Status)
	}
	if !bytes.HasPrefix(server.Chain, answer.TLS.PeerCertificates[0].Raw) {
		return errors.New("it serves another certificate")
	}
	return nil
}
