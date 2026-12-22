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
	"os"
	"path/filepath"
	"strconv"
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

func accountRobot(ctx context.Context, root string) (robot, error) {
	const account = "accounts/hetzner-robot.sops.yaml"
	if info, err := os.Stat(filepath.Join(root, account)); err != nil || !info.Mode().IsRegular() {
		return robot{}, errors.New("missing Robot credentials in " + account)
	}
	env, err := tool.For(root)
	if err != nil {
		return robot{}, err
	}
	values, err := secrets.Values(ctx, env, account)
	if err != nil || values["username"] == "" || values["password"] == "" {
		return robot{}, errors.New("cannot read Robot username and password from " + account)
	}
	return robot{values["username"], values["password"]}, nil
}

func inventory(ctx context.Context, root string) (robot, []server, error) {
	r, err := accountRobot(ctx, root)
	if err != nil {
		return robot{}, nil, err
	}
	servers, err := r.servers(ctx)
	return r, servers, err
}

func (r robot) servers(ctx context.Context) ([]server, error) {
	var rows []struct{ Server server }
	err := r.get(ctx, "/server", &rows)
	if err == noServers {
		return []server{}, nil
	}
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("missing Robot inventory")
	}
	servers := make([]server, len(rows))
	for i, row := range rows {
		s := row.Server
		if s.Number <= 0 || s.Cancelled == nil || (s.IP != "" && topology.CheckIPv4(s.IP) != nil) {
			return nil, errors.New("invalid Robot server")
		}
		servers[i] = s
	}
	return servers, nil
}

var emptyKeyStore = errors.New("Robot has no keys")

type rejection struct {
	error
	status int
	code   string
}

func (r rejection) is(status int, code string) bool { return r.status == status && r.code == code }

var noServers = errors.New("Robot has no servers")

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
	if method == http.MethodPost || method == http.MethodDelete {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.SetBasicAuth(r.user, r.password)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Robot %s %s failed", method, path)
	}
	defer resp.Body.Close()
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return fmt.Errorf("cannot read Robot %s", path)
	}
	want := http.StatusOK
	if method == http.MethodPost && path == "/key" {
		want = http.StatusCreated
	}
	if method == http.MethodPost && path == "/vswitch" && resp.StatusCode == http.StatusCreated {
		want = http.StatusCreated
	}
	created := method == http.MethodPost && resp.StatusCode == http.StatusCreated
	if target == nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || created) {
		if len(body) != 0 {
			return fmt.Errorf("unexpected Robot response for %s", path)
		}
		return nil
	}
	if resp.StatusCode != want {
		var failure struct {
			Error struct {
				Code   string
				Status int
			}
		}
		status := fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		if json.Unmarshal(body, &failure) == nil {
			code := failure.Error.Code
			if method == http.MethodGet && resp.StatusCode == 404 && failure.Error.Status == 404 && code == "NOT_FOUND" {
				switch path {
				case "/key":
					return emptyKeyStore
				case "/vswitch":
					return emptySwitchList
				}
				if id, err := strconv.Atoi(strings.TrimPrefix(path, "/vswitch/")); err == nil && id > 0 && path == switchPath(id) {
					return missingSwitch
				}
			}
			if method == http.MethodGet && path == "/server" && resp.StatusCode == http.StatusNotFound && code == "SERVER_NOT_FOUND" {
				return noServers
			}
			if method == http.MethodGet && resp.StatusCode == http.StatusNotFound && (code == "BOOT_NOT_AVAILABLE" || code == "RESCUE_NOT_AVAILABLE") {
				return unavailable
			}
			switch code {
			case "VSWITCH_IN_PROCESS", "CONFLICT", "VSWITCH_LIMIT_REACHED", "VSWITCH_NOT_AVAILABLE", "VSWITCH_VLAN_NOT_UNIQUE", "VSWITCH_SERVER_LIMIT_REACHED", "VSWITCH_PER_SERVER_LIMIT_REACHED",
				"UNAUTHORIZED", "FORBIDDEN", "RATE_LIMIT_EXCEEDED", "SERVER_NOT_FOUND",
				"BOOT_NOT_AVAILABLE", "RESCUE_NOT_AVAILABLE", "NOT_FOUND",
				"BOOT_ACTIVATION_FAILED", "BOOT_DEACTIVATION_FAILED", "RESET_NOT_AVAILABLE", "RESET_MANUAL_ACTIVE", "RESET_FAILED",
				"KEY_ALREADY_EXISTS", "KEY_CREATE_FAILED", "INVALID_INPUT", "INTERNAL_ERROR", "SERVICE_UNAVAILABLE":
				status += " (" + code + ")"
			}
		}
		err := fmt.Errorf("Robot %s %s: %s", method, path, status)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return rejection{error: err, status: resp.StatusCode, code: failure.Error.Code}
		}
		return err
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
