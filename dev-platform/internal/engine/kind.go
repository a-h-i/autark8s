// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// service is a kind of service that describes itself: it changes nothing, and the engine starts, stops and records it.
type service interface {
	// about is what holds for the kind before a namespace has one, with its names under a namespace's suffix.
	about(suffix string) about
	// newSecret draws what the record keeps for as long as the service exists.
	newSecret() string
	// define is how a namespace's service is to run now.
	define(of instance) (definition, error)
	// view fills in what is shown of the service beside its state and certificate, its secret only when asked.
	view(of instance, secret bool, into *protocol.Service)
}

// about is what holds for a kind of service before a namespace has one.
type about struct {
	// Label is the kind in a sentence.
	Label, Image string
	// Names are what the kind's certificate and its records in the DNS service are for; one with none has neither.
	Names []string
	// Needs are the kinds a request to start one of this kind starts first, and makes when they are missing.
	Needs []protocol.ServiceKind
	// Follows are the kinds one of this kind is of no use without: it stops before them, and starts again after them.
	Follows []protocol.ServiceKind
}

// instance is a namespace's service of a kind, as the kind reads it.
type instance struct {
	Namespace namespaceRecord
	Suffix    string
	Record    serviceRecord
	Folder    string
	// Certificate is for the kind's names, and Root the certificate in DER it chains to; a view has neither.
	Certificate certificateRecord
	Root        []byte
}

// definition is how a service is to run.
type definition struct {
	Container Container
	// Files are what the container reads as it starts, by their path in the service's folder.
	Files map[string]string
	// Ready waits until the service answers.
	Ready func(context.Context) error
}

// serviceOf is the kind of service that describes itself, which reaches its services through the host, or nil.
func serviceOf(kind protocol.ServiceKind, host ServiceHost) service {
	if kind == protocol.ServiceS3 {
		return s3Service{client: host.S3}
	}
	return nil
}

// aboutOf is what holds for a kind of service, with its names under a namespace's suffix.
func aboutOf(kind protocol.ServiceKind, suffix string) about {
	if s := serviceOf(kind, ServiceHost{}); s != nil {
		return s.about(suffix)
	}
	switch kind {
	case protocol.ServiceGit:
		return about{Label: "Git", Image: GitImage}
	case protocol.ServiceACME:
		return about{Label: "ACME", Image: ACMEImage, Follows: []protocol.ServiceKind{protocol.ServiceDNS}}
	case protocol.ServiceRegistry:
		return about{Label: "registry", Image: RegistryImage, Names: []string{registryName(suffix)}, Needs: []protocol.ServiceKind{protocol.ServiceACME}}
	case protocol.ServiceOIDC:
		return about{Label: "OIDC", Image: OIDCImage, Names: []string{oidcName(suffix)}, Needs: []protocol.ServiceKind{protocol.ServiceACME}}
	}
	return about{Label: "DNS", Image: DNSImage}
}

// serviceName is a kind of service in a sentence.
func serviceName(kind protocol.ServiceKind) string { return aboutOf(kind, "").Label }

// followers are the kinds that follow a kind.
func followers(of protocol.ServiceKind) []protocol.ServiceKind {
	var all []protocol.ServiceKind
	for _, kind := range protocol.ServiceKinds {
		if slices.Contains(aboutOf(kind, "").Follows, of) {
			all = append(all, kind)
		}
	}
	return all
}

// bring starts or restarts a namespace's service as its kind defines it, recording it first when it is missing, with a
// certificate that is not near its end when it has names.
func (e *Engine) bring(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, restart bool) error {
	s, suffix := serviceOf(kind, e.services), e.suffix(ns.Name)
	about := s.about(suffix)
	present, err := e.services.Containers.Present(ctx, about.Image)
	if err != nil {
		return err
	}
	if !present {
		return imageMissing(kind, ns.Name)
	}
	of := instance{Namespace: ns, Suffix: suffix, Folder: e.services.folder(ns.Name, kind)}
	if of.Record, err = e.ensureRecord(ctx, ns.Name, kind, s.newSecret); err != nil {
		return err
	}
	if len(about.Names) > 0 {
		if of.Certificate, err = e.certificate(ctx, ns, kind, about.Names); err != nil {
			return err
		}
		ca, _, err := e.store.ca(ctx)
		if err != nil {
			return err
		}
		of.Root = ca.Root
	}
	d, err := s.define(of)
	if err != nil {
		return err
	}
	if err := e.filesUp(ctx, serviceUnit(ns.Name, kind), of.Folder, d); err != nil {
		return err
	}
	if len(about.Names) > 0 {
		if err := e.namesPoint(ctx, ns, kind, ns.Gateways[0].Addr()); err != nil {
			return err
		}
	}
	_, err = e.unitUp(ctx, ns.Name, kind, d.Container, restart, d.Ready)
	return err
}

// ensureRecord is the record of a namespace's service, made with a new secret when it is missing.
func (e *Engine) ensureRecord(ctx context.Context, name string, kind protocol.ServiceKind, newSecret func() string) (serviceRecord, error) {
	rec, found, err := e.store.service(ctx, name, kind)
	if err != nil || found {
		return rec, err
	}
	rec = serviceRecord{Namespace: name, Kind: kind, Secret: newSecret()}
	return rec, e.store.inTx(ctx, func(tx storeTx) error { return tx.insertService(ctx, rec) })
}

// filesUp has a service's folder hold the files it is defined with. It stops the service before one changes, and then
// makes the folders its container mounts.
func (e *Engine) filesUp(ctx context.Context, unit, folder string, d definition) error {
	if holdsFiles(folder, d.Files) {
		return nil
	}
	if err := e.services.Containers.Stop(ctx, unit); err != nil {
		return err
	}
	for _, m := range d.Container.Mounts {
		if err := os.MkdirAll(m.Host, 0o700); err != nil {
			return err
		}
	}
	for name := range d.Files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o700); err != nil {
			return err
		}
	}
	return writeFiles(folder, d.Files)
}
