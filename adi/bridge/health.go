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

// Drivers answers /drivers, a line per provider on whether its driver answers, and /drivers/<provider>.
func Drivers(providers map[string]*provider) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /drivers", func(w http.ResponseWriter, r *http.Request) {
		problems := checkAll(r.Context(), providers, healthTimeout, health)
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
		ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
		defer cancel()
		if err := health(p, ctx); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintln(w, "ok")
	})
	return mux
}

// health checks the provider's driver, however often it has answered before.
func health(p *provider, ctx context.Context) error {
	_, err := p.check(ctx)
	return err
}
