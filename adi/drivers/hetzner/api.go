// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type api struct {
	http         *http.Client
	token, agent string
}

func refuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

type action struct {
	ID     int64
	Status string
	Error  struct{ Code string }
}

func (a api) call(ctx context.Context, method, path string, body, out any) error {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return sdk.Errorf(sdk.Internal, "cannot encode Hetzner request")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.hetzner.cloud/v1/zones"+path, &buf)
	if err != nil {
		return sdk.Errorf(sdk.InvalidArgument, "invalid Hetzner request path")
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("User-Agent", a.agent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return sdk.Errorf(sdk.Unavailable, "Hetzner %s %s did not answer", method, path)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 300 {
		var refusal struct{ Error struct{ Code string } }
		_ = json.Unmarshal(data, &refusal)
		if _, create := body.(rrset); create && resp.StatusCode == 409 && refusal.Error.Code == "conflict" {
			return sdk.Errorf(sdk.Conflict, "Hetzner reported a conflict creating a set at %s", path)
		}
		return refused(resp.StatusCode, refusal.Error.Code, resp.Header, path)
	}
	if err != nil || json.Unmarshal(data, out) != nil {
		return sdk.Errorf(sdk.Unavailable, "incomplete Hetzner reply to %s %s", method, path)
	}
	return nil
}

func refused(status int, code string, headers http.Header, path string) *sdk.Error {
	switch {
	case code == "protected":
		return sdk.Errorf(sdk.Conflict, "lift protection at Hetzner before changing %s", path)
	case code == "resource_limit_exceeded":
		return sdk.Errorf(sdk.Internal, "Hetzner resource limit reached for %s, check the project quota", path)
	case code == "maintenance" || code == "locked" || code == "service_error" || code == "unavailable" || code == "conflict":
		return sdk.Errorf(sdk.Unavailable, "Hetzner temporarily refused %s (%s)", path, code)
	case status == 429 || code == "rate_limit_exceeded":
		if delay := headers.Get("Retry-After"); delay != "" {
			return sdk.Errorf(sdk.Unavailable, "Hetzner rate limit, Retry-After: %s", delay)
		}
		if reset := headers.Get("RateLimit-Reset"); reset != "" {
			return sdk.Errorf(sdk.Unavailable, "Hetzner rate limit, RateLimit-Reset: %s", reset)
		}
		return sdk.Errorf(sdk.Unavailable, "Hetzner rate limit")
	case status == 0:
		return sdk.Errorf(sdk.Internal, "Hetzner could not complete the change to %s", path)
	case status == 401:
		return sdk.Errorf(sdk.Unauthenticated, "Hetzner rejected the API token")
	case status == 403:
		return sdk.Errorf(sdk.PermissionDenied, "use a Read & Write token for the Hetzner DNS project")
	case status == 404:
		return sdk.Errorf(sdk.NotFound, "Hetzner cannot find %s", path)
	case status == 423 || status >= 500:
		return sdk.Errorf(sdk.Unavailable, "Hetzner temporarily refused %s (HTTP %d)", path, status)
	case status == 409 || code == "uniqueness_error":
		return sdk.Errorf(sdk.Conflict, "Hetzner already holds a conflicting resource at %s", path)
	case status == 400 || status == 422:
		return sdk.Errorf(sdk.InvalidArgument, "Hetzner refused the request for %s (HTTP %d)", path, status)
	}
	return sdk.Errorf(sdk.Internal, "unexpected Hetzner response for %s (HTTP %d)", path, status)
}

type mutation struct {
	method, path string
	body         any
}

func (a api) change(ctx context.Context, m mutation) error {
	pending := map[int64]string{}
	if err := a.start(ctx, m, pending); err != nil {
		return err
	}
	return a.wait(ctx, pending)
}

func (a api) start(ctx context.Context, m mutation, pending map[int64]string) error {
	var reply struct{ Action action }
	if err := a.call(ctx, m.method, m.path, m.body, &reply); err != nil {
		return err
	}
	if reply.Action.ID <= 0 {
		return sdk.Errorf(sdk.Unavailable, "missing Hetzner action for %s", m.path)
	}
	pending[reply.Action.ID] = m.path
	return reply.Action.check(pending)
}

func (act action) check(pending map[int64]string) error {
	path, ok := pending[act.ID]
	if !ok {
		return sdk.Errorf(sdk.Unavailable, "mismatched Hetzner action %d", act.ID)
	}
	switch act.Status {
	case "error":
		code := act.Error.Code
		failure := refused(0, code, nil, path)
		return sdk.Errorf(failure.Code, "Hetzner action %d failed (%s): %s", act.ID, code, failure.Message)
	case "success":
		delete(pending, act.ID)
	case "running":
	default:
		return sdk.Errorf(sdk.Unavailable, "unknown status for Hetzner action %d", act.ID)
	}
	return nil
}

func (a api) wait(ctx context.Context, pending map[int64]string) error {
	for pause := time.Second; len(pending) > 0; pause = min(2*pause, 2*time.Second) {
		select {
		case <-ctx.Done():
			return sdk.Errorf(sdk.Unavailable, "Hetzner still has %d running actions", len(pending))
		case <-time.After(pause):
		}
		params := url.Values{}
		for id := range pending {
			params.Add("id", strconv.FormatInt(id, 10))
		}
		var reply struct{ Actions []action }
		if err := a.call(ctx, "GET", "/actions?"+params.Encode(), nil, &reply); err != nil {
			return err
		}
		if len(reply.Actions) != len(pending) {
			return sdk.Errorf(sdk.Unavailable, "incomplete Hetzner action list")
		}
		for _, act := range reply.Actions {
			if err := act.check(pending); err != nil {
				return err
			}
		}
	}
	return nil
}
