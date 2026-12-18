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

// healthTimeout bounds how long a health check waits for each driver: less than a probe's 1 second.
const healthTimeout = 500 * time.Millisecond

// Health answers the probes. /healthz succeeds while the bridge serves, with a line per provider that says whether its
// driver answers; /healthz/<provider> fails while that provider's driver doesn't.
func Health(providers map[string]*provider) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		problems := checkAll(r.Context(), providers)
		for _, name := range slices.Sorted(maps.Keys(providers)) {
			state := "ok"
			if problems[name] != nil {
				state = problems[name].Error()
			}
			_, _ = fmt.Fprintf(w, "%s: %s\n", name, state)
		}
	})
	mux.HandleFunc("GET /healthz/{provider}", func(w http.ResponseWriter, r *http.Request) {
		p := providers[r.PathValue("provider")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
		defer cancel()
		if _, err := p.check(ctx); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintln(w, "ok")
	})
	return mux
}

// checkAll checks every provider's driver at once, and gives each one's problem, or nil.
func checkAll(ctx context.Context, providers map[string]*provider) map[string]error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(providers))
	for name, p := range providers {
		go func() {
			_, err := p.check(ctx)
			results <- result{name, err}
		}()
	}
	problems := map[string]error{}
	for range providers {
		r := <-results
		problems[r.name] = r.err
	}
	return problems
}
