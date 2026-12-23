// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"
)

type Options struct {
	Config     string
	List, Once bool
	Threshold  *float64
}

type Report struct {
	Unknown, Hits, Scored                []Offer
	List, Once                           bool
	Datacenters, Families                []string
	ListedRAM, AlertRAM, MaxPrice, Floor float64
}

// Runner supplies the clock, network and desktop for one command.
type Runner struct {
	Client           *http.Client
	Now              func() time.Time
	Wait             func(context.Context, time.Duration) error
	Listen           func(string, string) (net.Listener, error)
	Open             func(context.Context, string) error
	Play             func(context.Context, string, int) error
	out, diagnostics io.Writer
	report           func(Report)
}

func New(out, diagnostics io.Writer, report func(Report)) *Runner {
	return &Runner{
		out: out, diagnostics: diagnostics, report: report,
		Now: time.Now, Wait: wait, Listen: net.Listen, Open: openPage, Play: player(out),
		Client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (r *Runner) warn(format string, args ...any) {
	fmt.Fprintln(r.diagnostics, Display(fmt.Sprintf(format, args...)))
}

func (r *Runner) OpenOrder(ctx context.Context, id int64) error {
	if id <= 0 {
		return errors.New("--open-order needs a positive listing ID")
	}
	if err := r.Open(ctx, page("", id)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("could not open browser: %s", Display(err.Error()))
	}
	fmt.Fprintf(r.out, "Opened the auction page to press Order for #%d. You must confirm any purchase yourself in Robot.\n", id)
	return ctx.Err()
}

type watcher struct {
	*Runner
	config
	opts                         Options
	dir                          string
	started, lastReminder, stamp time.Time
	statusMu                     sync.Mutex
	statusFault                  string
	history                      *history
	logFailed                    bool
	alerted                      map[int64]float64
	warned                       map[string]bool
}

func (r *Runner) Run(ctx context.Context, opts Options) error {
	c, err := loadConfig(opts.Config)
	if err != nil {
		return errors.New(Display(err.Error()))
	}
	if opts.Threshold != nil {
		if !finite(*opts.Threshold) {
			return errors.New("--threshold must be finite")
		}
		c.threshold = *opts.Threshold
	}
	if opts.List {
		return r.list(ctx, c, opts.Once)
	}
	w := watcher{Runner: r, config: c, opts: opts, started: r.Now(), alerted: make(map[int64]float64), warned: make(map[string]bool)}
	w.dir, err = xdg("XDG_STATE_HOME", ".local/state")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(w.dir, 0700); err == nil {
		w.history, err = loadHistory(w.dir)
	}
	if err != nil {
		w.historyFailure(err)
	}
	if c.userscript && !opts.Once {
		defer w.listen()()
	}
	return w.loop(ctx)
}

// list reports one feed; it keeps no state and alerts nobody.
func (r *Runner) list(ctx context.Context, c config, once bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	feed, err := r.fetch(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	ranked, err := c.rank(feed.rows)
	if err != nil {
		return err
	}
	result := c.reportOn(ranked)
	result.List, result.Once, result.Unknown = true, once, firstSeen(ranked.unknown, make(map[string]bool))
	r.report(result)
	return ctx.Err()
}

func (r *Runner) fetch(ctx context.Context) (snapshot, error) {
	feed, err := fetch(ctx, r.Client)
	if err != nil {
		return snapshot{}, fmt.Errorf("fetch failed: %s", Display(err.Error()))
	}
	return feed, nil
}

func (w *watcher) loop(ctx context.Context) error {
	failures := 0
	for ctx.Err() == nil {
		err := w.poll(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			w.log("FAILED %v", err)
			if w.opts.Once {
				return err
			}
			w.warn("%v", err)
			failures++
			if failures == 10 {
				fmt.Fprintf(w.out, "feed has failed 10 times in a row: %s\n", Display(err.Error()))
			}
		} else {
			if failures >= 10 {
				fmt.Fprintln(w.out, "feed is reachable again")
			}
			failures = 0
		}
		if w.userscript {
			w.remind(ctx)
		}
		if w.opts.Once {
			return ctx.Err()
		}
		now := w.Now()
		next := now.Truncate(time.Minute).Add(3 * time.Second)
		if !next.After(now) {
			next = next.Add(time.Minute)
		}
		if err := w.Wait(ctx, next.Sub(now)); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// isNew says whether the feed is the first, or stamped at least 30 seconds after the newest one recorded.
func (w *watcher) isNew(feed snapshot) bool {
	return w.stamp.IsZero() || feed.stamp.Sub(w.stamp) >= 30*time.Second
}

func (w *watcher) next(ctx context.Context) (snapshot, error) {
	deadline := w.Now().Truncate(time.Minute).Add(time.Minute)
	for tries := 1; ; tries++ {
		if ctx.Err() != nil {
			return snapshot{}, ctx.Err()
		}
		feed, err := w.fetch(ctx)
		if err != nil {
			return snapshot{}, err
		}
		now := w.Now()
		if w.isNew(feed) || !now.Before(deadline) {
			feed.tries = tries
			return feed, nil
		}
		delay := time.Second
		if now.Second() >= 20 {
			delay = 5 * time.Second
		}
		if err := w.Wait(ctx, delay); err != nil {
			return snapshot{}, err
		}
	}
}

func (w *watcher) poll(ctx context.Context) error {
	feed, err := w.next(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	ranked, err := w.rank(feed.rows)
	if err != nil {
		return err
	}
	w.record(feed)
	result := w.reportOn(ranked)
	result.Once, result.Unknown = w.opts.Once, firstSeen(ranked.unknown, w.warned)
	for _, v := range result.Unknown {
		w.log("NEW CPU %s", v.CPU)
	}
	var pages []string
	for _, v := range slices.Concat(ranked.scored, ranked.unknown) {
		previous, seen := w.alerted[v.ID]
		if !w.hit(v) || seen && previous <= v.Price {
			continue
		}
		w.alerted[v.ID] = v.Price
		result.Hits = append(result.Hits, v)
		var id int64
		if w.userscript {
			id = v.ID
		}
		pages = append(pages, page(v.CPU, id))
	}
	w.report(result)
	if len(pages) > 0 {
		w.notify(ctx, pages, "hit", 5)
	}
	return ctx.Err()
}

// reportOn is the ranking with the limits it was made with.
func (c config) reportOn(r ranking) Report {
	return Report{
		Scored: r.scored, Datacenters: c.dcs, Families: c.cpus,
		ListedRAM: c.listedRAM, AlertRAM: c.alertRAM,
		MaxPrice: c.maxPrice, Floor: 1 - c.threshold,
	}
}

// firstSeen returns the first offer of each CPU not in seen, and adds those CPUs to it.
func firstSeen(offers []Offer, seen map[string]bool) []Offer {
	var first []Offer
	for _, v := range offers {
		if !seen[v.CPU] {
			seen[v.CPU] = true
			first = append(first, v)
		}
	}
	return first
}

func (w *watcher) record(feed snapshot) {
	now := w.Now()
	if w.history != nil {
		if err := w.history.record(now, feed.rows); err != nil {
			w.historyFailure(err)
		}
	}
	status := "NO NEW FEED this minute"
	if w.isNew(feed) {
		status = fmt.Sprintf("seen %.1fs after stamp", now.Sub(feed.stamp).Seconds())
	}
	if feed.stamp.After(w.stamp) {
		w.stamp = feed.stamp
	}
	w.log("ok servers=%d tries=%d feed_stamp=%s %s", len(feed.rows), feed.tries, feed.stamp.In(now.Location()).Format(time.TimeOnly), status)
}
