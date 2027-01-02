// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/tests/cluster"
	"github.com/a-h-i/autark8s/tests/harness"
)

type stream struct {
	running func() bool
	client  *http.Client
	url     string
	log     io.Writer
	mu      sync.Mutex
	end     string
}

// Hold the reader at the marker even if the watch beats the annotation response.
func (s *stream) mark(write func() (string, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, err := write()
	if err != nil {
		return err
	}
	if version == "" {
		return errors.New("empty marker version")
	}
	s.end = version
	return nil
}

func (s *stream) reached(version string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return version == s.end
}

func (s *stream) watch(ctx context.Context, w *cluster.NodeWatch, delay time.Duration) error {
	return harness.Wait(ctx, delay, func(ctx context.Context) harness.Answer {
		if !s.running() {
			return harness.Permanent("kubectl proxy exited")
		}
		err := s.read(ctx, w)
		if errors.Is(err, cluster.ErrRetryWatch) {
			return harness.CouldNotAsk(err.Error())
		}
		if err != nil {
			return harness.Permanent(err.Error())
		}
		return harness.Yes()
	})
}

func (s *stream) read(ctx context.Context, w *cluster.NodeWatch) error {
	query := "?watch=true&allowWatchBookmarks=true&timeoutSeconds=60&resourceVersion=" + url.QueryEscape(w.Version())
	req, err := http.NewRequestWithContext(ctx, "GET", s.url+query, nil)
	if err != nil {
		return errors.New("invalid node watch URL")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return cluster.ErrRetryWatch
	}
	defer res.Body.Close()
	if res.StatusCode == 410 {
		return errors.New("node watch expired, outage history incomplete")
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("%w: HTTP %d", cluster.ErrRetryWatch, res.StatusCode)
	}
	dec := json.NewDecoder(res.Body)
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			var bad *json.SyntaxError
			if errors.As(err, &bad) {
				return errors.New("malformed watch stream")
			}
			return cluster.ErrRetryWatch
		}
		if _, err := s.log.Write(append(raw, '\n')); err != nil {
			return errors.New("cannot save node watch")
		}
		if err := w.Observe(raw); err != nil {
			return err
		}
		if s.reached(w.Version()) {
			return nil
		}
	}
}

func (s *stream) markUntil(ctx context.Context, delay time.Duration, write func() (string, error)) error {
	return harness.Wait(ctx, delay, func(context.Context) harness.Answer {
		if !s.running() {
			return harness.Permanent("kubectl proxy exited")
		}
		if err := s.mark(write); err != nil {
			if errors.Is(err, harness.ErrMissingTool) {
				return harness.Permanent(err.Error())
			}
			return harness.CouldNotAsk(err.Error())
		}
		return harness.Yes()
	})
}
