// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// ServiceHost is what the engine runs a namespace's services with: their containers, their files, the checks of a
// service's port, the commands it runs on a Git service, and the requests it sends an ACME, a DNS and an S3 service.
type ServiceHost struct {
	Containers Containers
	// Dir holds a folder for each namespace's services, with one for each kind inside.
	Dir string
	// Free fails when another process holds an address's port.
	Free func(netip.AddrPort) error
	// Answers waits until a DNS server answers on an address's port, and fails when none does in time.
	Answers func(context.Context, netip.AddrPort) error
	// Git connects to a Git service as its admin.
	Git func(context.Context, GitServer) (GitConn, error)
	// ACME reaches an ACME service.
	ACME ACMEClient
	// Points has names of a DNS service's zone hold an address alone, or none for the zero address.
	Points func(ctx context.Context, zone dnsZone, names []string, to netip.Addr) error
	// S3 reaches an S3 service.
	S3 S3Client
}

// NewServiceHost runs services as Podman containers in units of the user's systemd session, with their files in a
// folder of the engine's state and their containers' IDs in its runtime folder.
func NewServiceHost(state, runtime string) ServiceHost {
	return ServiceHost{Containers: Podman{Runtime: runtime}, Dir: filepath.Join(state, "services"), Free: portFree, Answers: dnsAnswers,
		Git: dialGit, ACME: acmeHTTPS{}, Points: pointNames, S3: S3Client{Dial: (&net.Dialer{}).DialContext}}
}

func checkKind(kind protocol.ServiceKind) error {
	if !slices.Contains(protocol.ServiceKinds, kind) {
		return fail(protocol.CodeInvalid, "%q is not a kind of service: the kinds are %v", kind, protocol.ServiceKinds)
	}
	return nil
}

func (h ServiceHost) folder(namespace string, kind protocol.ServiceKind) string {
	return filepath.Join(h.Dir, namespace, string(kind))
}

// dnsAddress is where a namespace's DNS service listens: its first gateway, on the DNS port.
func dnsAddress(ns namespaceRecord) netip.AddrPort {
	return netip.AddrPortFrom(ns.Gateways[0].Addr(), DNSPort)
}

// dnsContainer runs BIND on the service's folders as the user, in the foreground, logging to the journal. On a network of
// its own it listens on port 53 of the loopback too, and holds the ACME service's port beside its own.
func dnsContainer(folder string, ns namespaceRecord, own bool) Container {
	c := Container{
		Image: DNSImage,
		Mounts: []Mount{
			{Host: filepath.Join(folder, "etc"), Path: dnsConfDir, ReadOnly: true},
			{Host: filepath.Join(folder, "zones"), Path: dnsZonesDir},
		},
		Command: []string{"/usr/sbin/named", "-g", "-c", dnsConfDir + "/named.conf"},
	}
	if own {
		at := dnsAddress(ns)
		c.Network = &OwnNetwork{TCP: []netip.AddrPort{at, acmeAddress(ns)}, UDP: []netip.AddrPort{at}}
		c.Capabilities = []string{"NET_BIND_SERVICE"}
	}
	return c
}

// serviceImage is the image a kind of service runs.
func serviceImage(kind protocol.ServiceKind) string {
	switch kind {
	case protocol.ServiceGit:
		return GitImage
	case protocol.ServiceACME:
		return ACMEImage
	case protocol.ServiceS3:
		return S3Image
	}
	return DNSImage
}

// serviceName is a kind of service in a sentence.
func serviceName(kind protocol.ServiceKind) string {
	switch kind {
	case protocol.ServiceGit:
		return "Git"
	case protocol.ServiceACME:
		return "ACME"
	case protocol.ServiceS3:
		return "S3"
	}
	return "DNS"
}

// imageMissing is the failure of a service that starts on demand whose image the user's store lacks.
func imageMissing(kind protocol.ServiceKind, namespace string) error {
	return fail(protocol.CodeUnavailable, "the %s service's image %s is not on this workstation: run autark8s-dev service start %s --namespace %s, which pulls it",
		serviceName(kind), serviceImage(kind), kind, namespace)
}

// pullImage fetches a service's image when the user's store lacks it. It runs without the lock.
func (e *Engine) pullImage(ctx context.Context, image string) error {
	present, err := e.services.Containers.Present(ctx, image)
	if err != nil || present {
		return err
	}
	return e.services.Containers.Pull(ctx, image)
}

// dnsUp brings a namespace's DNS service in line with its network, recording it first when it is missing: its
// files, the network's DNS redirect and routed domains, and its unit, started, or restarted when restart says the
// network was made again under it.
func (e *Engine) dnsUp(ctx context.Context, ns namespaceRecord, restart bool) error {
	rec, found, err := e.store.service(ctx, ns.Name, protocol.ServiceDNS)
	if err != nil {
		return err
	}
	if !found {
		rec = serviceRecord{Namespace: ns.Name, Kind: protocol.ServiceDNS, Secret: newTSIGSecret()}
		if err := e.store.inTx(ctx, func(tx storeTx) error { return tx.insertService(ctx, rec) }); err != nil {
			return err
		}
	}
	if err := e.writeDNS(ctx, ns, rec); err != nil {
		return err
	}
	at := dnsAddress(ns)
	if err := e.networks.RedirectDNS(ctx, ns.Network, at); err != nil {
		return err
	}
	for _, zone := range rec.Zones {
		if err := e.networks.RouteDomain(ctx, ns.Network, zone, at); err != nil {
			return reworded(err, func(message string) string {
				return fmt.Sprintf("the zone %s of namespace %s could not be routed on the workstation: %s. Remove it with autark8s-dev zone rm %s --namespace %s, then run the command again",
					zone, ns.Name, message, zone, ns.Name)
			})
		}
	}
	return e.dnsUnitUp(ctx, ns, restart)
}

// dnsUnitUp brings a DNS service's unit up on the files it holds; one that runs reads them again. Before a start it stops
// the ACME service on its network, for the caller to start: systemd keeps a unit that another one waits for, and starts
// no new one of its name.
func (e *Engine) dnsUnitUp(ctx context.Context, ns namespaceRecord, restart bool) error {
	_, own, err := e.store.service(ctx, ns.Name, protocol.ServiceACME)
	if err != nil {
		return err
	}
	at := dnsAddress(ns)
	ports := []netip.AddrPort{at}
	if own {
		ports = append(ports, acmeAddress(ns))
	}
	unit := serviceUnit(ns.Name, protocol.ServiceDNS)
	state, err := e.serviceState(ctx, unit)
	if err != nil {
		return err
	}
	if own && (restart || state != protocol.ServiceRunning) {
		if err := e.services.Containers.Stop(ctx, serviceUnit(ns.Name, protocol.ServiceACME)); err != nil {
			return err
		}
	}
	started, err := e.unitUp(ctx, unit, dnsContainer(e.services.folder(ns.Name, protocol.ServiceDNS), ns, own), ports, restart,
		func(ctx context.Context) error { return e.services.Answers(ctx, at) })
	if err != nil || started {
		return err
	}
	return e.services.Containers.Reload(ctx, unit)
}

// unitUp brings a service's unit up, and says whether it started its container. One that runs is kept, and started
// again when restart says so; one systemd is starting again after a failure is kept once it is ready, and started
// afresh when it does not get ready. Its ports are checked before a start.
func (e *Engine) unitUp(ctx context.Context, unit string, c Container, ports []netip.AddrPort, restart bool, ready func(context.Context) error) (bool, error) {
	state, err := e.serviceState(ctx, unit)
	if err != nil {
		return false, err
	}
	running := state == protocol.ServiceRunning || state == protocol.ServiceStarting && ready(ctx) == nil
	if running && !restart {
		return false, nil
	}
	if running || state == protocol.ServiceStarting {
		if err := e.services.Containers.Stop(ctx, unit); err != nil {
			return false, err
		}
	}
	for _, at := range ports {
		if err := e.services.Free(at); err != nil {
			return false, err
		}
	}
	if err := e.services.Containers.Start(ctx, unit, c); err != nil {
		return false, errors.Join(err, e.services.Containers.Stop(ctx, unit))
	}
	if err := ready(ctx); err != nil {
		return false, errors.Join(reworded(err, func(message string) string {
			return message + ": journalctl --user -u " + unit + " says why"
		}), e.services.Containers.Stop(ctx, unit))
	}
	return true, nil
}

// serviceUp starts or restarts a namespace's service of a kind. A failure of one that starts on demand stops its unit
// and is recorded.
func (e *Engine) serviceUp(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, restart bool) error {
	if kind == protocol.ServiceDNS {
		return e.dnsUp(ctx, ns, restart)
	}
	failure, err := e.comeUp(ctx, ns, kind, restart)
	return errors.Join(failure, err)
}

// comeUp is serviceUp's two outcomes apart, for a service that starts on demand: why it did not come up, and a failure
// to record it.
func (e *Engine) comeUp(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, restart bool) (failure, err error) {
	start := e.gitStart
	switch kind {
	case protocol.ServiceACME:
		start = e.acmeStart
	case protocol.ServiceS3:
		start = e.s3Start
	}
	if failure = start(ctx, ns, restart); failure != nil {
		failure = errors.Join(failure, e.services.Containers.Stop(ctx, serviceUnit(ns.Name, kind)))
	}
	return failure, e.store.inTx(ctx, func(tx storeTx) error { return tx.setServiceFailed(ctx, ns.Name, kind, failure != nil) })
}

// upWhenRecorded brings a namespace's service that starts on demand up when the record holds one, failing only to
// record its failure.
func (e *Engine) upWhenRecorded(ctx context.Context, ns namespaceRecord, kind protocol.ServiceKind, restart bool) error {
	_, found, err := e.store.service(ctx, ns.Name, kind)
	if err != nil || !found {
		return err
	}
	_, err = e.comeUp(ctx, ns, kind, restart)
	return err
}

// ensureService starts a namespace's DNS service when it does not run, and then its ACME service, as before one of its
// servers starts; its network is there.
func (e *Engine) ensureService(ctx context.Context, name string) error {
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return err
	}
	state, err := e.serviceState(ctx, serviceUnit(name, protocol.ServiceDNS))
	if err != nil || state == protocol.ServiceRunning {
		return err
	}
	if err := e.dnsUp(ctx, ns, false); err != nil {
		return err
	}
	return e.upWhenRecorded(ctx, ns, protocol.ServiceACME, false)
}

// serviceState is the state systemd shows a service's unit in; starting includes a unit systemd is starting again.
func (e *Engine) serviceState(ctx context.Context, unit string) (protocol.ServiceState, error) {
	states, err := e.services.Containers.States(ctx, []string{unit})
	return states[unit], err
}

// writeDNS writes a DNS service's configuration once BIND has accepted it, and an empty file for each zone that lacks
// one. It is on a network of its own while its namespace has an ACME service: a unit that is not known to be on the
// right network is stopped first. It fails while the service's image is missing.
func (e *Engine) writeDNS(ctx context.Context, ns namespaceRecord, rec serviceRecord) error {
	present, err := e.services.Containers.Present(ctx, DNSImage)
	if err != nil {
		return err
	}
	if !present {
		return fail(protocol.CodeUnavailable, "the DNS service's image %s is not on this workstation: run autark8s-dev namespace up %s, which pulls it",
			DNSImage, ns.Name)
	}
	ranges := slices.Clone(ns.Gateways)
	switches, err := e.store.vswitches(ctx, ns.Name)
	if err != nil {
		return err
	}
	for _, v := range switches {
		ranges = append(ranges, v.Spec.Gateways...)
	}
	_, own, err := e.store.service(ctx, ns.Name, protocol.ServiceACME)
	if err != nil {
		return err
	}
	files := dnsConfig{Listen: ns.Gateways[0].Addr(), Own: own, Ranges: ranges, Zones: rec.Zones, KeyName: ns.Name, Secret: rec.Secret}.files()
	folder := e.services.folder(ns.Name, protocol.ServiceDNS)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	trial, err := os.MkdirTemp(folder, "check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(trial)
	if err := writeFiles(trial, files); err != nil {
		return err
	}
	check := Container{Image: DNSImage, Mounts: []Mount{{Host: trial, Path: dnsConfDir, ReadOnly: true}},
		Command: []string{"/usr/bin/named-checkconf", dnsConfDir + "/named.conf"}}
	if err := e.services.Containers.Check(ctx, check); err != nil {
		return err
	}
	for _, dir := range []string{"etc", "zones"} {
		if err := os.MkdirAll(filepath.Join(folder, dir), 0o700); err != nil {
			return err
		}
	}
	held, err := os.ReadFile(filepath.Join(folder, "etc", "named.conf"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err != nil || holdsOwn(string(held)) != own {
		if err := e.services.Containers.Stop(ctx, serviceUnit(ns.Name, protocol.ServiceDNS)); err != nil {
			return err
		}
	}
	if err := writeFiles(filepath.Join(folder, "etc"), files); err != nil {
		return err
	}
	for _, zone := range rec.Zones {
		records, _ := zoneFiles(zone)
		if _, err := os.Stat(filepath.Join(folder, "zones", records)); err == nil || !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			continue
		}
		if err := writeFiles(filepath.Join(folder, "zones"), map[string]string{records: zoneFile(zone, ns.Gateways[0].Addr())}); err != nil {
			return err
		}
	}
	return nil
}

// writeFiles writes each file whole, readable by the user alone.
func writeFiles(dir string, files map[string]string) error {
	for name, text := range files {
		if err := whole(filepath.Join(dir, name), func(part string) error { return os.WriteFile(part, []byte(text), 0o600) }); err != nil {
			return err
		}
	}
	return nil
}

// dnsNotRefreshed rewords a failure to refresh a namespace's DNS service after a change that was made: it says the
// change was made and how to finish.
func dnsNotRefreshed(err error, made, retry, namespace string) error {
	return reworded(err, func(message string) string {
		return fmt.Sprintf("%s, but namespace %s's DNS service did not take its ranges: %s. To finish, %s", made, namespace, message, retry)
	})
}

// refreshDNS writes a namespace's DNS configuration again, as after a change of its ranges, and has a running
// service read it.
func (e *Engine) refreshDNS(ctx context.Context, name string) error {
	ns, found, err := e.store.namespace(ctx, name)
	if err != nil || !found {
		return err
	}
	rec, found, err := e.store.service(ctx, name, protocol.ServiceDNS)
	if err != nil || !found {
		return err
	}
	return e.applyDNS(ctx, ns, rec)
}

// applyDNS writes a DNS service's configuration and has the service read it, when it runs; one systemd is starting
// again reads it as it starts. One that had to stop for it is started again.
func (e *Engine) applyDNS(ctx context.Context, ns namespaceRecord, rec serviceRecord) error {
	unit := serviceUnit(ns.Name, rec.Kind)
	before, err := e.serviceState(ctx, unit)
	if err != nil {
		return err
	}
	if err := e.writeDNS(ctx, ns, rec); err != nil {
		return err
	}
	ran := before == protocol.ServiceRunning || before == protocol.ServiceStarting
	after, err := e.serviceState(ctx, unit)
	if err != nil || !ran || after == protocol.ServiceStarting {
		return err
	}
	return e.dnsUnitUp(ctx, ns, false)
}

// removeServices stops a namespace's services and removes their files and records.
func (e *Engine) removeServices(ctx context.Context, name string) error {
	records, err := e.store.services(ctx, name)
	if err != nil {
		return err
	}
	for _, rec := range records {
		if err := e.removeService(ctx, name, rec.Kind); err != nil {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(e.services.Dir, name))
}

// removeService stops a namespace's service and removes its files, then its record, so a removal cut off is finished
// by the next.
func (e *Engine) removeService(ctx context.Context, name string, kind protocol.ServiceKind) error {
	if err := e.services.Containers.Stop(ctx, serviceUnit(name, kind)); err != nil {
		return err
	}
	if err := os.RemoveAll(e.services.folder(name, kind)); err != nil {
		return err
	}
	return e.store.inTx(ctx, func(tx storeTx) error { return tx.removeService(ctx, name, kind) })
}

// StartService starts a namespace's service, recording it first when it is missing and making its network first when
// that is missing. A DNS service that runs reads its configuration again; a Git service that runs is synced with the
// record. Starting the DNS service starts the ACME service the namespace has, and the other way round; starting the S3
// service starts the ACME service first, and makes it when the namespace has none, which the answer says.
func (e *Engine) StartService(ctx context.Context, name string, kind protocol.ServiceKind) (protocol.Service, error) {
	if err := checkName(name); err != nil {
		return protocol.Service{}, err
	}
	if err := checkKind(kind); err != nil {
		return protocol.Service{}, err
	}
	images := []string{DNSImage, serviceImage(kind)}
	if kind == protocol.ServiceS3 {
		images = append(images, ACMEImage)
	}
	for _, image := range images {
		if err := e.pullImage(ctx, image); err != nil {
			return protocol.Service{}, err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.readyNamespace(ctx, name, "start the service"); err != nil {
		return protocol.Service{}, err
	}
	if _, err := e.ensureNetwork(ctx, name); err != nil {
		return protocol.Service{}, err
	}
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return protocol.Service{}, err
	}
	var made []protocol.ServiceKind
	if kind == protocol.ServiceS3 {
		madeACME, err := e.acmeForS3(ctx, ns)
		if err != nil {
			return protocol.Service{}, err
		}
		if madeACME {
			made = append(made, protocol.ServiceACME)
		}
	}
	if err := e.serviceUp(ctx, ns, kind, false); err != nil {
		if len(made) > 0 {
			err = reworded(err, func(message string) string { return message + ". The ACME service made for it stays" })
		}
		return protocol.Service{}, err
	}
	if kind == protocol.ServiceDNS {
		if err := e.upWhenRecorded(ctx, ns, protocol.ServiceACME, false); err != nil {
			return protocol.Service{}, err
		}
	}
	s, err := e.serviceView(ctx, name, kind, false)
	s.Made = made
	return s, err
}

// StopService stops a namespace's service, and keeps its files and record. Stopping the DNS service stops the ACME
// service first, which can prove no name without it.
func (e *Engine) StopService(ctx context.Context, name string, kind protocol.ServiceKind) (protocol.Service, error) {
	if err := checkKind(kind); err != nil {
		return protocol.Service{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.recordedService(ctx, name, kind); err != nil {
		return protocol.Service{}, err
	}
	stopped := []protocol.ServiceKind{kind}
	if kind == protocol.ServiceDNS {
		stopped = []protocol.ServiceKind{protocol.ServiceACME, kind}
	}
	for _, kind := range stopped {
		if err := e.services.Containers.Stop(ctx, serviceUnit(name, kind)); err != nil {
			return protocol.Service{}, err
		}
		if err := e.store.inTx(ctx, func(tx storeTx) error { return tx.setServiceFailed(ctx, name, kind, false) }); err != nil {
			return protocol.Service{}, err
		}
	}
	return e.serviceView(ctx, name, kind, false)
}

// RemoveService removes a namespace's Git service with its repositories and keys, its ACME service with its CA and
// accounts, or its S3 service with its buckets, key pair, certificate and names. It refuses the DNS service, which goes with its namespace. A service the namespace does not hold is removed.
func (e *Engine) RemoveService(ctx context.Context, name string, kind protocol.ServiceKind) error {
	if err := checkName(name); err != nil {
		return err
	}
	if err := checkKind(kind); err != nil {
		return err
	}
	if kind == protocol.ServiceDNS {
		return fail(protocol.CodeRefused, "the %s service goes with its namespace: it is removed with autark8s-dev namespace rm %s, and stopped with autark8s-dev service stop %s --namespace %s",
			kind, name, kind, name)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return err
	}
	if _, found, err := e.store.service(ctx, name, kind); err != nil || !found {
		return err
	}
	if kind == protocol.ServiceS3 {
		if err := e.unnameS3(ctx, ns); err != nil {
			return err
		}
	}
	if err := e.removeService(ctx, name, kind); err != nil || kind != protocol.ServiceACME {
		return err
	}
	if err := e.refreshDNS(ctx, name); err != nil {
		return dnsNotRefreshed(err, "the ACME service was removed", "run autark8s-dev service start dns --namespace "+name, name)
	}
	return nil
}

// Services lists every service, or one namespace's, without their secrets.
func (e *Engine) Services(ctx context.Context, namespace string) ([]protocol.Service, error) {
	if namespace != "" {
		if _, err := e.recorded(ctx, namespace); err != nil {
			return nil, err
		}
	}
	records, err := e.store.services(ctx, namespace)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Service, 0, len(records))
	for _, rec := range records {
		s, err := e.serviceView(ctx, rec.Namespace, rec.Kind, false)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// Service reads one service in full, with its secret.
func (e *Engine) Service(ctx context.Context, name string, kind protocol.ServiceKind) (protocol.Service, error) {
	if err := checkKind(kind); err != nil {
		return protocol.Service{}, err
	}
	if _, err := e.recordedService(ctx, name, kind); err != nil {
		return protocol.Service{}, err
	}
	return e.serviceView(ctx, name, kind, true)
}

func (e *Engine) recordedService(ctx context.Context, name string, kind protocol.ServiceKind) (serviceRecord, error) {
	if _, err := e.recorded(ctx, name); err != nil {
		return serviceRecord{}, err
	}
	rec, found, err := e.store.service(ctx, name, kind)
	if err != nil {
		return serviceRecord{}, err
	}
	if !found && kind != protocol.ServiceDNS {
		return serviceRecord{}, fail(protocol.CodeNotFound, "namespace %s has no %s service: autark8s-dev service start %s --namespace %s makes it",
			name, serviceName(kind), kind, name)
	}
	if !found {
		return serviceRecord{}, fail(protocol.CodeNotFound, "namespace %s has no %s service yet: autark8s-dev namespace up %s makes it", name, kind, name)
	}
	return rec, nil
}

func (e *Engine) serviceView(ctx context.Context, name string, kind protocol.ServiceKind, secret bool) (protocol.Service, error) {
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return protocol.Service{}, err
	}
	rec, err := e.recordedService(ctx, name, kind)
	if err != nil {
		return protocol.Service{}, err
	}
	unit := serviceUnit(name, kind)
	states, err := e.services.Containers.States(ctx, []string{unit})
	if err != nil {
		return protocol.Service{}, err
	}
	s := protocol.Service{
		Namespace: name,
		Kind:      kind,
		State:     states[unit],
		Unit:      unit,
		Files:     e.services.folder(name, kind),
		Image:     serviceImage(kind),
	}
	if s.State == "" {
		s.State = protocol.ServiceStopped
	}
	if rec.Failed && s.State == protocol.ServiceStopped {
		s.State = protocol.ServiceFailed
	}
	if kind == protocol.ServiceGit {
		at := gitAddress(ns)
		s.Address = at.String()
		hostKey, err := readGitHostKey(s.Files)
		switch {
		case err == nil:
			s.KnownHosts = knownHostsLine(at, hostKey)
		case !errors.Is(err, os.ErrNotExist):
			return protocol.Service{}, err
		}
		return s, nil
	}
	if kind == protocol.ServiceACME {
		server := ACMEServer{At: acmeAddress(ns)}
		s.Address, s.Directory = server.At.String(), server.directory()
		root, err := os.ReadFile(filepath.Join(s.Files, "etc", acmeRootFile))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return protocol.Service{}, err
		}
		s.Root = string(root)
		return s, nil
	}
	if kind == protocol.ServiceS3 {
		at := s3Address(ns)
		s.Address, s.Endpoint = at.String(), fmt.Sprintf("https://%s:%d", s3Name(rec.NamedIn), at.Port())
		s.AccessKey = &protocol.AccessKey{ID: s3AccessKey(name)}
		if secret {
			s.AccessKey.Secret = rec.Secret
		}
		s.CertificateEnds, err = e.certificateEnds(ctx, name, kind)
		return s, err
	}
	s.Address, s.Zones = dnsAddress(ns).String(), rec.Zones
	s.Key = &protocol.TSIGKey{Name: name, Algorithm: protocol.TSIGAlgorithm}
	if s.Zones == nil {
		s.Zones = []string{}
	}
	if secret {
		s.Key.Secret = rec.Secret
	}
	return s, nil
}

// AddZone adds a zone to a namespace's DNS service and routes its names there from the workstation. A zone the
// namespace holds is answered as it is.
func (e *Engine) AddZone(ctx context.Context, name, zone string) ([]string, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	if err := checkZone(zone); err != nil {
		return nil, err
	}
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ns, err := e.readyNamespace(ctx, name, "add the zone")
	if err != nil {
		return nil, err
	}
	rec, err := e.recordedService(ctx, name, protocol.ServiceDNS)
	if err != nil {
		return nil, err
	}
	if slices.Contains(rec.Zones, zone) {
		return rec.Zones, nil
	}
	owners, err := e.store.zoneOwners(ctx)
	if err != nil {
		return nil, err
	}
	for held, owner := range owners {
		if owner != name && nested(held, zone) {
			return nil, fail(protocol.CodeConflict, "%s overlaps the zone %s of namespace %s: the workstation sends a zone's names to one namespace", zone, held, owner)
		}
	}
	network, present, err := e.liveNetwork(ctx, name)
	if err != nil {
		return nil, err
	}
	if present {
		if err := e.networks.RouteDomain(ctx, network, zone, dnsAddress(ns)); err != nil {
			return nil, err
		}
	}
	if err := e.removeZoneFiles(name, zone); err != nil {
		return nil, errors.Join(err, e.unrouteZone(ctx, name, zone))
	}
	if err := e.store.inTx(ctx, func(tx storeTx) error { return tx.insertZone(ctx, name, zone) }); err != nil {
		return nil, errors.Join(err, e.unrouteZone(ctx, name, zone))
	}
	rec.Zones = append(rec.Zones, zone)
	slices.Sort(rec.Zones)
	if err := e.applyDNS(ctx, ns, rec); err != nil {
		return nil, errors.Join(err, e.store.inTx(ctx, func(tx storeTx) error { return tx.removeZone(ctx, name, zone) }), e.unrouteZone(ctx, name, zone))
	}
	return rec.Zones, e.zonesToACME(ctx, ns, fmt.Sprintf("the zone %s was added", zone))
}

// RemoveZone removes a zone and its records from a namespace's DNS service, and stops routing its names; the zone's
// record goes last, so a removal cut off is finished by the next. A zone the namespace does not hold is removed, and one
// a running S3 service has its names in is kept.
func (e *Engine) RemoveZone(ctx context.Context, name, zone string) ([]string, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	if err := checkZone(zone); err != nil {
		return nil, err
	}
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return nil, err
	}
	rec, err := e.recordedService(ctx, name, protocol.ServiceDNS)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(rec.Zones, zone) {
		return rec.Zones, nil
	}
	if err := e.s3HoldsZone(ctx, name, zone); err != nil {
		return nil, err
	}
	rec.Zones = slices.DeleteFunc(rec.Zones, func(z string) bool { return z == zone })
	if err := e.applyDNS(ctx, ns, rec); err != nil {
		return nil, err
	}
	if err := e.removeZoneFiles(name, zone); err != nil {
		return nil, err
	}
	if err := e.unrouteZone(ctx, name, zone); err != nil {
		return nil, err
	}
	if err := e.store.inTx(ctx, func(tx storeTx) error { return tx.removeZone(ctx, name, zone) }); err != nil {
		return nil, err
	}
	return rec.Zones, e.zonesToACME(ctx, ns, fmt.Sprintf("the zone %s was removed", zone))
}

// removeZoneFiles removes a zone's records and journal, so the zone added again starts empty.
func (e *Engine) removeZoneFiles(name, zone string) error {
	folder := filepath.Join(e.services.folder(name, protocol.ServiceDNS), "zones")
	records, journal := zoneFiles(zone)
	for _, file := range []string{records, journal} {
		if err := os.Remove(filepath.Join(folder, file)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Zones lists a namespace's zones.
func (e *Engine) Zones(ctx context.Context, name string) ([]string, error) {
	rec, err := e.recordedService(ctx, name, protocol.ServiceDNS)
	if err != nil {
		return nil, err
	}
	if rec.Zones == nil {
		return []string{}, nil
	}
	return rec.Zones, nil
}

// unrouteZone stops the workstation sending a zone's names to a namespace whose network is there.
func (e *Engine) unrouteZone(ctx context.Context, name, zone string) error {
	network, present, err := e.liveNetwork(ctx, name)
	if err != nil || !present {
		return err
	}
	return e.networks.RemoveDomain(ctx, network, zone)
}
