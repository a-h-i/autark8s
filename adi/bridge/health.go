// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"
)

// healthTimeout bounds how long /drivers waits for each driver.
const healthTimeout = 500 * time.Millisecond

// Health answers the probes on /healthz, which succeeds while the bridge serves, whatever its drivers do. /drivers has a
// line per provider that says whether its driver answers, and /drivers/<provider> fails while that one doesn't.
func Health(providers map[string]*provider) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("GET /drivers", func(w http.ResponseWriter, r *http.Request) {
		problems := checkAll(r.Context(), providers)
		for _, name := range slices.Sorted(maps.Keys(providers)) {
			state := "ok"
			if problems[name] != nil {
				state = problems[name].Error()
			}
			_, _ = fmt.Fprintf(w, "%s: %s\n", name, state)
		}
	})
	mux.HandleFunc("GET /drivers/{provider}", func(w http.ResponseWriter, r *http.Request) {
		p := providers[r.PathValue("provider")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		if err := p.health(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintln(w, "ok")
	})
	return mux
}

// checkAll checks every provider's driver at once, and gives each one's problem, or nil.
func checkAll(ctx context.Context, providers map[string]*provider) map[string]error {
	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(providers))
	for name, p := range providers {
		go func() {
			results <- result{name, p.health(ctx)}
		}()
	}
	problems := map[string]error{}
	for range providers {
		r := <-results
		problems[r.name] = r.err
	}
	return problems
}

// health checks the provider's driver within healthTimeout.
func (p *provider) health(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	_, err := p.check(ctx)
	return err
}
