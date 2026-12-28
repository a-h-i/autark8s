// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"os"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// service is a kind of service that describes itself: it changes nothing, and the engine starts, stops and records it.
type service interface {
	// about is what holds for the kind before a namespace has one, with its names under a namespace's suffix.
	about(suffix string) about
	// newSecret draws what the record keeps for as long as the service exists.
	newSecret() (string, error)
	// define is how a namespace's service is to run now.
	define(ctx context.Context, of instance) (definition, error)
	// view fills in what is shown of the service beside its state and certificate, its secret only when asked.
	view(of instance, secret bool, into *protocol.Service)
}

// about is what holds for a kind of service before a namespace has one.
type about struct {
	// Label is the kind in a sentence.
	Label, Image string
	// Names are what the kind's certificate and its records in the DNS service are for; one with none has neither.
	Names []string
}

// instance is a namespace's service of a kind, as the kind reads it.
type instance struct {
	Namespace namespaceRecord
	Suffix    string
	Record    serviceRecord
	Folder    string
	// Certificate is for the kind's names; a view has none.
	Certificate certificateRecord
	// Root is the certificate of the user's CA, in DER.
	Root []byte
}

// definition is how a service is to run.
type definition struct {
	Container Container
	// Files are what the container reads as it starts, by their path in the service's folder, each in a folder it mounts.
	Files map[string]string
	// Live are files, by the same paths, that a running container reads again. One that does not get ready with them is
	// started again.
	Live map[string]string
	// Ready waits until the service answers.
	Ready func(context.Context) error
}

// serviceOf is the kind of service that describes itself, or nil. It reaches its services through the host, and reads what
// is recorded for it alone.
func serviceOf(kind protocol.ServiceKind, host ServiceHost, record reader) service {
	switch kind {
	case protocol.ServiceS3:
		return s3Service{client: host.S3}
	case protocol.ServiceRegistry:
		return registryService{client: host.Registry}
	case protocol.ServiceOIDC:
		return oidcService{client: host.OIDC, record: record}
	}
	return nil
}

// aboutOf is what holds for a kind of service, with its names under a namespace's suffix.
func aboutOf(kind protocol.ServiceKind, suffix string) about {
	if s := serviceOf(kind, ServiceHost{}, reader{}); s != nil {
		return s.about(suffix)
	}
	switch kind {
	case protocol.ServiceGit:
		return about{Label: "Git", Image: GitImage}
	case protocol.ServiceACME:
		return about{Label: "ACME", Image: ACMEImage}
	}
	return about{Label: "DNS", Image: DNSImage}
}

// serviceName is a kind of service in a sentence.
func serviceName(kind protocol.ServiceKind) string { return aboutOf(kind, "").Label }

// bring starts or restarts a namespace's service as its kind defines it, recording it first when it is missing, with a
// certificate that is not near its end when it has names.
func (e *Engine) bring(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, restart bool) error {
	s := serviceOf(kind, e.services, e.store.reader)
	about := s.about(e.suffix(ns.Name))
	present, err := e.services.Containers.Present(ctx, about.Image)
	if err != nil {
		return err
	}
	if !present {
		return imageMissing(kind, ns.Name)
	}
	rec, err := e.ensureRecord(ctx, ns.Name, kind, s.newSecret)
	if err != nil {
		return err
	}
	var certificate certificateRecord
	if len(about.Names) > 0 {
		if err := e.namesPoint(ctx, ns, kind, ns.Gateways[0].Addr()); err != nil {
			return err
		}
		if certificate, err = e.certificate(ctx, ns, kind, about.Names); err != nil {
			return err
		}
	}
	return e.run(ctx, ns, rec, certificate, restart)
}

// run brings the unit of a namespace's recorded service up as its kind defines it now, with a certificate.
func (e *Engine) run(ctx context.Context, ns namespaceRecord, rec serviceRecord, certificate certificateRecord, restart bool) error {
	of, err := e.instance(ctx, ns, rec)
	if err != nil {
		return err
	}
	of.Certificate = certificate
	d, err := serviceOf(rec.Kind, e.services, e.store.reader).define(ctx, of)
	if err != nil {
		return err
	}
	if err := e.filesUp(ctx, serviceUnit(ns.Name, rec.Kind), of.Folder, d); err != nil {
		return err
	}
	started, err := e.unitUp(ctx, ns.Name, rec.Kind, d.Container, restart, d.Ready)
	if err != nil || started || len(d.Live) == 0 || d.Ready(ctx) == nil {
		return err
	}
	_, err = e.unitUp(ctx, ns.Name, rec.Kind, d.Container, true, d.Ready)
	return err
}

// instance is a namespace's recorded service as its kind reads it, without its certificate.
func (e *Engine) instance(ctx context.Context, ns namespaceRecord, rec serviceRecord) (instance, error) {
	ca, _, err := e.store.ca(ctx)
	if err != nil {
		return instance{}, err
	}
	return instance{Namespace: ns, Suffix: e.suffix(ns.Name), Record: rec, Folder: e.services.folder(ns.Name, rec.Kind), Root: ca.Root}, nil
}

// ensureRecord is the record of a namespace's service, made with a new secret when it is missing.
func (e *Engine) ensureRecord(ctx context.Context, name string, kind protocol.ServiceKind, newSecret func() (string, error)) (serviceRecord, error) {
	rec, found, err := e.store.service(ctx, name, kind)
	if err != nil || found {
		return rec, err
	}
	secret, err := newSecret()
	if err != nil {
		return serviceRecord{}, err
	}
	rec = serviceRecord{Namespace: name, Kind: kind, Secret: secret}
	return rec, e.store.inTx(ctx, func(tx storeTx) error { return tx.insertService(ctx, rec) })
}

// filesUp has a service's folder hold the files it is defined with. It stops the service before one that is not live
// changes, and then makes the folders its container mounts.
func (e *Engine) filesUp(ctx context.Context, unit, folder string, d definition) error {
	if !holdsFiles(folder, d.Files) {
		if err := e.services.Containers.Stop(ctx, unit); err != nil {
			return err
		}
		for _, m := range d.Container.Mounts {
			if err := os.MkdirAll(m.Host, 0o700); err != nil {
				return err
			}
		}
		if err := writeFiles(folder, d.Files); err != nil {
			return err
		}
	}
	if holdsFiles(folder, d.Live) {
		return nil
	}
	return writeFiles(folder, d.Live)
}
