// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// s3ReadyLimit bounds the wait for a started S3 service to take the namespace's key pair, and s3RequestLimit one
// request of the engine's to it.
const (
	s3ReadyLimit   = 15 * time.Second
	s3RequestLimit = 20 * time.Second
)

// s3Region is the region the engine signs for. RustFS takes a signature for any.
const s3Region = "us-east-1"

// maxS3Answer bounds an answer of an S3 service the engine reads.
const maxS3Answer = 8 << 20

// S3Server is an S3 service as the engine reaches it: its address, its name, the root its certificate chains to, and
// the namespace's key pair.
type S3Server struct {
	At   netip.AddrPort
	Name string
	// Root is the root's certificate in DER.
	Root       []byte
	ID, Secret string
}

// S3Client sends an S3 service the few requests the engine needs, signed with the namespace's key pair.
type S3Client struct {
	// Dial connects to a service's address.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// s3Error is a failure an S3 service answered.
type s3Error struct {
	Status  int    `xml:"-"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func (e *s3Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("the S3 service answered %d", e.Status)
	}
	return e.Code + ": " + e.Message
}

// refusedWith says whether an S3 service failed a request with a code of S3's.
func refusedWith(err error, code string) bool {
	var answer *s3Error
	return errors.As(err, &answer) && answer.Code == code
}

// Ready waits until the service takes the key pair, and fails when it does not in time.
func (c S3Client) Ready(ctx context.Context, server S3Server) error {
	ctx, cancel := context.WithTimeout(ctx, s3ReadyLimit)
	defer cancel()
	var last error
	for {
		_, err := c.names(ctx, server)
		if err == nil {
			return nil
		}
		if last == nil || ctx.Err() == nil {
			last = err
		}
		select {
		case <-ctx.Done():
			return fail(protocol.CodeInternal, "the S3 service did not take the namespace's key pair on %s within %s: %v", server.At, s3ReadyLimit, last)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Buckets lists the service's buckets, by name, each with its versioning and object lock.
func (c S3Client) Buckets(ctx context.Context, server S3Server) ([]protocol.Bucket, error) {
	names, err := c.names(ctx, server)
	if err != nil {
		return nil, err
	}
	out := []protocol.Bucket{}
	for _, name := range names {
		b := protocol.Bucket{Name: name, Versioning: protocol.VersioningOff}
		var versioning struct{ Status string }
		if err := c.send(ctx, server, http.MethodGet, name, "versioning", nil, nil, &versioning); err != nil {
			return nil, err
		}
		switch versioning.Status {
		case "Enabled":
			b.Versioning = protocol.VersioningOn
		case "Suspended":
			b.Versioning = protocol.VersioningSuspended
		}
		var lock struct{ ObjectLockEnabled string }
		err := c.send(ctx, server, http.MethodGet, name, "object-lock", nil, nil, &lock)
		if err != nil && !refusedWith(err, "ObjectLockConfigurationNotFoundError") {
			return nil, err
		}
		b.ObjectLock = lock.ObjectLockEnabled == "Enabled"
		out = append(out, b)
	}
	return out, nil
}

// names lists the names of the service's buckets.
func (c S3Client) names(ctx context.Context, server S3Server) ([]string, error) {
	var list struct {
		Names []string `xml:"Buckets>Bucket>Name"`
	}
	err := c.send(ctx, server, http.MethodGet, "", "", nil, nil, &list)
	slices.Sort(list.Names)
	return list.Names, err
}

// MakeBucket makes a bucket, with object lock or without.
func (c S3Client) MakeBucket(ctx context.Context, server S3Server, name string, objectLock bool) error {
	headers := map[string]string{}
	if objectLock {
		headers["x-amz-bucket-object-lock-enabled"] = "true"
	}
	return c.send(ctx, server, http.MethodPut, name, "", headers, nil, nil)
}

// SetVersioning turns a bucket's versioning on, or suspends it.
func (c S3Client) SetVersioning(ctx context.Context, server S3Server, name string, on bool) error {
	status := "Suspended"
	if on {
		status = "Enabled"
	}
	body := `<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>` + status + `</Status></VersioningConfiguration>`
	return c.send(ctx, server, http.MethodPut, name, "versioning", nil, []byte(body), nil)
}

// RemoveBucket removes a bucket, which S3 does only to an empty one.
func (c S3Client) RemoveBucket(ctx context.Context, server S3Server, name string) error {
	return c.send(ctx, server, http.MethodDelete, name, "", nil, nil, nil)
}

// send sends one signed request, to the service or to a bucket by its name in the Host header, and reads its answer
// into into. By name, since RustFS answers some paths itself, such as /health.
func (c S3Client) send(ctx context.Context, server S3Server, method, bucket, query string, headers map[string]string, body []byte, into any) error {
	ctx, cancel := context.WithTimeout(ctx, s3RequestLimit)
	defer cancel()
	root, err := x509.ParseCertificate(server.Root)
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	port := strconv.Itoa(int(server.At.Port()))
	target := url.URL{Scheme: "https", Host: net.JoinHostPort(server.Name, port), Path: "/"}
	if query != "" {
		target.RawQuery = query + "="
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	if bucket != "" {
		request.Host = bucket + "." + target.Host
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	signS3(request, body, server.ID, server.Secret, time.Now())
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
	text, err := io.ReadAll(io.LimitReader(answer.Body, maxS3Answer))
	if err != nil {
		return err
	}
	if answer.StatusCode/100 != 2 {
		failure := &s3Error{Status: answer.StatusCode}
		_ = xml.Unmarshal(text, failure)
		return failure
	}
	if into == nil {
		return nil
	}
	return xml.Unmarshal(text, into)
}

// signS3 signs a request whose path is / with AWS's Signature Version 4, over its body, host and x-amz- headers.
func signS3(request *http.Request, body []byte, id, secret string, now time.Time) {
	sum := func(data []byte) string {
		digest := sha256.Sum256(data)
		return hex.EncodeToString(digest[:])
	}
	mac := func(key []byte, data string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(data))
		return h.Sum(nil)
	}
	at := now.UTC().Format("20060102T150405Z")
	day := at[:8]
	request.Header.Set("x-amz-date", at)
	request.Header.Set("x-amz-content-sha256", sum(body))
	signed := map[string]string{"host": request.Host}
	for name := range request.Header {
		if lower := strings.ToLower(name); strings.HasPrefix(lower, "x-amz-") {
			signed[lower] = request.Header.Get(name)
		}
	}
	var names []string
	for name := range signed {
		names = append(names, name)
	}
	slices.Sort(names)
	var headers strings.Builder
	for _, name := range names {
		headers.WriteString(name + ":" + signed[name] + "\n")
	}
	list := strings.Join(names, ";")
	canonical := strings.Join([]string{request.Method, "/", request.URL.Query().Encode(), headers.String(), list, sum(body)}, "\n")
	scope := strings.Join([]string{day, s3Region, "s3", "aws4_request"}, "/")
	key := []byte("AWS4" + secret)
	for part := range strings.SplitSeq(scope, "/") {
		key = mac(key, part)
	}
	signature := mac(key, strings.Join([]string{"AWS4-HMAC-SHA256", at, scope, sum([]byte(canonical))}, "\n"))
	request.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s,SignedHeaders=%s,Signature=%s", id, scope, list, hex.EncodeToString(signature)))
}
