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

// s3Name is the name of an S3 service in its zone; each bucket has a name under it.
func s3Name(zone string) string { return "s3." + zone }

// s3Names are the names an S3 service's certificate and records are for.
func s3Names(zone string) []string { return []string{s3Name(zone), "*." + s3Name(zone)} }

// s3AccessKey is the ID of a namespace's key pair: no secret, and the same each time the service is made.
func s3AccessKey(namespace string) string { return "autark8s-dev-" + namespace }

// s3Container runs RustFS as one node with one disk, on a network of its own that brings it the S3 port alone. Its web
// console and its check for a newer version are off, and it logs to the journal.
func s3Container(folder string, ns namespaceRecord, zone string) Container {
	return Container{
		Image: S3Image,
		Mounts: []Mount{
			{Host: filepath.Join(folder, "etc"), Path: s3ConfDir, ReadOnly: true},
			{Host: filepath.Join(folder, "data"), Path: s3DataDir},
		},
		Env: []string{"RUSTFS_CONSOLE_ENABLE=false", "RUSTFS_CHECK_UPDATE=false", "RUSTFS_OBS_LOG_DIRECTORY="},
		Command: []string{"/usr/bin/rustfs", "server", fmt.Sprintf("--address=:%d", S3Port), "--server-domains=" + s3Name(zone),
			"--tls-path=" + s3ConfDir, "--access-key-file=" + s3ConfDir + "/" + s3IDFile, "--secret-key-file=" + s3ConfDir + "/" + s3SecretFile, s3DataDir},
		Network: &OwnNetwork{TCP: []netip.AddrPort{s3Address(ns)}},
	}
}

// s3Files are the configuration folder's files, by name; the certificate's holds its whole chain.
func s3Files(rec serviceRecord, certificate certificateRecord) (map[string]string, error) {
	chain, err := x509.ParseCertificates(certificate.Chain)
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	for _, link := range chain {
		text.WriteString(certificatePEM(link.Raw))
	}
	return map[string]string{
		s3CertFile:   text.String(),
		s3KeyFile:    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: certificate.Key})),
		s3IDFile:     s3AccessKey(rec.Namespace),
		s3SecretFile: rec.Secret,
	}, nil
}

// s3Zone is the zone a namespace's S3 service has its names in: the one recorded while the namespace holds it, and
// otherwise the namespace's first.
func (e *Engine) s3Zone(ctx context.Context, name string) (string, error) {
	dns, err := e.recordedService(ctx, name, protocol.ServiceDNS)
	if err != nil {
		return "", err
	}
	rec, _, err := e.store.service(ctx, name, protocol.ServiceS3)
	if err != nil || slices.Contains(dns.Zones, rec.NamedIn) {
		return rec.NamedIn, err
	}
	if len(dns.Zones) == 0 {
		return "", fail(protocol.CodeConflict, "namespace %s has no zone, and an S3 service is reached by a name in one: add one with autark8s-dev zone add <zone> --namespace %s, then start the service",
			name, name)
	}
	return dns.Zones[0], nil
}

// s3Record is the record of a namespace's S3 service, made with a new key pair when it is missing, with its names in a
// zone the namespace holds.
func (e *Engine) s3Record(ctx context.Context, name string) (serviceRecord, error) {
	zone, err := e.s3Zone(ctx, name)
	if err != nil {
		return serviceRecord{}, err
	}
	rec, found, err := e.store.service(ctx, name, protocol.ServiceS3)
	if err != nil || found && rec.NamedIn == zone {
		return rec, err
	}
	if !found {
		rec = serviceRecord{Namespace: name, Kind: protocol.ServiceS3, Secret: rand.Text()}
	}
	rec.NamedIn = zone
	return rec, e.store.inTx(ctx, func(tx storeTx) error {
		if found {
			return tx.setS3Zone(ctx, name, zone)
		}
		return tx.insertService(ctx, rec)
	})
}

// s3Server is how the engine reaches a namespace's S3 service.
func (e *Engine) s3Server(ctx context.Context, ns namespaceRecord, rec serviceRecord) (S3Server, error) {
	ca, _, err := e.store.ca(ctx)
	return S3Server{At: s3Address(ns), Name: s3Name(rec.NamedIn), Root: ca.Root, ID: s3AccessKey(ns.Name), Secret: rec.Secret}, err
}

// s3Points has an S3 service's names hold an address in the namespace's DNS service, or none for the zero address.
func (e *Engine) s3Points(ctx context.Context, ns namespaceRecord, rec serviceRecord, to netip.Addr) error {
	dns, err := e.recordedService(ctx, ns.Name, protocol.ServiceDNS)
	if err != nil {
		return err
	}
	names := s3Names(rec.NamedIn)
	zone, err := zoneOf(dns.Zones, names)
	if err != nil {
		return err
	}
	return e.services.Points(ctx, dnsZone{At: dnsAddress(ns), Name: zone, KeyName: ns.Name, Secret: dns.Secret}, names, to)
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
	certificate, err := e.certificate(ctx, ns, protocol.ServiceS3, s3Names(rec.NamedIn))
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
	if err := e.s3Points(ctx, ns, rec, ns.Gateways[0].Addr()); err != nil {
		return err
	}
	server, err := e.s3Server(ctx, ns, rec)
	if err != nil {
		return err
	}
	_, err = e.unitUp(ctx, unit, s3Container(folder, ns, rec.NamedIn), []netip.AddrPort{server.At}, restart,
		func(ctx context.Context) error { return e.services.S3.Ready(ctx, server) })
	return err
}

// acmeForS3 starts a namespace's ACME service for its S3 service, and says whether the namespace had none. It makes
// nothing in a namespace without a zone.
func (e *Engine) acmeForS3(ctx context.Context, ns namespaceRecord) (bool, error) {
	if _, err := e.s3Zone(ctx, ns.Name); err != nil {
		return false, err
	}
	_, had, err := e.store.service(ctx, ns.Name, protocol.ServiceACME)
	if err != nil {
		return false, err
	}
	return !had, e.serviceUp(ctx, ns, protocol.ServiceACME, false)
}

// unnameS3 takes the names of a namespace's S3 service out of its zone, which a running DNS service alone does.
func (e *Engine) unnameS3(ctx context.Context, ns namespaceRecord) error {
	rec, err := e.recordedService(ctx, ns.Name, protocol.ServiceS3)
	if err != nil {
		return err
	}
	zones, err := e.Zones(ctx, ns.Name)
	if err != nil || !slices.Contains(zones, rec.NamedIn) {
		return err
	}
	state, err := e.serviceState(ctx, serviceUnit(ns.Name, protocol.ServiceDNS))
	if err != nil {
		return err
	}
	if state != protocol.ServiceRunning {
		return fail(protocol.CodeConflict, "namespace %s's DNS service does not run, and holds the S3 service's names: start it with autark8s-dev service start dns --namespace %s, then remove the S3 service again",
			ns.Name, ns.Name)
	}
	return e.s3Points(ctx, ns, rec, netip.Addr{})
}

// s3HoldsZone refuses the removal of the zone a running S3 service has its names in.
func (e *Engine) s3HoldsZone(ctx context.Context, name, zone string) error {
	rec, found, err := e.store.service(ctx, name, protocol.ServiceS3)
	if err != nil || !found || rec.NamedIn != zone {
		return err
	}
	state, err := e.serviceState(ctx, serviceUnit(name, protocol.ServiceS3))
	if err != nil || state != protocol.ServiceRunning && state != protocol.ServiceStarting {
		return err
	}
	return fail(protocol.CodeRefused, "namespace %s's S3 service runs at %s, in the zone %s: stop it first with autark8s-dev service stop s3 --namespace %s. It keeps its buckets, and its next start takes a name in the namespace's first zone",
		name, s3Name(zone), zone, name)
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
