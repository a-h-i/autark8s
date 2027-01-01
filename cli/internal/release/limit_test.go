// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package release_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

func TestARequestOverGitHubsLimitSaysWhenToTryAgainAndHowToRaiseIt(t *testing.T) {
	release.ShortenLimits(t, time.Second, 2*time.Second)
	reset := time.Date(2026, time.December, 24, 12, 34, 1, 0, time.Local)
	const at = "try again after 12:35"
	for name, c := range map[string]struct{ remaining, token, want string }{
		"over it without a token":    {"0", "", "403 Forbidden: its limit on requests is reached; " + at + ", or set GITHUB_TOKEN to a GitHub token, which has a higher limit"},
		"over it with a token":       {"0", "example-token", "403 Forbidden: its limit on requests is reached; " + at},
		"refused for another reason": {"12", "", "403 Forbidden"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", c.token)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", c.remaining)
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
				w.WriteHeader(http.StatusForbidden)
			}))
			defer server.Close()
			if _, err := (release.GitHub{API: server.URL}).List(); err == nil || !strings.HasSuffix(err.Error(), "GitHub answered "+c.want) {
				t.Errorf("error %v, want it to end in %q", err, c.want)
			}
		})
	}
}
