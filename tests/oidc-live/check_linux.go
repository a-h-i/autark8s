// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

func timeoutEvidence(r harness.Result, d time.Duration, state, log string) error {
	if err := r.Expect(1, "context deadline exceeded"); err != nil {
		return err
	}
	if d < 74*time.Second {
		return errors.New("request ended before the 75 second limit")
	}
	if state != "failed" {
		return errors.New("OIDC service not listed as failed")
	}
	if !strings.Contains(log, "the start of namespace oidc-live-a's OIDC service failed: ") {
		return errors.New("engine did not log the OIDC start failure")
	}
	return nil
}

func claims(raw, user string) (string, error) {
	var sign struct {
		Token  string
		Claims map[string]any
	}
	if json.Unmarshal([]byte(raw), &sign) != nil || sign.Token == "" || sign.Claims == nil {
		return "", errors.New("incomplete sign-in response")
	}
	delete(sign.Claims, "azp")
	delete(sign.Claims, "tid")
	want := map[string]any{"sub": user, "preferred_username": user}
	switch user {
	case "alice":
		want["roles"] = []any{"admin", "developer"}
		want["email"] = "alice@example.com"
		want["email_verified"] = true
	case "bob":
		want["roles"] = []any{"developer"}
	case "dave":
		want["roles"] = []any{"viewer"}
	}
	if !reflect.DeepEqual(sign.Claims, want) {
		return "", errors.New("unexpected claims for " + user)
	}
	return sign.Token, nil
}

func warning(raw string) error {
	var report struct {
		Warnings []struct{ Kind, Message string }
	}
	if json.Unmarshal([]byte(raw), &report) == nil && len(report.Warnings) == 1 {
		w := report.Warnings[0]
		if w.Kind == "git" && strings.HasPrefix(w.Message, "the Git service's start failed: ") && strings.HasSuffix(w.Message, "autark8s-dev service start git --namespace oidc-live-a") {
			return nil
		}
	}
	return errors.New("expected only a Git start warning naming its retry command")
}

func connections(raw string) error {
	if !strings.HasSuffix(strings.TrimSpace(raw), "connections by the address they came to: map[127.0.0.1:1]") {
		return errors.New("expected only the loopback connection")
	}
	return nil
}

func clean(raw string, parts []string) error {
	if raw == "" {
		return errors.New("no evidence to scan")
	}
	for _, part := range parts {
		if strings.Contains(raw, part) {
			return errors.New("credential exposed")
		}
	}
	return nil
}

func observe(r harness.Result) harness.Answer {
	if errors.Is(r.Err, harness.ErrMissingTool) {
		return harness.Permanent(r.Err.Error())
	}
	if err := r.Expect(0, ""); err != nil {
		return harness.CouldNotAsk(err.Error())
	}
	return harness.Yes()
}

func removedName(r harness.Result, name string) bool {
	if !strings.Contains(r.Stderr, name+": resolve call failed:") {
		return false
	}
	for _, reason := range []string{"'" + name + "' not found", "NXDOMAIN", "does not have any RR"} {
		if r.Expect(1, reason) == nil {
			return true
		}
	}
	return false
}

func gatewayPorts(before, after []string) bool {
	var added []string
	for _, port := range after {
		if !slices.Contains(before, port) {
			added = append(added, port)
		}
	}
	return len(before) > 0 && slices.Equal(added, []string{"8443", "8444"})
}

func validMode(mode string) bool { return mode == "prove" || mode == "cleanup" }
