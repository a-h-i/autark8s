// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package hetzner compares project hosts with Robot's inventory.
package hetzner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

type robot struct{ user, password string }

type server struct {
	Number    int    `json:"server_number"`
	IP        string `json:"server_ip"`
	Name      string `json:"server_name"`
	Product   string
	DC        string
	Status    string
	Cancelled *bool
	Paid      string `json:"paid_until"`
}

func inventory(ctx context.Context, root string) (robot, []server, error) {
	const account = "accounts/hetzner-robot.sops.yaml"
	env, err := tool.For(root)
	if err != nil {
		return robot{}, nil, err
	}
	values, err := secrets.Values(ctx, env, account)
	if err != nil || values["username"] == "" || values["password"] == "" {
		return robot{}, nil, errors.New("cannot read Robot username and password from " + account)
	}
	r := robot{values["username"], values["password"]}
	var rows []struct{ Server server }
	if err := r.get(ctx, "/server", &rows); err != nil {
		return robot{}, nil, err
	}
	if rows == nil {
		return robot{}, nil, errors.New("missing Robot inventory")
	}
	servers := make([]server, len(rows))
	for i, row := range rows {
		s := row.Server
		if s.Number <= 0 || s.Cancelled == nil || (s.IP != "" && topology.CheckIPv4(s.IP) != nil) {
			return robot{}, nil, errors.New("invalid Robot server")
		}
		servers[i] = s
	}
	return r, servers, nil
}

var unavailable = errors.New("Robot rescue unavailable")

func (r robot) get(ctx context.Context, path string, target any) error {
	return r.request(ctx, http.MethodGet, path, nil, target)
}

func (r robot) request(ctx context.Context, method, path string, bodyReader io.Reader, target any) error {
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, method, "https://robot-ws.your-server.de"+path, bodyReader)
	if err != nil {
		return err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.SetBasicAuth(r.user, r.password)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Robot %s %s failed", method, path)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("cannot read Robot %s", path)
	}
	if resp.StatusCode != http.StatusOK {
		var failure struct{ Error struct{ Code string } }
		status := fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		if json.Unmarshal(body, &failure) == nil {
			code := failure.Error.Code
			if resp.StatusCode == http.StatusNotFound && (code == "BOOT_NOT_AVAILABLE" || code == "RESCUE_NOT_AVAILABLE") {
				return unavailable
			}
			switch code {
			case "UNAUTHORIZED", "FORBIDDEN", "RATE_LIMIT_EXCEEDED", "SERVER_NOT_FOUND",
				"BOOT_NOT_AVAILABLE", "RESCUE_NOT_AVAILABLE", "NOT_FOUND",
				"INVALID_INPUT", "INTERNAL_ERROR", "SERVICE_UNAVAILABLE":
				status += " (" + code + ")"
			}
		}
		return fmt.Errorf("Robot %s %s: %s", method, path, status)
	}
	if json.Unmarshal(body, target) != nil {
		return fmt.Errorf("invalid Robot response for %s", path)
	}
	return nil
}

func (r robot) rescue(ctx context.Context, id int) (string, error) {
	var result struct{ Rescue struct{ Active *bool } }
	err := r.get(ctx, fmt.Sprintf("/boot/%d/rescue", id), &result)
	if errors.Is(err, unavailable) {
		return "unknown", nil
	}
	if err != nil {
		return "", err
	}
	if result.Rescue.Active == nil {
		return "unknown", nil
	}
	if *result.Rescue.Active {
		return "armed for the next boot", nil
	}
	return "not armed", nil
}

func (r robot) rename(ctx context.Context, s server, name string) error {
	var result struct{ Server server }
	form := url.Values{"server_name": {name}}
	if err := r.request(ctx, http.MethodPost, fmt.Sprintf("/server/%d", s.Number), strings.NewReader(form.Encode()), &result); err != nil {
		return err
	}
	if result.Server.Number != s.Number || result.Server.IP != s.IP || result.Server.Name != name {
		return errors.New("Robot did not confirm the requested name and server")
	}
	return nil
}
