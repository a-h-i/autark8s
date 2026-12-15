// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/rootca"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// ACMEImage is step-ca 0.30.2, pinned by digest; the digest is of an image index.
const ACMEImage = "docker.io/smallstep/step-ca@sha256:a2b17872915c193259b75a5474c398326f41bd199f0842093e52cf4182bc8270"

// ACMEPort is the port the ACME service listens on, on its namespace's first gateway.
const ACMEPort = 8443

// acmeProvisioner is the name of step-ca's one provisioner, in the directory's URL.
const acmeProvisioner = "acme"

// certificateLifetime is how long a certificate of the ACME service lasts, by default and at most.
const certificateLifetime = 30 * 24 * time.Hour

// certificateRenewal is how long before its end the engine replaces a service's certificate, and acmeCARenewal how long
// before its end it replaces the certificate of an ACME service's CA, as each service starts.
const (
	certificateRenewal = 10 * 24 * time.Hour
	acmeCARenewal      = 90 * 24 * time.Hour
)

// The ACME service's folders: its configuration, mounted read-only, and step-ca's database of accounts and orders.
const (
	acmeConfDir = "/etc/step-ca"
	acmeDataDir = "/var/lib/step-ca"
)

// acmeRootFile is the root's file in the configuration folder.
const acmeRootFile = "root.pem"

// acmeAddress is where a namespace's ACME service listens: its first gateway, on the ACME port.
func acmeAddress(ns namespaceRecord) netip.AddrPort {
	return netip.AddrPortFrom(ns.Gateways[0].Addr(), ACMEPort)
}

// acmeResolver is where step-ca sends every lookup: the DNS service on the network they share. On any other network it
// is a port that needs root, so no other user of the workstation answers there either.
const acmeResolver = "127.0.0.1:53"

// acmeContainer runs step-ca on the network of the namespace's DNS service. Its program carries NET_BIND_SERVICE as a
// file capability, and does not start without it.
func acmeContainer(folder string, ns namespaceRecord) Container {
	return Container{
		Image: ACMEImage,
		Mounts: []Mount{
			{Host: filepath.Join(folder, "etc"), Path: acmeConfDir, ReadOnly: true},
			{Host: filepath.Join(folder, "data"), Path: acmeDataDir},
		},
		Command:      []string{"/usr/local/bin/step-ca", "--resolver=" + acmeResolver, acmeConfDir + "/ca.json"},
		Capabilities: []string{"NET_BIND_SERVICE"},
		Joins:        serviceUnit(ns.Name, protocol.ServiceDNS),
	}
}

// acmeTemplate makes step-ca's certificates: for servers alone, and for names that are a zone of the namespace or under
// one; it fails for any other, and step-ca then signs nothing. A policy of step-ca's holds only one label under a zone,
// and none at all without a zone.
const acmeTemplate = `{{- $zones := list %s }}
{{- range .SANs }}
{{- $name := lower .Value }}{{ $held := false }}
{{- range $zones }}{{ if or (eq $name .) (hasSuffix (print "." .) $name) }}{{ $held = true }}{{ end }}{{ end }}
{{- if not (and $held (eq .Type "dns")) }}{{ fail (print .Value " is in no zone of the namespace") }}{{ end }}
{{- end }}
{"subject": {{ toJson .Subject }}, "sans": {{ toJson .SANs }}, "keyUsage": ["digitalSignature"], "extKeyUsage": ["serverAuth"]}
`

// acmeConfig is step-ca's configuration: one provisioner, which issues after a DNS-01 challenge alone, for names in the
// zones alone, and renews nothing, and neither an admin API nor a password.
func acmeConfig(at netip.AddrPort, zones []string) (string, error) {
	lifetime := certificateLifetime.String()
	quoted := make([]string, len(zones))
	for i, zone := range zones {
		quoted[i] = strconv.Quote(zone)
	}
	text, err := json.MarshalIndent(map[string]any{
		"root":     acmeConfDir + "/" + acmeRootFile,
		"crt":      acmeConfDir + "/ca.pem",
		"key":      acmeConfDir + "/ca-key.pem",
		"address":  fmt.Sprintf(":%d", at.Port()),
		"dnsNames": []string{at.Addr().String()},
		"logger":   map[string]any{"format": "text"},
		"db":       map[string]any{"type": "badgerv2", "dataSource": acmeDataDir},
		"authority": map[string]any{"provisioners": []any{map[string]any{
			"type":       "ACME",
			"name":       acmeProvisioner,
			"challenges": []string{"dns-01"},
			"claims":     map[string]any{"defaultTLSCertDuration": lifetime, "maxTLSCertDuration": lifetime, "disableRenewal": true},
			"options":    map[string]any{"x509": map[string]any{"template": fmt.Sprintf(acmeTemplate, strings.Join(quoted, " "))}},
		}}},
	}, "", "  ")
	return string(text) + "\n", err
}

// acmeFiles are the configuration folder's files, by name: ca.pem holds the service's CA, then the engine's, so that
// every chain step-ca sends ends below the root.
func acmeFiles(ns namespaceRecord, zones []string, rec serviceRecord, ca caRecord) (map[string]string, error) {
	config, err := acmeConfig(acmeAddress(ns), zones)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(rec.Secret)
	if err != nil {
		return nil, fail(protocol.CodeInternal, "the record holds no valid key for the ACME service's CA")
	}
	return map[string]string{
		"ca.json":    config,
		acmeRootFile: certificatePEM(ca.Root),
		"ca.pem":     certificatePEM(rec.CACertificate) + certificatePEM(ca.Intermediate),
		"ca-key.pem": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})),
	}, nil
}

// acmeRecord is the record of a namespace's ACME service, made when it is missing, with a CA that is the engine's own
// CA's and not near its end: the CA keeps its key, and gets a new certificate when it needs one.
func (e *Engine) acmeRecord(ctx context.Context, ns namespaceRecord, ca caRecord) (serviceRecord, error) {
	rec, found, err := e.store.service(ctx, ns.Name, protocol.ServiceACME)
	if err != nil {
		return serviceRecord{}, err
	}
	var key *ecdsa.PrivateKey
	if found {
		pkcs8, err := base64.StdEncoding.DecodeString(rec.Secret)
		if err != nil {
			return serviceRecord{}, fail(protocol.CodeInternal, "the record holds no valid key for the ACME service's CA")
		}
		if key, err = parseKey(pkcs8); err != nil {
			return serviceRecord{}, err
		}
		held, err := rootca.CheckACME(rec.CACertificate, ca.Intermediate, &key.PublicKey, e.uid, ns.Name)
		if err == nil && held.NotAfter.After(e.now().Add(acmeCARenewal)) {
			return rec, nil
		}
	} else {
		// A removal cut off leaves the DNS service with the ACME service's port.
		if err := e.dnsUp(ctx, ns, false); err != nil {
			return serviceRecord{}, err
		}
		if err := e.services.Free(acmeAddress(ns)); err != nil {
			return serviceRecord{}, err
		}
		made, pkcs8, err := newKey()
		if err != nil {
			return serviceRecord{}, err
		}
		key = made
		rec = serviceRecord{Namespace: ns.Name, Kind: protocol.ServiceACME, Secret: base64.StdEncoding.EncodeToString(pkcs8)}
	}
	engineKey, err := parseKey(ca.Key)
	if err != nil {
		return serviceRecord{}, err
	}
	if rec.CACertificate, err = rootca.IssueACME(ca.Intermediate, engineKey, e.uid, ns.Name, &key.PublicKey, e.now()); err != nil {
		return serviceRecord{}, err
	}
	return rec, e.store.inTx(ctx, func(tx storeTx) error {
		if found {
			return tx.setACMECA(ctx, ns.Name, rec.CACertificate)
		}
		return tx.insertService(ctx, rec)
	})
}

// acmeStart starts or restarts a namespace's ACME service, its DNS service first, whose network it joins. A running
// service whose files change is started again.
func (e *Engine) acmeStart(ctx context.Context, ns namespaceRecord, restart bool) error {
	present, err := e.services.Containers.Present(ctx, ACMEImage)
	if err != nil {
		return err
	}
	if !present {
		return imageMissing(protocol.ServiceACME, ns.Name)
	}
	ca, err := e.workingCA(ctx)
	if err != nil {
		return err
	}
	rec, err := e.acmeRecord(ctx, ns, ca)
	if err != nil {
		return err
	}
	if err := e.dnsUp(ctx, ns, false); err != nil {
		return err
	}
	dns, err := e.recordedService(ctx, ns.Name, protocol.ServiceDNS)
	if err != nil {
		return err
	}
	files, err := acmeFiles(ns, dns.Zones, rec, ca)
	if err != nil {
		return err
	}
	unit, folder := serviceUnit(ns.Name, protocol.ServiceACME), e.services.folder(ns.Name, protocol.ServiceACME)
	etc := filepath.Join(folder, "etc")
	if !holdsFiles(etc, files) {
		if err := e.services.Containers.Stop(ctx, unit); err != nil {
			return err
		}
		for _, dir := range []string{etc, filepath.Join(folder, "data")} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
		}
		if err := writeFiles(etc, files); err != nil {
			return err
		}
	}
	server := ACMEServer{At: acmeAddress(ns), Root: ca.Root}
	_, err = e.unitUp(ctx, unit, acmeContainer(folder, ns), nil, restart,
		func(ctx context.Context) error { return e.services.ACME.Ready(ctx, server) })
	return err
}

// zonesToACME starts a namespace's running ACME service again with the zones the record holds now; a stopped one reads
// them as it starts. Its failure says that the change of the zones was made, and how to finish.
func (e *Engine) zonesToACME(ctx context.Context, ns namespaceRecord, made string) error {
	state, err := e.serviceState(ctx, serviceUnit(ns.Name, protocol.ServiceACME))
	if err == nil && (state == protocol.ServiceRunning || state == protocol.ServiceStarting) {
		err = e.serviceUp(ctx, ns, protocol.ServiceACME, false)
	}
	if err == nil {
		return nil
	}
	code := errorCode(err)
	if code == "" {
		code = protocol.CodeInternal
	}
	return fail(code, "%s, but namespace %s's ACME service did not start again with its zones as they are now: %v. To finish, run autark8s-dev service start acme --namespace %s",
		made, ns.Name, err, ns.Name)
}

// holdsFiles says whether a folder holds each file as it is given.
func holdsFiles(dir string, files map[string]string) bool {
	for name, text := range files {
		if held, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(held) != text {
			return false
		}
	}
	return true
}

// certificate answers a certificate for names in a zone of a namespace, with its chain, for a service the engine runs
// there: the one the record holds for the service while it covers the names, chains to the user's root and has
// certificateRenewal left, and otherwise a new one from the namespace's ACME service, which it starts when it is
// stopped. A service's start calls it, with the engine's lock held.
func (e *Engine) certificate(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, names []string) (certificateRecord, error) {
	now := e.now()
	dns, err := e.recordedService(ctx, ns.Name, protocol.ServiceDNS)
	if err != nil {
		return certificateRecord{}, err
	}
	zone, err := zoneOf(dns.Zones, names)
	if err != nil {
		return certificateRecord{}, err
	}
	ca, err := e.workingCA(ctx)
	if err != nil {
		return certificateRecord{}, err
	}
	held, found, err := e.store.certificate(ctx, ns.Name, kind)
	if err != nil {
		return certificateRecord{}, err
	}
	if found && checkCertificate(held, ca.Root, names, now.Add(certificateRenewal)) == nil {
		return held, nil
	}
	if _, err := e.recordedService(ctx, ns.Name, protocol.ServiceACME); err != nil {
		return certificateRecord{}, err
	}
	if err := e.serviceUp(ctx, ns, protocol.ServiceACME, false); err != nil {
		return certificateRecord{}, err
	}
	key, pkcs8, err := newKey()
	if err != nil {
		return certificateRecord{}, err
	}
	chain, err := e.services.ACME.Obtain(ctx, ACMEServer{At: acmeAddress(ns), Root: ca.Root}, ACMEOrder{Names: names, Key: key,
		Zone: dnsZone{At: dnsAddress(ns), Name: zone, KeyName: ns.Name, Secret: dns.Secret}})
	if err != nil {
		return certificateRecord{}, err
	}
	made := certificateRecord{Key: pkcs8, Chain: chain}
	if err := checkCertificate(made, ca.Root, names, now); err != nil {
		return certificateRecord{}, fail(protocol.CodeInternal, "the ACME service of namespace %s answered a certificate that does not hold: %v", ns.Name, err)
	}
	return made, e.store.inTx(ctx, func(tx storeTx) error { return tx.putCertificate(ctx, ns.Name, kind, made) })
}

// zoneOf is the closest of a namespace's zones that holds every name; a name may be a wildcard.
func zoneOf(zones, names []string) (string, error) {
	closest := ""
	for _, zone := range zones {
		if len(names) > 0 && len(zone) > len(closest) && !slices.ContainsFunc(names, func(name string) bool {
			host := strings.TrimPrefix(name, "*.")
			return checkZone(host) != nil || host != zone && !strings.HasSuffix(host, "."+zone)
		}) {
			closest = zone
		}
	}
	if closest != "" {
		return closest, nil
	}
	return "", fail(protocol.CodeInvalid, "no zone of the namespace holds %s: a certificate is for names in one of its zones (%s)",
		strings.Join(names, ", "), strings.Join(zones, ", "))
}

// checkCertificate says what keeps a certificate from serving exactly the names, under the root, at a time.
func checkCertificate(rec certificateRecord, rootDER []byte, names []string, at time.Time) error {
	key, err := parseKey(rec.Key)
	if err != nil {
		return err
	}
	chain, err := x509.ParseCertificates(rec.Chain)
	if err != nil {
		return err
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return err
	}
	if len(chain) == 0 || !key.PublicKey.Equal(chain[0].PublicKey) {
		return fmt.Errorf("it is not for its key")
	}
	if got := chain[0]; !slices.Equal(slices.Sorted(slices.Values(got.DNSNames)), slices.Sorted(slices.Values(names))) {
		return fmt.Errorf("it is for %s", strings.Join(got.DNSNames, ", "))
	}
	roots, below := x509.NewCertPool(), x509.NewCertPool()
	roots.AddCert(root)
	for _, ca := range chain[1:] {
		below.AddCert(ca)
	}
	_, err = chain[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: below, CurrentTime: at})
	return err
}
