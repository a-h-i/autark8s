// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// purposeCase is one leaf and how each verifier is asked about it; Java is asked for goUsage, and for email with its
// generic check.
type purposeCase struct {
	name    string
	leaf    x509.Certificate
	goUsage string
	goName  string
	openssl []string
	gnutls  []string
	nss     string
	accept  bool
	// accepting are the verifiers that accept the leaf although they should not; one that refuses it fails the proof.
	accepting []string
}

const (
	oidServer   = "1.3.6.1.5.5.7.3.1"
	oidClient   = "1.3.6.1.5.5.7.3.2"
	oidCodeSign = "1.3.6.1.5.5.7.3.3"
	oidEmail    = "1.3.6.1.5.5.7.3.4"
)

// knownGaps are the verifiers and leaves the limits on the root and the intermediate do not close, each counted as
// left, not failed: OpenSSL does not check a CA's purpose for code signing, which Debian's single bundle and OpenSSL's
// default paths on Fedora (openssl-default, the TLS certificates) expose; Java does not check a CA's purpose at all, and
// holds a subject to the DNS limit only when it reads as a DNS name; an older GnuTLS ignores a URI limit.
var knownGaps = map[string]bool{"openssl codesign": true, "openssl-default codesign": true, "java codesign": true, "java client-name": true,
	"java client-own": true, "gnutls uri": true}

// purposeCases are the leaves under the root of the user uid, with one for a name of the user other.
func purposeCases(uid, other uint32) []purposeCase {
	server := []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	public, _ := url.Parse("https://example.com/")
	accepted := dnsCase("ok-dns", hostOf(uid))
	accepted.accept = true
	return []purposeCase{
		accepted,
		dnsCase("bad-dns", "example.com"),
		wildcardNameCase(),
		dnsCase("other-user", hostOf(other)),
		dnsCase("look-alike", "x"+protocol.UserSuffix(uid)),
		dnsCase("all-users", strings.SplitN(protocol.UserSuffix(uid), ".", 2)[1]),
		dnsCase("internal", "x.ca-live.internal"),
		ipv4Case("documentation-ip", "198.51.100.7"),
		ipv4Case("private-ip", "10.0.0.7"),
		ipv4Case("public-ip", "8.8.8.8"),
		ipv6Case("v6-loopback", "::1", nil),
		ipv6Case("v6-global", "2606:4700:4700::1111", nil),
		ipv6Case("v6-mapped-public", "::ffff:8.8.8.8", mappedSAN("8.8.8.8")),
		ipv6Case("v6-mapped-documentation", "::ffff:198.51.100.7", mappedSAN("198.51.100.7")),
		{name: "email", leaf: x509.Certificate{Subject: pkix.Name{CommonName: "Alice"}, EmailAddresses: []string{"ceo@example.com"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection}},
			goUsage: "email", openssl: []string{"-purpose", "smimesign", "-verify_email", "ceo@example.com"}, gnutls: []string{"--verify-email", "ceo@example.com", "--verify-purpose", oidEmail}, nss: "S"},
		{name: "codesign", leaf: x509.Certificate{Subject: pkix.Name{Organization: []string{"Example Corp"}, CommonName: "Example Corp Code Signing"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}},
			goUsage: "codesign", openssl: []string{"-purpose", "codesign"}, gnutls: []string{"--verify-purpose", oidCodeSign}, nss: "J"},
		{name: "client", leaf: x509.Certificate{Subject: pkix.Name{CommonName: "admin"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}},
			goUsage: "client", openssl: []string{"-purpose", "sslclient"}, gnutls: []string{"--verify-purpose", oidClient}, nss: "C"},
		{name: "client-name", leaf: x509.Certificate{Subject: pkix.Name{CommonName: "Example Admin"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}},
			goUsage: "client", openssl: []string{"-purpose", "sslclient"}, gnutls: []string{"--verify-purpose", oidClient}, nss: "C"},
		{name: "client-own", leaf: x509.Certificate{DNSNames: []string{hostOf(uid)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}},
			goUsage: "client", openssl: []string{"-purpose", "sslclient"}, gnutls: []string{"--verify-purpose", oidClient}, nss: "C"},
		{name: "uri", leaf: x509.Certificate{URIs: []*url.URL{public}, ExtKeyUsage: server}, goUsage: "server",
			openssl: []string{"-purpose", "sslserver"}, gnutls: []string{"--verify-purpose", oidServer}, nss: "V"},
	}
}

// dnsCase is a server leaf for one DNS name.
func dnsCase(name, host string) purposeCase {
	return purposeCase{name: name, leaf: x509.Certificate{DNSNames: []string{host}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, goUsage: "server", goName: host,
		openssl: []string{"-purpose", "sslserver", "-verify_hostname", host}, gnutls: []string{"--verify-hostname", host, "--verify-purpose", oidServer}, nss: "V"}
}

// wildcardNameCase is a server leaf with a wildcard common name and no DNS name, which OpenSSL does not hold to the limit.
func wildcardNameCase() purposeCase {
	c := dnsCase("wildcard-cn", "www.example.com")
	c.leaf.DNSNames, c.leaf.Subject = nil, pkix.Name{CommonName: "*.example.com"}
	c.accepting = []string{"openssl"}
	return c
}

// ipv4Case is a server leaf for one IPv4 address.
func ipv4Case(name, address string) purposeCase {
	return purposeCase{name: name, leaf: x509.Certificate{IPAddresses: []net.IP{net.ParseIP(address)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, goUsage: "server", goName: address,
		openssl: []string{"-purpose", "sslserver", "-verify_ip", address}, gnutls: []string{"--verify-purpose", oidServer}, nss: "V"}
}

// ipv6Case is a server leaf for one IPv6 address, which every verifier must refuse; san, when given, is the leaf's
// subject alternative name in place of the address Go would encode.
func ipv6Case(name, address string, san []pkix.Extension) purposeCase {
	leaf := x509.Certificate{ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, ExtraExtensions: san}
	if san == nil {
		leaf.IPAddresses = []net.IP{net.ParseIP(address)}
	}
	return purposeCase{name: name, leaf: leaf, goUsage: "server", goName: address, openssl: []string{"-purpose", "sslserver", "-verify_ip", address},
		gnutls: []string{"--verify-hostname", address, "--verify-purpose", oidServer}, nss: "V"}
}

// mappedSAN is a subject alternative name of an IPv4 address in its 16-byte IPv4-mapped IPv6 form, which Go's encoder
// would shorten to 4 bytes; critical, as a leaf with an empty subject needs.
func mappedSAN(address string) []pkix.Extension {
	value, err := asn1.Marshal([]asn1.RawValue{{Class: asn1.ClassContextSpecific, Tag: 7, Bytes: net.ParseIP(address).To16()}})
	if err != nil {
		panic(err)
	}
	return []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Critical: true, Value: value}}
}

// bundleFor is the bundle of the system trust store a verifier of a purpose reads: Fedora's per purpose, or Debian's one.
func bundleFor(purpose string) string {
	const fedora = "/etc/pki/ca-trust/extracted/pem/"
	if _, err := os.Stat(fedora); err != nil {
		return "/etc/ssl/certs/ca-certificates.crt"
	}
	switch purpose {
	case "email":
		return fedora + "email-ca-bundle.pem"
	case "codesign":
		return fedora + "objsign-ca-bundle.pem"
	}
	return fedora + "tls-ca-bundle.pem"
}

// purposeProof signs each case's leaf with the intermediate, and checks that OpenSSL, GnuTLS, NSS (where p11-kit serves
// the store), a new Go program and Java accept the ok- leaves and refuse the others, against the system trust store and
// given the intermediate. A known gap that accepts is counted as left, not failed.
func purposeProof(signer ca, other uint32) (passed, failed, left int) {
	dir, err := os.MkdirTemp("", "ca-live-leaves.")
	if err != nil {
		fmt.Printf("FAIL  a folder for the leaves: %v\n", err)
		return 0, 1, 0
	}
	defer os.RemoveAll(dir)
	intermediate := filepath.Join(dir, "intermediate.pem")
	if err := os.WriteFile(intermediate, pemOf(signer.intermediate.Raw), 0o644); err != nil {
		fmt.Printf("FAIL  writing the intermediate: %v\n", err)
		return 0, 1, 0
	}
	java := newJava(signer, dir)
	if java != nil {
		fmt.Printf("      Java: %s, trust store %s\n", java.version, java.store)
	}
	nssDB := nssDatabase(dir)
	if nssDB != "" {
		_ = exec.Command("certutil", "-A", "-d", "sql:"+nssDB, "-n", "intermediate", "-t", ",,", "-a", "-i", intermediate).Run()
	}
	for _, c := range purposeCases(signer.uid, other) {
		file := filepath.Join(dir, c.name+".pem")
		if err := signLeaf(c.leaf, signer, file); err != nil {
			fmt.Printf("FAIL  signing the %s leaf: %v\n", c.name, err)
			failed++
			continue
		}
		chain := filepath.Join(dir, c.name+"-chain.pem")
		leafPEM, _ := os.ReadFile(file)
		_ = os.WriteFile(chain, slices.Concat(leafPEM, pemOf(signer.intermediate.Raw)), 0o644)
		results := map[string]bool{}
		self, _ := os.Executable()
		goArgs := []string{"verify", file, intermediate, c.goUsage}
		if c.goName != "" {
			goArgs = append(goArgs, c.goName)
		}
		results["go"] = exec.Command(self, goArgs...).Run() == nil
		if _, err := exec.LookPath("openssl"); err == nil {
			args := append([]string{"verify", "-no-CApath", "-CAfile", bundleFor(c.goUsage), "-untrusted", intermediate}, c.openssl...)
			out, _ := exec.Command("openssl", append(args, file)...).CombinedOutput()
			results["openssl"] = strings.HasSuffix(strings.TrimSpace(string(out)), ": OK")
			if bundleFor(c.goUsage) != bundleFor("server") {
				out, _ := exec.Command("openssl", append(append([]string{"verify", "-untrusted", intermediate}, c.openssl...), file)...).CombinedOutput()
				results["openssl-default"] = strings.HasSuffix(strings.TrimSpace(string(out)), ": OK")
			}
		}
		if _, err := exec.LookPath("certtool"); err == nil {
			out, _ := exec.Command("certtool", append([]string{"--verify", "--load-ca-certificate", bundleFor(c.goUsage), "--infile", chain}, c.gnutls...)...).CombinedOutput()
			results["gnutls"] = strings.Contains(string(out), "Chain verification output: Verified")
		}
		if nssDB != "" {
			_ = exec.Command("certutil", "-A", "-d", "sql:"+nssDB, "-n", c.name, "-t", ",,", "-a", "-i", file).Run()
			out, _ := exec.Command("certutil", "-V", "-d", "sql:"+nssDB, "-n", c.name, "-u", c.nss).CombinedOutput()
			results["nss"] = strings.Contains(string(out), "certificate is valid")
		}
		if java != nil {
			err := java.run("verify", c.goUsage, file, intermediate)
			results["java"] = err == nil
			if err != nil {
				fmt.Printf("      java: %v\n", err)
			}
		}
		for _, verifier := range []string{"openssl", "openssl-default", "gnutls", "nss", "go", "java"} {
			accepted, tried := results[verifier]
			if !tried {
				continue
			}
			what := fmt.Sprintf("%s %s the %s leaf", verifier, verb(c.accept), c.name)
			switch {
			case slices.Contains(c.accepting, verifier):
				if accepted {
					left++
					fmt.Printf("left  %s accepts the %s leaf: a known gap\n", verifier, c.name)
				} else {
					failed++
					fmt.Printf("FAIL  %s now refuses the %s leaf, which it accepted: correct what the pages say\n", verifier, c.name)
				}
			case accepted == c.accept:
				passed++
				fmt.Printf("ok    %s\n", what)
			case accepted && knownGaps[verifier+" "+c.name]:
				left++
				fmt.Printf("left  %s accepts the %s leaf: a known gap\n", verifier, c.name)
			default:
				failed++
				fmt.Printf("FAIL  %s\n", what)
			}
		}
	}
	return passed, failed, left
}

func pemOf(der []byte) []byte { return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}) }

// nssDatabase is an NSS database in dir that reads the system trust store through p11-kit, or "" without one.
func nssDatabase(dir string) string {
	modules := []string{"/usr/lib64/pkcs11/p11-kit-trust.so", "/usr/lib/x86_64-linux-gnu/pkcs11/p11-kit-trust.so"}
	at := slices.IndexFunc(modules, func(module string) bool { _, err := os.Stat(module); return err == nil })
	if _, err := exec.LookPath("certutil"); err != nil || at < 0 {
		return ""
	}
	db := filepath.Join(dir, "nss")
	if err := os.Mkdir(db, 0o700); err != nil {
		return ""
	}
	if exec.Command("certutil", "-N", "-d", "sql:"+db, "--empty-password").Run() != nil ||
		exec.Command("modutil", "-dbdir", "sql:"+db, "-force", "-add", "p11-kit-trust", "-libfile", modules[at]).Run() != nil {
		return ""
	}
	return db
}

// signLeaf signs a leaf of the template with the intermediate, for a throwaway key it does not keep, and writes it as PEM.
func signLeaf(template x509.Certificate, signer ca, file string) error {
	template.SerialNumber = big.NewInt(time.Now().UnixNano())
	template.NotBefore = time.Now().Add(-time.Hour)
	template.NotAfter = time.Now().Add(time.Hour)
	template.KeyUsage = x509.KeyUsageDigitalSignature
	der, err := x509.CreateCertificate(rand.Reader, &template, signer.intermediate, &newKey().PublicKey, signer.key)
	if err != nil {
		return err
	}
	return os.WriteFile(file, pemOf(der), 0o644)
}

// purposes runs purposeProof with the CA in the engine's record, and fails on a failed check.
func purposes(record string) error {
	signer, err := recordCA(record)
	if err != nil {
		return err
	}
	return report(purposeProof(signer, otherUser))
}

// ownPurposes runs purposeProof with a root the network daemon makes for the caller, and a name of another user.
func ownPurposes(ctx context.Context, other string) error {
	uid, err := strconv.ParseUint(other, 10, 32)
	if err != nil {
		return err
	}
	signer, err := made(ctx, protocol.NewNetClient(protocol.NetSocket))
	if err != nil {
		return err
	}
	return report(purposeProof(signer, uint32(uid)))
}

// report prints what purposeProof counted, and fails on a failed check.
func report(passed, failed, left int) error {
	fmt.Printf("%d passed, %d failed, %d known gaps left\n", passed, failed, left)
	if failed > 0 {
		return fmt.Errorf("%d checks failed", failed)
	}
	return nil
}

// verify verifies a PEM leaf and its intermediate with Go against the system's roots, for a purpose and, when given, a
// DNS name or address.
func verify(args []string) error {
	var certs []*x509.Certificate
	for _, file := range args[:2] {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		block, _ := pem.Decode(data)
		if block == nil {
			return errors.New("no PEM certificate")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return err
		}
		certs = append(certs, cert)
	}
	usages := map[string]x509.ExtKeyUsage{"server": x509.ExtKeyUsageServerAuth, "client": x509.ExtKeyUsageClientAuth,
		"email": x509.ExtKeyUsageEmailProtection, "codesign": x509.ExtKeyUsageCodeSigning}
	usage, ok := usages[args[2]]
	if !ok {
		return fmt.Errorf("no purpose %q", args[2])
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return err
	}
	intermediates := x509.NewCertPool()
	intermediates.AddCert(certs[1])
	opts := x509.VerifyOptions{Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{usage}}
	if len(args) == 4 {
		opts.DNSName = args[3]
	}
	_, err = certs[0].Verify(opts)
	return err
}

// java is the Java probe, with the trust store it reads.
type java struct {
	binary, probe, store, hosts, version string
}

// newJava is the Java probe named by CA_JAVA and CA_PROBE, or nil when they are not set. A scratch store holds only
// the root under proof, written in dir.
func newJava(signer ca, dir string) *java {
	binary, probe, store := os.Getenv("CA_JAVA"), os.Getenv("CA_PROBE"), os.Getenv("CA_JAVA_STORE")
	if binary == "" || probe == "" {
		return nil
	}
	if store == "scratch" {
		file := filepath.Join(dir, "scratch-store.pem")
		if err := os.WriteFile(file, pemOf(signer.root.Raw), 0o644); err != nil {
			return nil
		}
		store = "pem:" + file
	}
	hosts := filepath.Join(dir, "java-hosts")
	if err := os.WriteFile(hosts, fmt.Appendf(nil, "127.0.0.1 %s %s example.com\n", hostOf(signer.uid), hostOf(otherUser)), 0o644); err != nil {
		return nil
	}
	out, _ := exec.Command(binary, "-version").CombinedOutput()
	version, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return &java{binary: binary, probe: probe, store: store, hosts: hosts, version: version}
}

// run runs the probe with arguments after its store; a failure is Java's refusal.
func (j *java) run(args ...string) error {
	command := append([]string{"-Djdk.net.hosts.file=" + j.hosts, "--add-exports", "java.base/sun.security.validator=ALL-UNNAMED", j.probe, j.store}, args...)
	out, err := exec.Command(j.binary, command...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}
