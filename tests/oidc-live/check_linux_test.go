// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/tests/harness"
)

func TestOnlyAProductTimeoutWithItsRecordedFailurePasses(t *testing.T) {
	r := harness.Result{Log: "example", Status: 1, Stderr: `{"error":{"message":"context deadline exceeded"}}`}
	line := "the start of namespace oidc-live-a's OIDC service failed: the OIDC service did not answer"
	for _, tc := range []struct {
		duration               time.Duration
		err                    error
		text, state, log, want string
	}{
		{75 * time.Second, nil, r.Stderr, "failed", line, ""},
		{75 * time.Second, context.DeadlineExceeded, r.Stderr, "failed", line, "context deadline exceeded"},
		{75 * time.Second, nil, "network missing", "failed", line, "missing expected reason: context deadline exceeded"},
		{2 * time.Second, nil, r.Stderr, "failed", line, "request ended before the 75 second limit"},
		{75 * time.Second, nil, r.Stderr, "running", line, "OIDC service not listed as failed"},
		{75 * time.Second, nil, r.Stderr, "failed", "", "engine did not log the OIDC start failure"},
	} {
		r.Err = tc.err
		r.Stderr = tc.text
		checkReason(t, timeoutEvidence(r, tc.duration, tc.state, tc.log), tc.want)
	}
}

func checkReason(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" && err == nil {
		return
	}
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

func TestOnlyTheNamedUsersClaimsPassAndNeverPrintTheToken(t *testing.T) {
	raw := `{"token":"private","claims":{"preferred_username":"alice","sub":"alice","roles":["admin","developer"],"email":"alice@example.com","email_verified":true,"azp":"ok"}}`
	token, err := claims(raw, "alice")
	if err != nil || token != "private" {
		t.Fatalf("correct claims rejected: %v", err)
	}
	for _, bad := range []string{strings.Replace(raw, "developer", "owner", 1), strings.Replace(raw, "azp", "extra", 1)} {
		_, err = claims(bad, "alice")
		checkReason(t, err, "unexpected claims for alice")
	}
	_, err = claims(`{"token":"private"}`, "alice")
	checkReason(t, err, "incomplete sign-in response")
}

func TestOneGitWarningWithTheRetryCommand(t *testing.T) {
	good := `{"warnings":[{"kind":"git","message":"the Git service's start failed: timeout. To try again, run autark8s-dev service start git --namespace oidc-live-a"}]}`
	checkReason(t, warning(good), "")
	for _, bad := range []string{`{}`, good[:15], strings.Replace(good, "git", "oidc", 1), strings.Replace(good, "oidc-live-a", "other", 1), strings.Replace(good, "]", ",{}]", 1)} {
		checkReason(t, warning(bad), "expected only a Git start warning naming its retry command")
	}
}

func TestConnectionControlMustReachTheOtherListener(t *testing.T) {
	checkReason(t, connections("connections by the address they came to: map[127.0.0.1:1]"), "")
	for _, bad := range []string{"", "connections by the address they came to: map[]", "connections by the address they came to: map[127.0.0.1:1 198.51.100.1:1]"} {
		checkReason(t, connections(bad), "expected only the loopback connection")
	}
}

func TestSecretsAreRecognizedWithoutEchoingTheValue(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"clean", ""}, {"", "no evidence to scan"}, {"prefix-private-suffix", "credential exposed"},
	} {
		checkReason(t, clean(tc.raw, []string{"private"}), tc.want)
	}
}

func TestMissingToolStopsObservationAtOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := harness.Wait(ctx, time.Millisecond, func(context.Context) harness.Answer { return observe(harness.Result{Err: harness.ErrMissingTool}) })
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("retried missing executable")
	}
	checkReason(t, err, "could not ask: command could not start: executable missing")
}

func TestLossOfDNSCannotProveRemoval(t *testing.T) {
	for _, tc := range []struct {
		diagnostic string
		ok         bool
	}{
		{"example: resolve call failed: 'example' not found", true},
		{"example: resolve call failed: No appropriate name servers or networks", false},
		{"example: service not found", false},
		{"", false},
	} {
		got := removedName(harness.Result{Log: "example", Status: 1, Stderr: tc.diagnostic}, "example")
		if got != tc.ok {
			t.Errorf("%q gave removed=%t, want %t", tc.diagnostic, got, tc.ok)
		}
	}
}

func TestObserverMustSeeExactlyTwoNewPorts(t *testing.T) {
	for _, tc := range []struct {
		ports []string
		ok    bool
	}{
		{[]string{"53", "8443", "8444"}, true},
		{[]string{"53", "8444"}, false},
		{[]string{"53", "8443", "8444", "8445"}, false},
	} {
		if got := gatewayPorts([]string{"53"}, tc.ports); got != tc.ok {
			t.Errorf("%v gave accepted=%t, want %t", tc.ports, got, tc.ok)
		}
	}
	if gatewayPorts(nil, []string{"8443", "8444"}) {
		t.Error("empty observation passed as a baseline")
	}
}

func TestDiscoveryRequiresCorrectIssuer(t *testing.T) {
	if !discovery(`{"issuer":"` + issuer(a) + `"}`) {
		t.Fatal("correct issuer rejected")
	}
	for _, bad := range []string{"", "{}", `{"issuer":"` + issuer(b) + `"}`} {
		if discovery(bad) {
			t.Errorf("accepted wrong discovery: %s", bad)
		}
	}
}

func TestEmptyOrInvalidSelectionsCannotTouchAnEngine(t *testing.T) {
	for _, mode := range []string{"", "pro", "test", "cleanup now"} {
		if validMode(mode) {
			t.Errorf("accepted unknown mode %q", mode)
		}
	}
	if !validMode("cleanup") || !validMode("prove") {
		t.Error("missing live entry point")
	}
}

func TestMissingProofInputNamesTheVariable(t *testing.T) {
	for _, name := range []string{"engine_socket", "state", "engined", "group", "activate", "module", "logs", "cli_bin", "image", "server_description", "anchor", "dns_image", "observer", "began"} {
		t.Run(name, func(t *testing.T) {
			_, err := readConfig(func(k string) (string, bool) {
				if k == name {
					return "", false
				}
				if k == "activate" {
					return "--now", true
				}
				return "available", true
			})
			checkReason(t, err, "missing "+name)
		})
	}
}

func TestActivationMayWaitForFirstRequest(t *testing.T) {
	_, err := readConfig(func(k string) (string, bool) {
		if k == "activate" {
			return "", true
		}
		return "available", true
	})
	if err != nil {
		t.Fatal(err)
	}
}
