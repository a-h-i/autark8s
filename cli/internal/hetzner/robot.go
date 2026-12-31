// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package hetzner compares project hosts with Robot's inventory.
package hetzner

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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
	if ctx.Err() != nil {
		return robot{}, ctx.Err()
	}
	if err != nil {
		// The error quotes what sops printed.
		return robot{}, errors.New("cannot read " + account + " with sops: check that your age key opens it and that it is a mapping of strings")
	}
	if values["username"] == "" || values["password"] == "" {
		return robot{}, errors.New("no Robot username or password in " + account)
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
	if isAbsent(err, "SERVER_NOT_FOUND") {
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

type rejection struct {
	error
	status     int
	code       string
	wellFormed bool // the body is an error object, and a NOT_FOUND in it repeats the status
}

func (r rejection) is(status int, code string) bool { return r.status == status && r.code == code }

// isAbsent says whether err is a well-formed 404 with the code: Robot has nothing at that path.
func isAbsent(err error, code string) bool {
	var refused rejection
	return errors.As(err, &refused) && refused.wellFormed && refused.is(http.StatusNotFound, code)
}

const robotHost = "robot-ws.your-server.de"

// transportCause names why no whole reply came, in words that quote neither the request nor the reply.
func transportCause(err error) string {
	var name *net.DNSError
	var certificate *tls.CertificateVerificationError
	var dial *net.OpError
	switch {
	case errors.Is(err, context.Canceled):
		return "interrupted"
	case errors.As(err, &name):
		return "cannot resolve " + robotHost
	case errors.As(err, &certificate):
		return "the certificate of " + robotHost + " is not trusted"
	case os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.As(err, &dial) && dial.Op == "dial":
		return "cannot connect to " + robotHost
	}
	return "the connection broke"
}

func (r robot) get(ctx context.Context, path string, target any) error {
	return r.request(ctx, http.MethodGet, path, nil, target)
}

func (r robot) request(ctx context.Context, method, path string, bodyReader io.Reader, target any) error {
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+robotHost+path, bodyReader)
	if err != nil {
		return err
	}
	if method == http.MethodPost || method == http.MethodDelete {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.SetBasicAuth(r.user, r.password)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Robot %s %s failed: %s", method, path, transportCause(err))
	}
	defer resp.Body.Close()
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("cannot read Robot %s: %s", path, transportCause(err))
	}
	if len(body) > limit {
		return fmt.Errorf("cannot read Robot %s: the reply is over 8 MiB", path)
	}
	if !succeeded(method, path, target != nil, resp.StatusCode) {
		return refusal(method, path, resp.StatusCode, body)
	}
	if target == nil {
		if len(body) != 0 {
			return fmt.Errorf("unexpected Robot response for %s", path)
		}
		return nil
	}
	if json.Unmarshal(body, target) != nil {
		return fmt.Errorf("invalid Robot response for %s", path)
	}
	return nil
}

// succeeded says whether the status is what Robot answers with when it did what was asked; reads says that the caller reads the reply.
func succeeded(method, path string, reads bool, status int) bool {
	created := method == http.MethodPost && status == http.StatusCreated
	switch {
	case !reads:
		return status == http.StatusOK || status == http.StatusNoContent || created
	case method == http.MethodPost && path == "/key":
		return created
	case method == http.MethodPost && path == "/vswitch":
		return status == http.StatusOK || created
	}
	return status == http.StatusOK
}

// refusal is the error for a reply that is no success, with Robot's code when it is a known one; a 4xx is a rejection.
func refusal(method, path string, code int, body []byte) error {
	var failure struct {
		Error struct {
			Code   string
			Status int
		}
	}
	status := fmt.Sprintf("%d %s", code, http.StatusText(code))
	wellFormed := json.Unmarshal(body, &failure) == nil
	if reason := failure.Error.Code; wellFormed {
		wellFormed = reason != "NOT_FOUND" || failure.Error.Status == code
		switch reason {
		case "VSWITCH_IN_PROCESS", "CONFLICT", "VSWITCH_LIMIT_REACHED", "VSWITCH_NOT_AVAILABLE", "VSWITCH_VLAN_NOT_UNIQUE", "VSWITCH_SERVER_LIMIT_REACHED", "VSWITCH_PER_SERVER_LIMIT_REACHED",
			"UNAUTHORIZED", "FORBIDDEN", "RATE_LIMIT_EXCEEDED", "SERVER_NOT_FOUND",
			"BOOT_NOT_AVAILABLE", "RESCUE_NOT_AVAILABLE", "NOT_FOUND",
			"BOOT_ACTIVATION_FAILED", "BOOT_DEACTIVATION_FAILED", "RESET_NOT_AVAILABLE", "RESET_MANUAL_ACTIVE", "RESET_FAILED",
			"KEY_ALREADY_EXISTS", "KEY_CREATE_FAILED", "INVALID_INPUT", "INTERNAL_ERROR", "SERVICE_UNAVAILABLE":
			status += " (" + reason + ")"
		}
	}
	err := fmt.Errorf("Robot %s %s: %s", method, path, status)
	if code >= 400 && code < 500 {
		return rejection{error: err, status: code, code: failure.Error.Code, wellFormed: wellFormed}
	}
	return err
}

func (r robot) rescue(ctx context.Context, id int) (string, error) {
	var result struct{ Rescue struct{ Active *bool } }
	err := r.get(ctx, rescuePath(id), &result)
	var refused rejection
	if errors.As(err, &refused) && (refused.is(http.StatusNotFound, "BOOT_NOT_AVAILABLE") || refused.is(http.StatusNotFound, "RESCUE_NOT_AVAILABLE")) {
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
