// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	// remembered is how long a finished update answers its repeats.
	remembered = 5 * time.Minute
	// conflictTries is how often an update is worked out again when its set changes meanwhile.
	conflictTries = 3
)

// text is one value of the TXT set of a name.
type text struct{ name, value string }

// textUpdate adds or removes one TXT value.
type textUpdate struct {
	text
	present bool
	ttl     uint32

	// done closes when the update has ended, and err and ended are set.
	done  chan struct{}
	err   error
	ended time.Time
}

// textWriter adds and removes single TXT values in one zone, through a driver that takes whole sets. One run is in
// progress at a time; the updates that come meanwhile go together in the next.
type textWriter struct {
	ctx  context.Context
	p    *provider
	zone string

	mu      sync.Mutex
	latest  map[text]*textUpdate
	waiting []*textUpdate
	running bool
}

// submit starts an update. A repeat of the latest one for its value joins it, unless that failed.
func (w *textWriter) submit(value text, present bool, ttl uint32) *textUpdate {
	w.mu.Lock()
	defer w.mu.Unlock()
	for key, u := range w.latest {
		if !u.ended.IsZero() && time.Since(u.ended) > remembered {
			delete(w.latest, key)
		}
	}
	if u := w.latest[value]; u != nil && u.present == present {
		return u
	}
	u := &textUpdate{text: value, present: present, ttl: ttl, done: make(chan struct{})}
	w.latest[value] = u
	w.waiting = append(w.waiting, u)
	if !w.running {
		w.running = true
		go w.run()
	}
	return u
}

func (w *textWriter) run() {
	for {
		w.mu.Lock()
		updates := w.waiting
		w.waiting = nil
		w.running = len(updates) > 0
		w.mu.Unlock()
		if len(updates) == 0 {
			return
		}
		errs := w.write(updates)
		w.mu.Lock()
		for _, u := range updates {
			u.err, u.ended = errs[u.name], time.Now()
			if u.err != nil && w.latest[u.text] == u {
				delete(w.latest, u.text)
			}
			close(u.done)
		}
		w.mu.Unlock()
	}
}

// write makes the updates, in their order, and gives the error of each name.
func (w *textWriter) write(updates []*textUpdate) map[string]error {
	errs := map[string]error{}
	left := map[string][]*textUpdate{}
	for _, u := range updates {
		left[u.name] = append(left[u.name], u)
	}
	for range conflictTries {
		sets, err := w.p.list(w.ctx, w.zone)
		if err != nil {
			for name := range left {
				errs[name] = err
			}
			return errs
		}
		current := map[string]*adiv1.RecordSet{}
		for _, set := range sets {
			if set.GetType() == "TXT" {
				current[set.GetName()] = set
			}
		}
		var names []string
		var groups []group
		for name, updates := range left {
			change, err := textChange(current[name], updates)
			errs[name] = err
			if change != nil {
				names, groups = append(names, name), append(groups, group{change})
			}
		}
		clear(left)
		for i, err := range w.p.apply(w.ctx, w.zone, groups) {
			errs[names[i]] = err
			if err != nil && sdk.AsError(err).Code == sdk.Conflict {
				for _, u := range updates {
					if u.name == names[i] {
						left[u.name] = append(left[u.name], u)
					}
				}
			}
		}
		if len(left) == 0 {
			break
		}
	}
	for name, err := range errs {
		if err != nil {
			slog.Error("challenge record not written", "provider", w.p.name, "zone", w.zone, "name", name, "error", err)
		}
	}
	return errs
}

// textChange is what makes the updates of one name, given its TXT set, or nil when the set is right already.
func textChange(current *adiv1.RecordSet, updates []*textUpdate) (*adiv1.Change, error) {
	if current != nil && len(current.GetValues()) == 0 {
		return nil, sdk.Errorf(sdk.Conflict, "TXT %s holds something ADI can't express", current.GetName())
	}
	values := slices.Clone(current.GetValues())
	for _, u := range updates {
		values = slices.DeleteFunc(values, func(value string) bool { return value == u.value })
		if u.present {
			values = append(values, u.value)
		}
	}
	slices.Sort(values)
	wanted := &adiv1.RecordSet{Name: updates[0].name, Type: "TXT", Ttl: updates[0].ttl, Values: values}
	switch {
	case slices.Equal(values, slices.Sorted(slices.Values(current.GetValues()))):
		return nil, nil
	case len(values) == 0:
		return &adiv1.Change{Change: &adiv1.Change_Delete{Delete: current}}, nil
	case current == nil:
		return &adiv1.Change{Change: &adiv1.Change_Create{Create: wanted}}, nil
	}
	return &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: current, To: wanted}}}, nil
}
