// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

const (
	webhookMediaType = "application/external.dns.webhook+json;version=1"
	// answerWithin is less than the timeout the manifests give external-dns, which exits on a late answer.
	answerWithin = 75 * time.Second
	maxBody      = 32 << 20
)

// endpoint is a record set as external-dns's webhook protocol has it.
type endpoint struct {
	DNSName       string            `json:"dnsName,omitempty"`
	Targets       []string          `json:"targets,omitempty"`
	RecordType    string            `json:"recordType,omitempty"`
	SetIdentifier string            `json:"setIdentifier,omitempty"`
	RecordTTL     int64             `json:"recordTTL,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
}

// Webhook is external-dns's webhook provider. It has no authentication.
//
// Every failure is a 500: external-dns tries again at its next sync then, and exits on another status.
func Webhook(p *provider) http.Handler {
	mux := http.NewServeMux()
	var wanted adjuster
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string][]string{"include": p.zones})
	})
	mux.HandleFunc("GET /records", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), answerWithin)
		defer cancel()
		endpoints, err := p.endpoints(ctx)
		if err != nil {
			fail(w, "listing the records", err)
			return
		}
		answer(w, endpoints)
	})
	mux.HandleFunc("POST /records", func(w http.ResponseWriter, r *http.Request) {
		var changes endpointChanges
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&changes); err != nil {
			fail(w, "reading the changes", err)
			return
		}
		// A batch that has started goes on when external-dns stops.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), answerWithin)
		defer cancel()
		if err := p.write(ctx, changes); err != nil {
			fail(w, "applying the changes", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /adjustendpoints", func(w http.ResponseWriter, r *http.Request) {
		var endpoints []endpoint
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&endpoints); err != nil {
			fail(w, "reading the endpoints", err)
			return
		}
		answer(w, wanted.adjust(endpoints))
	})
	return mux
}

func answer(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", webhookMediaType)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("the answer was not sent", "error", err)
	}
}

func fail(w http.ResponseWriter, doing string, err error) {
	slog.Error(doing+" failed", "error", err)
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// endpoints lists every zone of the provider.
func (p *provider) endpoints(ctx context.Context) ([]endpoint, error) {
	lists := make([][]*adiv1.RecordSet, len(p.zones))
	errs := make([]error, len(p.zones))
	var listing sync.WaitGroup
	for i, zone := range p.zones {
		listing.Go(func() { lists[i], errs[i] = p.list(ctx, zone) })
	}
	listing.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	endpoints := []endpoint{}
	for _, sets := range lists {
		for _, set := range sets {
			endpoints = append(endpoints, endpoint{
				DNSName: set.GetName(), RecordType: set.GetType(), RecordTTL: int64(set.GetTtl()), Targets: set.GetValues(),
			})
		}
	}
	return endpoints, nil
}

type endpointChanges struct {
	Create    []endpoint `json:"create"`
	UpdateOld []endpoint `json:"updateOld"`
	UpdateNew []endpoint `json:"updateNew"`
	Delete    []endpoint `json:"delete"`
}

// write applies external-dns's changes, a record together with its ownership records.
func (p *provider) write(ctx context.Context, changes endpointChanges) error {
	type owned struct{ zone, name string }
	byRecord := map[owned]group{}
	var order []owned
	var errs []error
	add := func(e endpoint, change *adiv1.Change) {
		zone := p.zoneOf(canonicalName(e.DNSName))
		if zone == "" {
			errs = append(errs, fmt.Errorf("%s is in none of the zones of %s", e.DNSName, p.name))
			return
		}
		name := e.DNSName
		if record := e.Labels["ownedRecord"]; record != "" {
			name = record
		}
		key := owned{zone, canonicalName(name)}
		if byRecord[key] == nil {
			order = append(order, key)
		}
		byRecord[key] = append(byRecord[key], change)
	}
	type identity struct{ name, kind string }
	old := map[identity]endpoint{}
	for _, e := range changes.UpdateOld {
		old[identity{e.DNSName, e.RecordType}] = e
	}
	for _, e := range changes.Delete {
		add(e, &adiv1.Change{Change: &adiv1.Change_Delete{Delete: e.set()}})
	}
	for _, e := range changes.Create {
		add(e, &adiv1.Change{Change: &adiv1.Change_Create{Create: e.set()}})
	}
	for _, e := range changes.UpdateNew {
		from, known := old[identity{e.DNSName, e.RecordType}]
		if !known {
			errs = append(errs, fmt.Errorf("the update of %s %s does not say what it replaces", e.RecordType, e.DNSName))
			continue
		}
		add(e, &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: from.set(), To: e.set()}}})
	}
	for _, zone := range p.zones {
		var names []string
		var groups []group
		for _, key := range order {
			if key.zone == zone {
				names, groups = append(names, key.name), append(groups, byRecord[key])
			}
		}
		for i, err := range p.apply(ctx, zone, groups) {
			if err != nil {
				slog.Error("record not written", "provider", p.name, "zone", zone, "name", names[i], "error", err)
				errs = append(errs, fmt.Errorf("%s: %w", names[i], err))
			}
		}
	}
	return errors.Join(errs...)
}

func (e endpoint) set() *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: canonicalName(e.DNSName), Type: e.RecordType, Ttl: uint32(max(e.RecordTTL, 0)), Values: e.values()}
}

// values gives the targets in the form ADI lists them.
func (e endpoint) values() []string {
	values := make([]string, 0, len(e.Targets))
	for _, target := range e.Targets {
		switch e.RecordType {
		case "TXT":
			target = unquoted(target)
		case "A", "AAAA":
			if address, err := netip.ParseAddr(target); err == nil {
				target = address.String()
			}
		case "CNAME", "NS", "PTR", "MX", "SRV":
			if !strings.HasSuffix(target, " .") {
				target = canonicalName(target)
			}
		}
		values = append(values, target)
	}
	return values
}

// unquoted joins a TXT value that is written as a zone file has it, in quoted strings. Another value is the text itself.
func unquoted(value string) string {
	var text strings.Builder
	rest := strings.TrimSpace(value)
	if rest == "" {
		return value
	}
	for rest != "" {
		if rest[0] != '"' {
			return value
		}
		i := 1
		for ; i < len(rest) && rest[i] != '"'; i++ {
			if rest[i] == '\\' && i+1 < len(rest) {
				i++
			}
			text.WriteByte(rest[i])
		}
		if i >= len(rest) {
			return value
		}
		rest = strings.TrimSpace(rest[i+1:])
	}
	return text.String()
}

type routed struct{ name, kind, set string }

// adjuster changes the records external-dns wants, all of them at every sync, to what ADI can hold.
type adjuster struct {
	mu sync.Mutex
	// leftOut is the last sync's, so each record is logged once while it stays.
	leftOut map[routed]bool
}

// adjust gives the records in the form GET /records lists them, so the two compare equal. What ADI can't hold goes:
// provider-specific properties, and the records of a routing policy.
func (a *adjuster) adjust(endpoints []endpoint) []endpoint {
	a.mu.Lock()
	defer a.mu.Unlock()
	kept, leftOut := []endpoint{}, map[routed]bool{}
	for _, e := range endpoints {
		if e.SetIdentifier != "" {
			record := routed{e.DNSName, e.RecordType, e.SetIdentifier}
			if !a.leftOut[record] {
				slog.Error("record left out: ADI has no routing policies", "name", record.name, "type", record.kind, "set", record.set)
			}
			leftOut[record] = true
			continue
		}
		e.Targets = e.values()
		kept = append(kept, e)
	}
	a.leftOut = leftOut
	return kept
}
