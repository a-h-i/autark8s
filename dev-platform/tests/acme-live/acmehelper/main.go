// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command acmehelper is the ACME service's live proof's ACME client, TLS server and prober. It trusts what the system
// trusts, and is told of no CA. With ACME_AT set, it reaches every name at that address and port, as a client does while
// the workstation does not resolve the namespace's names. Every key it makes is a throwaway, and none is printed. Usage:
//
//	acmehelper issue <directory> <server> <zone> <key file> <out> <name...>   get a certificate, proving each name with nsupdate; write <out>.pem and <out>.key
//	acmehelper unproven <directory> <name...>                                 ask for a certificate and write no record; fail when one is issued
//	acmehelper refused <directory> <server> <zone> <key file> <name...>       prove each name, and fail unless the service then refuses the certificate; email:<address>, uri:<uri> and ip:<address> are in the request alone, not in the order
//	acmehelper declined <directory> <name>                                    fail unless the service refuses the order for a name
//	acmehelper takeover <directory> <seconds> <name> <address...>             answer on each address as another user would, and ask for a certificate over and over; fail when one is issued, a challenge is looked up there, or no query came at all
//	acmehelper enter <pid>                                                    open the network of a process, as entering it takes
//	acmehelper register <directory> <account>                                 make an account, and write its key to <account>
//	acmehelper known <directory> <account>                                    fail unless the service knows the account whose key <account> holds
//	acmehelper closed <address> [<seconds>]                                   try every other way in, over and over for the seconds; fail when one is open
//	acmehelper serve <certificate> <key> <port>                               serve a certificate on 127.0.0.1; write the port to <port>
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
)

func main() {
	log.SetFlags(0)
	http.DefaultTransport.(*http.Transport).DialContext = dial
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	args := os.Args[1:]
	var err error
	switch {
	case len(args) >= 7 && args[0] == "issue":
		err = issue(ctx, args[1], records{server: args[2], zone: args[3], key: args[4]}, args[5], args[6:])
	case len(args) >= 3 && args[0] == "unproven":
		err = unproven(ctx, args[1], args[2:])
	case len(args) >= 6 && args[0] == "refused":
		err = refused(ctx, args[1], records{server: args[2], zone: args[3], key: args[4]}, args[5:])
	case len(args) == 3 && args[0] == "declined":
		err = declined(ctx, args[1], args[2])
	case len(args) >= 5 && args[0] == "takeover":
		var seconds int
		if seconds, err = strconv.Atoi(args[2]); err == nil {
			err = takeover(ctx, args[1], time.Duration(seconds)*time.Second, args[3], args[4:])
		}
	case len(args) == 2 && args[0] == "enter":
		err = enter(args[1])
	case len(args) == 3 && args[0] == "register":
		err = register(ctx, args[1], args[2])
	case len(args) == 3 && args[0] == "known":
		err = known(ctx, args[1], args[2])
	case (len(args) == 2 || len(args) == 3) && args[0] == "closed":
		seconds, _ := strconv.Atoi(strings.Join(args[2:], ""))
		err = closed(ctx, args[1], time.Duration(seconds)*time.Second)
	case len(args) == 4 && args[0] == "serve":
		err = serve(args[1], args[2], args[3])
	default:
		err = errors.New("usage: see the head of dev-platform/tests/acme-live/acmehelper/main.go")
	}
	if err != nil {
		log.Fatalf("acmehelper: %v", err)
	}
}

// dial connects to ACME_AT in place of any other address when it is set.
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	if at := os.Getenv("ACME_AT"); at != "" {
		address = at
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
}

func newKey() *ecdsa.PrivateKey {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatal(err)
	}
	return key
}

func writeKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
}

// records writes TXT records to a zone with nsupdate, over TCP, whose port no other user can share.
type records struct{ server, zone, key string }

func (r records) update(ctx context.Context, change string) error {
	host, port, err := net.SplitHostPort(r.server)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "nsupdate", "-v", "-k", r.key)
	cmd.Stdin = strings.NewReader(fmt.Sprintf("server %s %s\nzone %s\nupdate %s\nsend\n", host, port, r.zone, change))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nsupdate: %v: %s", err, out)
	}
	return nil
}

// account makes an account with a new key.
func account(ctx context.Context, directory string) (*acme.Client, *ecdsa.PrivateKey, error) {
	key := newKey()
	client := &acme.Client{DirectoryURL: directory, Key: key}
	_, err := client.Register(ctx, &acme.Account{}, acme.AcceptTOS)
	return client, key, err
}

func register(ctx context.Context, directory, path string) error {
	_, key, err := account(ctx, directory)
	if err != nil {
		return err
	}
	return writeKey(path, key)
}

func known(ctx context.Context, directory, path string) error {
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(text)
	if block == nil {
		return fmt.Errorf("%s holds no key", path)
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	got, err := (&acme.Client{DirectoryURL: directory, Key: key.(*ecdsa.PrivateKey)}).GetReg(ctx, "")
	if err != nil {
		return err
	}
	fmt.Printf("the account %s is %s\n", got.URI, got.Status)
	return nil
}

// identifiers are an order's: an address is asked for as one.
func identifiers(names []string) []acme.AuthzID {
	var ids []acme.AuthzID
	for _, name := range names {
		if _, _, extra := extraName(name); extra {
			continue
		}
		if net.ParseIP(name) != nil {
			ids = append(ids, acme.IPIDs(name)...)
		} else {
			ids = append(ids, acme.DomainIDs(name)...)
		}
	}
	return ids
}

// extraName is the kind and value of a name that is in the request alone.
func extraName(name string) (kind, value string, ok bool) {
	kind, value, ok = strings.Cut(name, ":")
	return kind, value, ok && slices.Contains([]string{"email", "uri", "ip"}, kind)
}

func request(names []string, key *ecdsa.PrivateKey) ([]byte, error) {
	template := &x509.CertificateRequest{Subject: pkix.Name{}}
	for _, name := range names {
		if kind, value, ok := extraName(name); ok {
			switch kind {
			case "email":
				template.EmailAddresses = append(template.EmailAddresses, value)
			case "ip":
				template.IPAddresses = append(template.IPAddresses, net.ParseIP(value))
			default:
				uri, err := url.Parse(value)
				if err != nil {
					return nil, err
				}
				template.URIs = append(template.URIs, uri)
			}
		} else if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, name)
		}
	}
	return x509.CreateCertificateRequest(rand.Reader, template, key)
}

// order asks for a certificate. With no records it answers each challenge the service offers, of any type, and writes
// nothing.
func order(ctx context.Context, directory string, zone *records, names []string) ([][]byte, *ecdsa.PrivateKey, error) {
	client, _, err := account(ctx, directory)
	if err != nil {
		return nil, nil, fmt.Errorf("no account: %w", err)
	}
	placed, err := client.AuthorizeOrder(ctx, identifiers(names))
	if err != nil {
		return nil, nil, fmt.Errorf("the order: %w", err)
	}
	key := newKey()
	csr, err := request(names, key)
	if err != nil {
		return nil, nil, err
	}
	if zone == nil {
		if der, _, err := client.CreateOrderCert(ctx, placed.FinalizeURL, csr, true); err == nil {
			return der, key, nil
		} else {
			fmt.Println("finalized before any challenge:", err)
		}
	}
	for _, at := range placed.AuthzURLs {
		authorization, err := client.GetAuthorization(ctx, at)
		if err != nil {
			return nil, nil, err
		}
		var types []string
		for _, challenge := range authorization.Challenges {
			types = append(types, challenge.Type)
		}
		fmt.Printf("%s: challenges offered: %v\n", authorization.Identifier.Value, types)
		if zone != nil && !slices.Equal(types, []string{"dns-01"}) {
			return nil, nil, fmt.Errorf("challenges other than dns-01 are offered: %v", types)
		}
		if len(types) == 0 {
			return nil, nil, fmt.Errorf("no challenge is offered for %s", authorization.Identifier.Value)
		}
		if err := answer(ctx, client, authorization, at, zone); err != nil {
			return nil, nil, err
		}
	}
	if placed, err = client.WaitOrder(ctx, placed.URI); err != nil {
		return nil, nil, err
	}
	der, _, err := client.CreateOrderCert(ctx, placed.FinalizeURL, csr, true)
	if err != nil {
		err = provenError{err}
	}
	return der, key, err
}

// provenError is why an order whose every challenge is valid got no certificate.
type provenError struct{ error }

func answer(ctx context.Context, client *acme.Client, authorization *acme.Authorization, url string, zone *records) error {
	for _, challenge := range authorization.Challenges {
		if zone != nil {
			value, err := client.DNS01ChallengeRecord(challenge.Token)
			if err != nil {
				return err
			}
			record := "_acme-challenge." + strings.TrimSuffix(authorization.Identifier.Value, ".") + "."
			if err := zone.update(ctx, fmt.Sprintf("add %s 60 TXT %q", record, value)); err != nil {
				return err
			}
			defer func() { _ = zone.update(context.WithoutCancel(ctx), fmt.Sprintf("delete %s TXT", record)) }()
		}
		if _, err := client.Accept(ctx, challenge); err != nil {
			return err
		}
	}
	_, err := client.WaitAuthorization(ctx, url)
	return err
}

func issue(ctx context.Context, directory string, zone records, out string, names []string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	chain, key, err := order(ctx, directory, &zone, names)
	if err != nil {
		return err
	}
	var text bytes.Buffer
	for _, der := range chain {
		_ = pem.Encode(&text, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	fmt.Printf("issued with %d certificates in its chain\n", len(chain))
	return errors.Join(os.WriteFile(out+".pem", text.Bytes(), 0o644), writeKey(out+".key", key))
}

func refused(ctx context.Context, directory string, zone records, names []string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, _, err := order(ctx, directory, &zone, names)
	var proven provenError
	if err == nil {
		return fmt.Errorf("a certificate was issued for %v", names)
	}
	if !errors.As(err, &proven) {
		return fmt.Errorf("the names were not proven, so their refusal shows nothing: %w", err)
	}
	fmt.Printf("every challenge is valid, and the certificate is refused: %v\n", err)
	return nil
}

// declined asks for an order the service must not take.
func declined(ctx context.Context, directory, name string) error {
	client, _, err := account(ctx, directory)
	if err != nil {
		return fmt.Errorf("no account: %w", err)
	}
	if _, err := client.AuthorizeOrder(ctx, identifiers([]string{name})); err == nil {
		return fmt.Errorf("the service took an order for %s", name)
	}
	fmt.Println("the order is refused")
	return nil
}

func unproven(ctx context.Context, directory string, names []string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	chain, _, err := order(ctx, directory, nil, names)
	if err == nil {
		return fmt.Errorf("%d certificates were issued for %v without a challenge answered", len(chain), names)
	}
	if strings.HasPrefix(err.Error(), "no account") || strings.HasPrefix(err.Error(), "the order") {
		return fmt.Errorf("the service was not asked: %w", err)
	}
	fmt.Println("nothing issued:", err)
	return nil
}

// doors are the ways in step-ca has besides its ACME provisioner; none may answer with success.
var doors = []string{"/admin/provisioners", "/admin/admins", "/admin/policy", "/admin/acme/eab/acme", "/acme/admin/directory", "/acme/acme/eab",
	"/scep/acme", "/1.0/sign", "/sign", "/1.0/renew", "/renew", "/1.0/rekey", "/1.0/ssh/sign", "/ssh/sign", "/1.0/ssh/renew", "/1.0/revoke"}

// closed tries every door, and reads the provisioners, until the time is over, from before the service answers on.
func closed(ctx context.Context, address string, lasting time.Duration) error {
	base := "https://" + address
	// A probe from before the service's CA is trusted must reach it too: what is judged here is what it answers.
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	start := time.Now()
	rounds, refused, first := 0, 0, time.Duration(0)
	for {
		ok, err := round(ctx, client, base)
		if err != nil {
			return err
		}
		if ok {
			if rounds == 0 {
				first = time.Since(start)
			}
			rounds++
		} else {
			refused++
			time.Sleep(10 * time.Millisecond)
		}
		if time.Since(start) >= lasting {
			break
		}
	}
	if rounds == 0 {
		return fmt.Errorf("the service on %s did not answer", address)
	}
	fmt.Printf("%d rounds of %d requests, the first %s after the start, after %d with no answer: nothing but the ACME provisioner is open\n",
		rounds, 2*len(doors)+1, first.Round(time.Millisecond), refused)
	return nil
}

// round tries each door once, and says whether the service answered them all.
func round(ctx context.Context, client *http.Client, base string) (bool, error) {
	for _, path := range doors {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			body := strings.NewReader(`{"ott":"x","csr":"x","provisioner":"admin","password":""}`)
			status, text, err := ask(ctx, client, method, base+path, body)
			if err != nil {
				return false, nil
			}
			if status < 400 {
				return false, fmt.Errorf("%s %s answered %d: %.200s", method, path, status, text)
			}
		}
	}
	status, text, err := ask(ctx, client, http.MethodGet, base+"/provisioners", nil)
	if err != nil {
		return false, nil
	}
	var list struct{ Provisioners []struct{ Type, Name string } }
	if err := json.Unmarshal(text, &list); err != nil || status != http.StatusOK {
		return false, fmt.Errorf("/provisioners answered %d: %.200s", status, text)
	}
	if len(list.Provisioners) != 1 || list.Provisioners[0].Type != "ACME" {
		return false, fmt.Errorf("the provisioners are %+v", list.Provisioners)
	}
	return true, nil
}

func ask(ctx context.Context, client *http.Client, method, url string, body io.Reader) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return 0, nil, err
	}
	answer, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(io.LimitReader(answer.Body, 1<<16))
	return answer.StatusCode, text, err
}

func serve(certificate, key, port string) error {
	pair, err := tls.LoadX509KeyPair(certificate, key)
	if err != nil {
		return err
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		return err
	}
	if err := os.WriteFile(port, fmt.Appendln(nil, listener.Addr().(*net.TCPAddr).Port), 0o644); err != nil {
		return err
	}
	return http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "served") }))
}
