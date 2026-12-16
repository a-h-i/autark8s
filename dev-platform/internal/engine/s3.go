// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// S3Image is RustFS 1.0.7, pinned by digest; the digest is of an image index.
const S3Image = "docker.io/rustfs/rustfs@sha256:69bd3c4d8d79b74723bfd68c9fbd9085155d4d4b44a5a136d87502f3075cc68c"

// S3Port is the port the S3 service listens on, on its namespace's first gateway.
const S3Port = 9000

// The S3 service's folders: its certificate and key pair, mounted read-only, and the disk RustFS keeps buckets on.
const (
	s3ConfDir = "/etc/s3"
	s3DataDir = "/data"
)

// The files of the configuration folder; RustFS looks for a certificate and its key under these two names.
const (
	s3CertFile   = "rustfs_cert.pem"
	s3KeyFile    = "rustfs_key.pem"
	s3IDFile     = "access-key"
	s3SecretFile = "secret-key"
)

// s3Address is where a namespace's S3 service listens: its first gateway, on the S3 port.
func s3Address(ns namespaceRecord) netip.AddrPort {
	return netip.AddrPortFrom(ns.Gateways[0].Addr(), S3Port)
}

// s3Label is the label right under a namespace's suffix that names its S3 service.
const s3Label = "s3"

// s3Name is the name of an S3 service under its namespace's suffix; each bucket has a name under it.
func s3Name(suffix string) string { return s3Label + "." + suffix }

// s3Names are the names an S3 service's certificate and records are for.
func s3Names(suffix string) []string { return []string{s3Name(suffix), "*." + s3Name(suffix)} }

// s3AccessKey is the ID of a namespace's key pair: no secret, and the same each time the service is made.
func s3AccessKey(namespace string) string { return "autark8s-dev-" + namespace }

// s3Container runs RustFS as one node with one disk, on a network of its own that brings it the S3 port alone. Its web
// console and its check for a newer version are off, and it logs to the journal.
func s3Container(folder string, ns namespaceRecord, suffix string) Container {
	return Container{
		Image: S3Image,
		Mounts: []Mount{
			{Host: filepath.Join(folder, "etc"), Path: s3ConfDir, ReadOnly: true},
			{Host: filepath.Join(folder, "data"), Path: s3DataDir},
		},
		Env: []string{"RUSTFS_CONSOLE_ENABLE=false", "RUSTFS_CHECK_UPDATE=false", "RUSTFS_OBS_LOG_DIRECTORY="},
		Command: []string{"/usr/bin/rustfs", "server", fmt.Sprintf("--address=:%d", S3Port), "--server-domains=" + s3Name(suffix),
			"--tls-path=" + s3ConfDir, "--access-key-file=" + s3ConfDir + "/" + s3IDFile, "--secret-key-file=" + s3ConfDir + "/" + s3SecretFile, s3DataDir},
		Network: &OwnNetwork{TCP: []netip.AddrPort{s3Address(ns)}},
	}
}

// s3Files are the configuration folder's files, by name; the certificate's holds its whole chain.
func s3Files(rec serviceRecord, certificate certificateRecord) (map[string]string, error) {
	chain, key, err := certificate.files()
	return map[string]string{
		s3CertFile:   chain,
		s3KeyFile:    key,
		s3IDFile:     s3AccessKey(rec.Namespace),
		s3SecretFile: rec.Secret,
	}, err
}

// files are a certificate with its whole chain, and its key, each in PEM.
func (c certificateRecord) files() (chain, key string, err error) {
	links, err := x509.ParseCertificates(c.Chain)
	var text strings.Builder
	for _, link := range links {
		text.WriteString(certificatePEM(link.Raw))
	}
	return text.String(), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: c.Key})), err
}

// s3Record is the record of a namespace's S3 service, made with a new key pair when it is missing.
func (e *Engine) s3Record(ctx context.Context, name string) (serviceRecord, error) {
	rec, found, err := e.store.service(ctx, name, protocol.ServiceS3)
	if err != nil || found {
		return rec, err
	}
	rec = serviceRecord{Namespace: name, Kind: protocol.ServiceS3, Secret: rand.Text()}
	return rec, e.store.inTx(ctx, func(tx storeTx) error { return tx.insertService(ctx, rec) })
}

// s3Server is how the engine reaches a namespace's S3 service.
func (e *Engine) s3Server(ctx context.Context, ns namespaceRecord, rec serviceRecord) (S3Server, error) {
	ca, _, err := e.store.ca(ctx)
	return S3Server{At: s3Address(ns), Name: s3Name(e.suffix(ns.Name)), Root: ca.Root, ID: s3AccessKey(ns.Name), Secret: rec.Secret}, err
}

// serviceNames are the names the certificate and the records of a service that takes its certificate from the ACME
// service are for, and none for another kind.
func serviceNames(kind protocol.ServiceKind, suffix string) []string {
	switch kind {
	case protocol.ServiceS3:
		return s3Names(suffix)
	case protocol.ServiceRegistry:
		return []string{registryName(suffix)}
	}
	return nil
}

// namesPoint has a service's names hold an address in the namespace's DNS service, or none for the zero address.
func (e *Engine) namesPoint(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, to netip.Addr) error {
	dns, err := e.recordedService(ctx, ns.Name, protocol.ServiceDNS)
	if err != nil {
		return err
	}
	suffix := e.suffix(ns.Name)
	return e.services.Points(ctx, dnsZone{At: dnsAddress(ns), Name: suffix, KeyName: ns.Name, Secret: dns.Secret}, serviceNames(kind, suffix), to)
}

// s3Start starts or restarts a namespace's S3 service, with a certificate that is not near its end. A running service
// whose files change is started again, since RustFS reads its certificate as it starts.
func (e *Engine) s3Start(ctx context.Context, ns namespaceRecord, restart bool) error {
	present, err := e.services.Containers.Present(ctx, S3Image)
	if err != nil {
		return err
	}
	if !present {
		return imageMissing(protocol.ServiceS3, ns.Name)
	}
	rec, err := e.s3Record(ctx, ns.Name)
	if err != nil {
		return err
	}
	certificate, err := e.certificate(ctx, ns, protocol.ServiceS3, s3Names(e.suffix(ns.Name)))
	if err != nil {
		return err
	}
	files, err := s3Files(rec, certificate)
	if err != nil {
		return err
	}
	unit, folder := serviceUnit(ns.Name, protocol.ServiceS3), e.services.folder(ns.Name, protocol.ServiceS3)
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
	if err := e.namesPoint(ctx, ns, protocol.ServiceS3, ns.Gateways[0].Addr()); err != nil {
		return err
	}
	server, err := e.s3Server(ctx, ns, rec)
	if err != nil {
		return err
	}
	_, err = e.unitUp(ctx, unit, s3Container(folder, ns, e.suffix(ns.Name)), []netip.AddrPort{server.At}, restart,
		func(ctx context.Context) error { return e.services.S3.Ready(ctx, server) })
	return err
}

// acmeFirst starts a namespace's ACME service for a service that takes its certificate from it, and says whether the
// namespace had none.
func (e *Engine) acmeFirst(ctx context.Context, ns namespaceRecord) (bool, error) {
	_, had, err := e.store.service(ctx, ns.Name, protocol.ServiceACME)
	if err != nil {
		return false, err
	}
	return !had, e.serviceUp(ctx, ns, protocol.ServiceACME, false)
}

// unname takes the names of a namespace's service out of its DNS service, which a running DNS service alone does.
func (e *Engine) unname(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind) error {
	state, err := e.serviceState(ctx, serviceUnit(ns.Name, protocol.ServiceDNS))
	if err != nil {
		return err
	}
	if state != protocol.ServiceRunning {
		return fail(protocol.CodeConflict, "namespace %s's DNS service does not run, and holds the %s service's names: start it with autark8s-dev service start dns --namespace %s, then remove the %[2]s service again",
			ns.Name, serviceName(kind), ns.Name)
	}
	return e.namesPoint(ctx, ns, kind, netip.Addr{})
}

// certificateEnds is when the certificate recorded for a namespace's service ends, if it has one.
func (e *Engine) certificateEnds(ctx context.Context, name string, kind protocol.ServiceKind) (*time.Time, error) {
	rec, found, err := e.store.certificate(ctx, name, kind)
	if err != nil || !found {
		return nil, err
	}
	chain, err := x509.ParseCertificates(rec.Chain)
	if err != nil || len(chain) == 0 {
		return nil, err
	}
	return &chain[0].NotAfter, nil
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

// checkBucketName holds a bucket's name to one label, which the service's wildcard certificate covers.
func checkBucketName(name string) error {
	if !bucketName.MatchString(name) {
		return fail(protocol.CodeInvalid, "%q is not a bucket's name: 3 to 63 lower-case letters, digits and hyphens, starting and ending with a letter or digit", name)
	}
	return nil
}

// s3Request reads a namespace's S3 service as a bucket's request reaches it; it refuses one that does not run.
func (e *Engine) s3Request(ctx context.Context, name string) (S3Server, error) {
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return S3Server{}, err
	}
	rec, err := e.recordedService(ctx, name, protocol.ServiceS3)
	if err != nil {
		return S3Server{}, err
	}
	state, err := e.serviceState(ctx, serviceUnit(name, protocol.ServiceS3))
	if err != nil {
		return S3Server{}, err
	}
	if state != protocol.ServiceRunning {
		return S3Server{}, fail(protocol.CodeConflict, "namespace %s's S3 service does not run, and only a running one knows its buckets: start it with autark8s-dev service start s3 --namespace %s",
			name, name)
	}
	return e.s3Server(ctx, ns, rec)
}

// s3Failure is a bucket request's failure as the engine answers it.
func s3Failure(err error, name, bucket string) error {
	switch {
	case err == nil || errorCode(err) != "":
		return err
	case refusedWith(err, "NoSuchBucket"):
		return fail(protocol.CodeNotFound, "namespace %s has no bucket %s", name, bucket)
	case refusedWith(err, "InvalidBucketName"):
		return fail(protocol.CodeInvalid, "the S3 service takes no bucket named %s", bucket)
	case refusedWith(err, "BucketNotEmpty"):
		return fail(protocol.CodeConflict, "bucket %s of namespace %s is not empty: remove its objects first, every version and delete marker included. "+
			"A locked version stays until its lock ends; only autark8s-dev service rm s3 --namespace %s removes it sooner, with every bucket of the service",
			bucket, name, name)
	case refusedWith(err, "InvalidBucketState"):
		return fail(protocol.CodeRefused, "bucket %s of namespace %s has object lock, which needs its versioning on: it cannot be suspended", bucket, name)
	}
	var untrusted *tls.CertificateVerificationError
	if errors.As(err, &untrusted) {
		return fail(protocol.CodeConflict, "namespace %s's S3 service serves a certificate that ended, or is from before the CA was replaced: start it with autark8s-dev service start s3 --namespace %s, which gets a new one and keeps the buckets",
			name, name)
	}
	return fail(protocol.CodeInternal, "namespace %s's S3 service failed the request: %v", name, err)
}

// Buckets lists the buckets of a namespace's S3 service, those a client made through S3 too.
func (e *Engine) Buckets(ctx context.Context, name string) ([]protocol.Bucket, error) {
	server, err := e.s3Request(ctx, name)
	if err != nil {
		return nil, err
	}
	buckets, err := e.services.S3.Buckets(ctx, server)
	return buckets, s3Failure(err, name, "")
}

// changeBucket has a namespace's running S3 service change a bucket, and answers its buckets after it.
func (e *Engine) changeBucket(ctx context.Context, name, bucket string, change func(S3Server) error) ([]protocol.Bucket, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	if err := checkBucketName(bucket); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	server, err := e.s3Request(ctx, name)
	if err != nil {
		return nil, err
	}
	if err := change(server); err != nil {
		return nil, s3Failure(err, name, bucket)
	}
	buckets, err := e.services.S3.Buckets(ctx, server)
	return buckets, s3Failure(err, name, "")
}

// AddBucket makes a bucket. One that exists is answered as it is when it has object lock as asked, and refused
// otherwise.
func (e *Engine) AddBucket(ctx context.Context, name, bucket string, spec protocol.BucketSpec) ([]protocol.Bucket, error) {
	return e.changeBucket(ctx, name, bucket, func(server S3Server) error {
		held, err := e.services.S3.Buckets(ctx, server)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(held, func(b protocol.Bucket) bool { return b.Name == bucket })
		switch {
		case i < 0:
			return e.services.S3.MakeBucket(ctx, server, bucket, spec.ObjectLock)
		case held[i].ObjectLock == spec.ObjectLock:
			return nil
		case spec.ObjectLock:
			return fail(protocol.CodeConflict, "bucket %s of namespace %s exists without object lock, which a bucket gets only as it is made: choose another name", bucket, name)
		}
		return fail(protocol.CodeConflict, "bucket %s of namespace %s exists with object lock, which it keeps: choose another name, or add it with --object-lock", bucket, name)
	})
}

// SetBucketVersioning turns a bucket's versioning on, or suspends it, which a bucket with object lock refuses.
func (e *Engine) SetBucketVersioning(ctx context.Context, name, bucket string, versioning protocol.Versioning) ([]protocol.Bucket, error) {
	if versioning != protocol.VersioningOn && versioning != protocol.VersioningSuspended {
		return nil, fail(protocol.CodeInvalid, "%q is not a bucket's versioning: on or suspended", versioning)
	}
	return e.changeBucket(ctx, name, bucket, func(server S3Server) error {
		return e.services.S3.SetVersioning(ctx, server, bucket, versioning == protocol.VersioningOn)
	})
}

// RemoveBucket removes an empty bucket. One the service does not hold is removed.
func (e *Engine) RemoveBucket(ctx context.Context, name, bucket string) ([]protocol.Bucket, error) {
	return e.changeBucket(ctx, name, bucket, func(server S3Server) error {
		err := e.services.S3.RemoveBucket(ctx, server, bucket)
		if refusedWith(err, "NoSuchBucket") {
			return nil
		}
		return err
	})
}
