// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// fakeBucket is a bucket on the fake's disk.
type fakeBucket struct {
	Status string // of its versioning, as S3 names it
	Lock   bool
	Filled bool
}

// fakeRustFS is one running RustFS: it serves the certificate its files held as it started, and takes the key pair they
// held, alone.
type fakeRustFS struct {
	mu         sync.Mutex
	server     *httptest.Server
	domain     string
	id, secret string
	disk       string
}

// fakeS3 is every S3 service's RustFS, by unit.
type fakeS3 struct {
	mu      sync.Mutex
	running map[string]*fakeRustFS
	starts  int
	// points are the addresses the zones' names hold.
	points map[string]netip.Addr
}

func newFakeS3() *fakeS3 {
	return &fakeS3{running: map[string]*fakeRustFS{}, points: map[string]netip.Addr{}}
}

// s3Option is the value of an option of a container's command.
func s3Option(ct Container, name string) string {
	for _, arg := range ct.Command {
		if value, ok := strings.CutPrefix(arg, "--"+name+"="); ok {
			return value
		}
	}
	return ""
}

// hostPath is where a path of a container is on the workstation.
func hostPath(ct Container, path string) string {
	for _, m := range ct.Mounts {
		if rest, ok := strings.CutPrefix(path, m.Path); ok {
			return m.Host + rest
		}
	}
	return path
}

func (s *fakeS3) start(unit string, ct Container) error {
	s.stop(unit)
	folder := hostPath(ct, s3Option(ct, "tls-path"))
	pair, err := tls.LoadX509KeyPair(filepath.Join(folder, "rustfs_cert.pem"), filepath.Join(folder, "rustfs_key.pem"))
	if err != nil {
		return err
	}
	id, idErr := os.ReadFile(hostPath(ct, s3Option(ct, "access-key-file")))
	secret, secretErr := os.ReadFile(hostPath(ct, s3Option(ct, "secret-key-file")))
	if err := errors.Join(idErr, secretErr); err != nil {
		return err
	}
	r := &fakeRustFS{domain: s3Option(ct, "server-domains"), id: string(id), secret: string(secret), disk: filepath.Join(hostPath(ct, "/data"), "buckets.json")}
	r.server = httptest.NewUnstartedServer(r)
	r.server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	r.server.Config.ErrorLog = nil
	r.server.StartTLS()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starts++
	s.running[unit] = r
	return nil
}

func (s *fakeS3) stop(unit string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.running[unit]; r != nil {
		r.server.Close()
		delete(s.running, unit)
	}
}

func (s *fakeS3) stopAll() {
	s.mu.Lock()
	units := make([]string, 0, len(s.running))
	for unit := range s.running {
		units = append(units, unit)
	}
	s.mu.Unlock()
	for _, unit := range units {
		s.stop(unit)
	}
}

// unit is the running RustFS of a unit.
func (s *fakeS3) unit(unit string) *fakeRustFS {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[unit]
}

// point is the address a name holds.
func (s *fakeS3) point(name string) netip.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.points[name]
}

// dialS3 connects to the RustFS an address of the workstation reaches, through the ports its container's network has.
func (c *fakeContainers) dialS3(ctx context.Context, network, address string) (net.Conn, error) {
	at := netip.MustParseAddrPort(address)
	c.mu.Lock()
	var to string
	for unit, u := range c.units {
		if r := c.s3.unit(unit); r != nil && u.container.Network != nil && slices.Contains(u.container.Network.TCP, at) {
			to = r.server.Listener.Addr().String()
		}
	}
	c.mu.Unlock()
	if to == "" {
		return nil, fmt.Errorf("connection refused: %s", address)
	}
	return (&net.Dialer{}).DialContext(ctx, network, to)
}

// point has a zone's names hold an address, as BIND does for an update signed with the zone's key.
func (c *fakeContainers) point(_ context.Context, zone dnsZone, names []string, to netip.Addr) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	unit, ok := c.answering[zone.At]
	if !ok {
		return &protocol.Error{Code: protocol.CodeInternal, Message: "no DNS service answers the update"}
	}
	conf := c.units[unit].container.Mounts[0].Host
	if key, err := os.ReadFile(filepath.Join(conf, "key.conf")); err != nil || !slices.Contains(quoted(string(key)), zone.Secret) {
		return fmt.Errorf("the update's key is not the DNS service's")
	}
	c.s3.mu.Lock()
	defer c.s3.mu.Unlock()
	for _, name := range names {
		delete(c.s3.points, name)
		if to.IsValid() {
			c.s3.points[name] = to
		}
	}
	return nil
}

// buckets reads the disk, and change changes a bucket on it.
func (r *fakeRustFS) buckets() map[string]*fakeBucket {
	held := map[string]*fakeBucket{}
	if text, err := os.ReadFile(r.disk); err == nil {
		_ = json.Unmarshal(text, &held)
	}
	return held
}

func (r *fakeRustFS) change(t *testing.T, name string, change func(*fakeBucket)) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	held := r.buckets()
	if held[name] == nil {
		held[name] = &fakeBucket{}
	}
	change(held[name])
	if err := r.keep(held); err != nil {
		t.Fatal(err)
	}
}

func (r *fakeRustFS) keep(held map[string]*fakeBucket) error {
	text, err := json.Marshal(held)
	if err != nil {
		return err
	}
	return os.WriteFile(r.disk, text, 0o600)
}

func (r *fakeRustFS) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	refuse := func(status int, code, message string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?><Error><Code>%s</Code><Message>%s</Message></Error>", code, message)
	}
	body, _ := io.ReadAll(request.Body)
	again := request.Clone(request.Context())
	at, err := time.Parse("20060102T150405Z", request.Header.Get("x-amz-date"))
	if err != nil {
		refuse(http.StatusForbidden, "AccessDenied", "Access Denied")
		return
	}
	signS3(again, body, r.id, r.secret, at)
	if again.Header.Get("Authorization") != request.Header.Get("Authorization") {
		refuse(http.StatusForbidden, "SignatureDoesNotMatch", "The request signature we calculated does not match the signature you provided.")
		return
	}
	host, _, _ := net.SplitHostPort(request.Host)
	held := r.buckets()
	if host == r.domain {
		fmt.Fprint(w, `<ListAllMyBucketsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Owner><ID>c19</ID></Owner><Buckets>`)
		for name := range held {
			fmt.Fprintf(w, "<Bucket><Name>%s</Name><CreationDate>2026-12-15T14:44:19.188Z</CreationDate></Bucket>", name)
		}
		fmt.Fprint(w, "</Buckets></ListAllMyBucketsResult>")
		return
	}
	name, ok := strings.CutSuffix(host, "."+r.domain)
	if !ok || name == "rustfs" {
		refuse(http.StatusBadRequest, "InvalidBucketName", "The specified bucket is not valid.")
		return
	}
	b := held[name]
	query := request.URL.Query()
	switch {
	case request.Method == http.MethodPut && len(query) == 0:
		if b == nil { // one that exists is answered as made
			b = &fakeBucket{Lock: request.Header.Get("x-amz-bucket-object-lock-enabled") == "true"}
			if b.Lock {
				b.Status = "Enabled"
			}
			held[name] = b
		}
	case b == nil:
		refuse(http.StatusNotFound, "NoSuchBucket", "The specified bucket does not exist")
		return
	case request.Method == http.MethodDelete:
		if b.Filled {
			refuse(http.StatusConflict, "BucketNotEmpty", "The bucket you tried to delete is not empty")
			return
		}
		delete(held, name)
		w.WriteHeader(http.StatusNoContent)
	case request.Method == http.MethodGet && query.Has("versioning"):
		if b.Status != "" {
			fmt.Fprintf(w, "<VersioningConfiguration><Status>%s</Status></VersioningConfiguration>", b.Status)
		} else {
			fmt.Fprint(w, "<VersioningConfiguration></VersioningConfiguration>")
		}
	case request.Method == http.MethodGet && query.Has("object-lock"):
		if !b.Lock {
			refuse(http.StatusNotFound, "ObjectLockConfigurationNotFoundError", "Object Lock configuration does not exist for this bucket")
			return
		}
		fmt.Fprint(w, "<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled></ObjectLockConfiguration>")
	case request.Method == http.MethodPut && query.Has("versioning"):
		suspend := bytes.Contains(body, []byte("<Status>Suspended</Status>"))
		if suspend && b.Lock {
			refuse(http.StatusConflict, "InvalidBucketState", "An Object Lock configuration is present on this bucket, versioning cannot be suspended.")
			return
		}
		b.Status = "Enabled"
		if suspend {
			b.Status = "Suspended"
		}
	default:
		refuse(http.StatusNotImplemented, "NotImplemented", request.Method+" "+request.URL.String())
		return
	}
	if err := r.keep(held); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
	}
}
