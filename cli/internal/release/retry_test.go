// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package release

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// scripted is a GitHub that gives each request the next answer, and the last one to those after it.
func scripted(t *testing.T, answers ...http.HandlerFunc) (github GitHub, asked *int) {
	t.Helper()
	asked = new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked++
		answers[min(*asked, len(answers))-1](w, r)
	}))
	t.Cleanup(server.Close)
	return GitHub{API: server.URL}, asked
}

func status(code int, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(code)
	}
}

func keys(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ssh_keys": ["a key"]}`)) }

func silent(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

func cutOff(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "100")
	_, _ = w.Write([]byte(`{"ssh_`))
}

func TestAShortFaultOfGitHubIsAskedPast(t *testing.T) {
	ShortenLimits(t, 200*time.Millisecond, 10*time.Second)
	for name, fault := range map[string]http.HandlerFunc{
		"503": status(503), "429": status(429), "no answer": silent, "half an answer": cutOff,
	} {
		t.Run(name, func(t *testing.T) {
			github, asked := scripted(t, fault, fault, keys)
			got, err := github.HostKeys(t.Context())
			if err != nil || len(got) != 1 || *asked != 3 {
				t.Errorf("keys %v after %d requests, error %v; want the third one's", got, *asked, err)
			}
		})
	}
}

func TestGitHubIsGivenUpOnAfterThreeAttempts(t *testing.T) {
	ShortenLimits(t, time.Second, 10*time.Second)
	github, asked := scripted(t, status(503))
	_, err := github.HostKeys(t.Context())
	if _, silent := errors.AsType[Unreachable](err); !silent || *asked != 3 || !strings.HasSuffix(err.Error(), "after 3 attempts: GitHub answered 503 Service Unavailable") {
		t.Errorf("after %d requests: %v", *asked, err)
	}
}

func TestAnAnswerOfGitHubIsNotAskedForAgain(t *testing.T) {
	ShortenLimits(t, time.Second, 10*time.Second)
	for _, code := range []int{400, 401, 403, 404} {
		github, asked := scripted(t, status(code))
		if _, err := github.HostKeys(t.Context()); err == nil || *asked != 1 {
			t.Errorf("%d: asked %d times, error %v", code, *asked, err)
		}
	}
}

func TestGitHubIsLeftAloneForAsLongAsItAsks(t *testing.T) {
	ShortenLimits(t, time.Second, 10*time.Second)
	github, asked := scripted(t, status(429, "Retry-After", "1"), keys)
	began := time.Now()
	if _, err := github.HostKeys(t.Context()); err != nil || *asked != 2 || time.Since(began) < time.Second {
		t.Errorf("asked %d times in %s: %v", *asked, time.Since(began), err)
	}
}

func TestAWaitThatDoesNotFitEndsAtOnceAndSaysWhenToTryAgain(t *testing.T) {
	github, asked := scripted(t, status(429, "Retry-After", "60"))
	began := time.Now()
	_, err := github.HostKeys(t.Context())
	if err == nil || *asked != 1 || time.Since(began) > 10*time.Second || !strings.Contains(err.Error(), "429 Too Many Requests; try again after ") {
		t.Errorf("asked %d times in %s: %v", *asked, time.Since(began), err)
	}
}

func TestACancelEndsTheWaitForGitHub(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	github, _ := scripted(t, status(429, "Retry-After", "30"))
	time.AfterFunc(200*time.Millisecond, cancel)
	began := time.Now()
	if _, err := github.HostKeys(ctx); !errors.Is(err, context.Canceled) || time.Since(began) > 10*time.Second {
		t.Errorf("ended after %s with %v", time.Since(began), err)
	}
}

func TestTheWaitDoublesAndGrowsByUpToHalf(t *testing.T) {
	for _, c := range []struct {
		attempt int
		random  float64
		want    time.Duration
	}{{1, 0, time.Second}, {1, 1, 1500 * time.Millisecond}, {2, 0, 2 * time.Second}, {2, 1, 3 * time.Second}} {
		if got := backoff(c.attempt, c.random); got != c.want {
			t.Errorf("after attempt %d with %v: %s, want %s", c.attempt, c.random, got, c.want)
		}
	}
}
