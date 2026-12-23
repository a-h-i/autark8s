// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package releasetest stands in for the GitHub that package release reads.
package releasetest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// StalledGitHub is a GitHub that never answers, and a context it cancels at its first request; a request that ignores the context fails after 10 seconds.
func StalledGitHub(t *testing.T) (context.Context, release.GitHub) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
			panic(http.ErrAbortHandler)
		}
	}))
	t.Cleanup(server.Close)
	return ctx, release.GitHub{API: server.URL}
}
