// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
)

// transportTime is what a driver call may take beyond its operation's limit.
const transportTime = 5 * time.Second

// provider writes a provider's zones through its driver.
type provider struct {
	name       string
	zones      []string
	account    func() (*adiv1.Provider, error)
	driver     adiv1.DriverClient
	socket     string
	wantDriver string
	// checked is set once the driver has answered as the provider's driver.
	checked atomic.Bool
}

// Open dials each provider's driver, waits for them at once, and refuses one that answers as the wrong driver.
func Open(ctx context.Context, files Files, configs map[string]*ProviderConfig, sockets string) (_ map[string]*provider, err error) {
	providers := map[string]*provider{}
	var conns []io.Closer
	defer func() {
		if err != nil {
			for _, conn := range conns {
				_ = conn.Close()
			}
		}
	}()
	for name, config := range configs {
		p := &provider{name: name, zones: config.Zones, socket: socketOf(sockets, name), wantDriver: config.Driver}
		p.account = func() (*adiv1.Provider, error) { return files.account(name, config.settings) }
		if _, err := p.account(); err != nil {
			return nil, err
		}
		conn, err := client.Dial(p.socket)
		if err != nil {
			return nil, err
		}
		conns = append(conns, conn)
		p.driver = adiv1.NewDriverClient(conn)
		providers[name] = p
	}
	var wrong []error
	for name, err := range checkAll(ctx, providers, startWait, (*provider).ensureChecked) {
		switch {
		case err == nil:
		case sdk.AsError(err).Code == sdk.Unavailable:
			slog.Error("driver not answering: its provider's calls fail until it does", "provider", name, "error", err)
		default:
			wrong = append(wrong, fmt.Errorf("provider %s: %w", name, err))
		}
	}
	if len(wrong) > 0 {
		return nil, errors.Join(wrong...)
	}
	return providers, nil
}

// zoneOf is the longest of the provider's zones that holds a name, or empty.
func (p *provider) zoneOf(name string) string {
	longest := ""
	for _, zone := range p.zones {
		if inZone(name, zone) && len(zone) > len(longest) {
			longest = zone
		}
	}
	return longest
}

func (p *provider) list(ctx context.Context, zone string) ([]*adiv1.RecordSet, error) {
	var sets []*adiv1.RecordSet
	err := p.call(ctx, "records-list", zone, 0, func(ctx context.Context, driver adiv1.DriverClient, account *adiv1.Provider) error {
		response, err := driver.RecordsList(ctx, &adiv1.RecordsListRequest{Provider: account, Zone: zone})
		sets = response.GetRecords()
		return err
	})
	return sets, err
}

// call runs one operation of the driver and logs it.
func (p *provider) call(ctx context.Context, operation, zone string, changes int, run func(context.Context, adiv1.DriverClient, *adiv1.Provider) error) error {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, sdk.TimeLimit(operation)+transportTime)
	defer cancel()
	err := func() error {
		if err := p.ensureChecked(ctx); err != nil {
			return err
		}
		account, err := p.account()
		if err != nil {
			return err
		}
		return run(ctx, p.driver, account)
	}()
	log := slog.With("provider", p.name, "operation", operation, "zone", zone, "changes", changes, "ms", time.Since(started).Milliseconds())
	if err != nil {
		log.Error("driver call failed", "error", err)
		return err
	}
	log.Debug("driver call")
	return nil
}

// group is the changes that only make sense together, such as a record and its ownership record.
type group []*adiv1.Change

// apply makes the groups' changes in one zone, and gives each group's error. A group the provider refuses does not stop
// the others.
func (p *provider) apply(ctx context.Context, zone string, groups []group) []error {
	a := applying{p: p, zone: zone, errs: make([]error, len(groups))}
	checking, cancel := context.WithTimeout(ctx, sdk.TimeLimit("version")+transportTime)
	defer cancel()
	if err := p.ensureChecked(checking); err != nil {
		slog.Error("driver call failed", "provider", p.name, "operation", "records-apply", "zone", zone, "error", err)
		for i := range a.errs {
			a.errs[i] = err
		}
		return a.errs
	}
	for start := 0; start < len(groups); {
		end, changes := start, 0
		for end < len(groups) && (end == start || changes+len(groups[end]) <= sdk.MaxChanges) {
			changes += len(groups[end])
			end++
		}
		a.batch(ctx, groups, start, end)
		start = end
	}
	return a.errs
}

type applying struct {
	p    *provider
	zone string
	errs []error
	// stopped is a failure every further call would meet too.
	stopped error
}

// batch applies groups[start:end], and in halves when the batch fails for what may be one group's fault.
func (a *applying) batch(ctx context.Context, groups []group, start, end int) {
	err := a.stopped
	if err == nil {
		var changes []*adiv1.Change
		for _, g := range groups[start:end] {
			changes = append(changes, g...)
		}
		err = a.p.call(ctx, "records-apply", a.zone, len(changes), func(ctx context.Context, driver adiv1.DriverClient, account *adiv1.Provider) error {
			_, err := driver.RecordsApply(ctx, &adiv1.RecordsApplyRequest{Provider: account, Zone: a.zone, Changes: changes})
			return err
		})
		if err == nil {
			for _, change := range changes {
				logChange(a.p.name, a.zone, change)
			}
			return
		}
	}
	switch sdk.AsError(err).Code {
	case sdk.Unavailable, sdk.Unauthenticated, sdk.NotFound:
		a.stopped = err
	default:
		if end-start > 1 {
			middle := (start + end) / 2
			a.batch(ctx, groups, start, middle)
			a.batch(ctx, groups, middle, end)
			return
		}
	}
	for i := start; i < end; i++ {
		a.errs[i] = err
	}
}

func logChange(provider, zone string, change *adiv1.Change) {
	action, set := "create", change.GetCreate()
	switch {
	case change.GetUpdate() != nil:
		action, set = "update", change.GetUpdate().GetTo()
	case change.GetDelete() != nil:
		action, set = "delete", change.GetDelete()
	}
	slog.Info("record written", "provider", provider, "zone", zone, "action", action,
		"name", set.GetName(), "type", set.GetType(), "ttl", set.GetTtl(), "values", strings.Join(set.GetValues(), " | "))
}
