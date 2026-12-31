// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func requireRescueHistory(t *testing.T, f *rescueRobot, want ...string) {
	t.Helper()
	if !slices.Equal(f.history, want) {
		t.Fatalf("requests %v, want %v", f.history, want)
	}
}

func TestRescueConfirmation(t *testing.T) {
	for _, mode := range []string{"wrapped", "bare", "metadata", "upper wrapped", "upper bare", "duplicate", "case duplicate", "non-string", "no fingerprint", "ambiguous", "missing", "invalid", "unwrapped", "no reset"} {
		t.Run(mode, func(t *testing.T) {
			f := readyRescue(t)
			a, b := f.admins[0].fp, f.admins[1].fp
			wrap := func(fp string) map[string]any { return map[string]any{"key": map[string]string{"fingerprint": fp}} }
			keys := []any{wrap(b), wrap(a)}
			args := []string{rescueIP, "--apply", "--reset"}
			switch mode {
			case "bare":
				keys = []any{a, b}
			case "metadata":
				keys[0] = map[string]any{"key": map[string]any{"fingerprint": b, "name": "raw-sentinel", "type": "RSA", "size": 2048, "data": f.admins[1].data}}
			case "upper wrapped":
				keys[0] = wrap(strings.ToUpper(b))
			case "upper bare":
				keys = []any{strings.ToUpper(a), strings.ToUpper(b)}
			case "case duplicate":
				keys[1] = strings.ToUpper(b)
			case "non-string":
				keys[0] = map[string]any{"key": map[string]any{"fingerprint": []string{b}}}
			case "no fingerprint":
				keys[0] = map[string]any{"key": map[string]string{"name": b}}
			case "duplicate":
				keys[1] = b
			case "ambiguous":
				keys[0].(map[string]any)["fingerprint"] = a
			case "missing":
				keys[0] = map[string]any{"key": nil}
			case "invalid":
				keys[0] = wrap("invalid")
			case "unwrapped":
				keys[0] = map[string]string{"fingerprint": b}
			case "no reset":
				args = args[:2]
				keys = nil
			}
			f.activation["authorized_key"] = keys
			ok := slices.Contains([]string{"wrapped", "bare", "metadata", "upper wrapped", "upper bare"}, mode)
			out := f.invoke(ok, args...)
			if strings.Contains(out, f.admins[1].data) {
				t.Error("Robot key data exposed")
			}
			history := []string{"GET /server", "GET /key", activateRescue}
			if ok {
				history = append(history, resetRescue)
			} else {
				keyReport(t, out, uncertainRescue)
			}
			requireRescueHistory(t, f, history...)
		})
	}
}

type rescueResponse struct {
	*rescueRobot
	at     string
	status int
	code   string
}

func (f rescueResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Idempotency-Key") != "" || req.Header.Get("X-Idempotency-Key") != "" {
		f.t.Error("unexpected idempotency header")
	}
	resp, err := f.rescueRobot.RoundTrip(req)
	if err != nil || req.Method+" "+req.URL.Path != f.at {
		return resp, err
	}
	resp.StatusCode = f.status
	if f.status == http.StatusCreated {
		return resp, nil
	}
	resp.Body.Close()
	resp.Header.Set("Location", "/unexpected")
	body := fmt.Sprintf(`{"error":{"code":%q,"message":"raw-sentinel"}}`, f.code)
	if f.status == 200 {
		body = f.code
	}
	resp.Body = io.NopCloser(strings.NewReader(body))
	return resp, nil
}

func TestRescueWriteBoundaries(t *testing.T) {
	for _, tc := range []struct {
		at           string
		status       int
		code, report string
	}{
		{activateRescue, 404, "BOOT_NOT_AVAILABLE", "refused"},
		{activateRescue, 500, "BOOT_ACTIVATION_FAILED", uncertainRescue},
		{cancelRescue, 500, "BOOT_DEACTIVATION_FAILED", uncertainRescue},
		{resetRescue, 409, "RESET_MANUAL_ACTIVE", "may still reboot"},
		{resetRescue, 404, "RESET_NOT_AVAILABLE", "refused"},
		{resetRescue, 500, "RESET_FAILED", uncertainRescue},
		{activateRescue, 307, "", uncertainRescue}, {resetRescue, 308, "", uncertainRescue}, {cancelRescue, 302, "", uncertainRescue},
		{activateRescue, 201, "", uncertainRescue},
		{cancelRescue, 200, `{"rescue":{"server_number":101,"server_ip":"198.51.100.10"}}`, uncertainRescue},
		{resetRescue, 200, `{"reset":{"server_ip":"198.51.100.11","type":"hw"}}`, uncertainRescue},
		{resetRescue, 200, `{"reset":{"server_ip":"198.51.100.10","type":"sw"}}`, uncertainRescue},
		{resetRescue, 200, `{"reset":{"server_ip":"198.51.100.10","type":"sw","type":"hw"}}`, uncertainRescue},
		{resetRescue, 200, `{"reset":{"server_ip":"198.51.100.10","server_number":222,"type":"hw"}}`, uncertainRescue},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.at, tc.status), func(t *testing.T) {
			f := readyRescue(t)
			http.DefaultTransport = rescueResponse{f, tc.at, tc.status, tc.code}
			args := []string{rescueIP, "--apply", "--reset"}
			want := []string{"GET /server", "GET /key", activateRescue}
			if tc.at == cancelRescue {
				args[2] = "--off"
				want = []string{"GET /server", cancelRescue}
			}
			if tc.at == resetRescue {
				want = append(want, resetRescue)
			}
			out := f.invoke(false, args...)
			keyReport(t, out, tc.report)
			if tc.status >= 400 {
				keyReport(t, out, tc.code)
			}
			requireRescueHistory(t, f, want...)
		})
	}
}

func TestRescueOffInvalidAdmin(t *testing.T) {
	f := readyRescue(t)
	writeFile(t, "autark8s.yaml", strings.Replace(projectFile(t, f.root), f.admins[0].data, "bad key", 1))
	f.invoke(true, rescueIP, "--off", "--apply")
	requireRescueHistory(t, f, "GET /server", cancelRescue)
}

func TestRescueHostKeyDisplay(t *testing.T) {
	f := readyRescue(t)
	valid := "SHA256:" + strings.Repeat("a", 43)
	f.activation["host_key"] = []string{valid, f.admins[0].data + " raw-sentinel", "SHA256:" + strings.Repeat("x", 42) + "!", "SHA256:" + strings.Repeat("b", 44)}
	out := f.invoke(true, rescueIP, "--apply")
	keyReport(t, out, "independently: "+valid, "(?s)(independently: SHA256:.*){2}", "unsupported")
	if strings.Contains(out, "xxxx") || strings.Contains(out, "bbbb") || strings.Contains(out, f.admins[0].data) {
		t.Error("unvalidated host key display")
	}
}

func TestRescueInvalidRecords(t *testing.T) {
	for _, mode := range []string{"duplicate number", "invalid file", "invalid ID", "missing IP", "non-Hetzner"} {
		t.Run(mode, func(t *testing.T) {
			f := readyRescue(t)
			switch mode {
			case "duplicate number":
				f.servers = append(f.servers, nameServer{101, "192.0.2.9", "old"})
			case "invalid file":
				writeFile(t, "topology/hosts/node.yaml", "name: node\n")
			case "invalid ID":
				f.host("node", rescueIP, -1)
			case "missing IP":
				f.servers[0].ip = ""
			case "non-Hetzner":
				writeFile(t, "topology/hosts/node.yaml", "name: node\nregion: home.local\naddress: "+rescueIP+"\n"+hostRest)
			}
			f.invoke(false, rescueIP, "--off", "--apply")
			f.expect()
		})
	}
}

func TestRescueMalformedActivation(t *testing.T) {
	f := readyRescue(t)
	f.activation["os"] = []string{"linux"}
	out := f.invoke(false, rescueIP, "--reset", "--apply")
	keyReport(t, out, "invalid Robot confirmation", uncertainRescue)
	requireRescueHistory(t, f, "GET /server", "GET /key", activateRescue)
}

func TestRescueHistoryPartialEvidence(t *testing.T) {
	f := newLastRescue(t)
	f.record["os"] = "raw-sentinel"
	f.record["boot_time"] = "2026-02-31 01:02:03"
	f.keys[0]["fingerprint"] = lastFingerprint("ED25519") + "\r"
	f.keys[1]["type"] = "raw-sentinel"
	out := f.read(rescueIP, true)
	keyReport(t, out, "OS: unavailable", "boot time: unavailable", "fingerprints unavailable", "ECDSA.*SHA256:")
	if strings.Contains(out, lastFingerprint("ED25519")) || strings.Contains(out, lastFingerprint("RSA")) {
		t.Fatal("displayed invalid host evidence")
	}
}

func TestRescueLastSuggestion(t *testing.T) {
	for _, mode := range []string{"preview", "activate", "refused", "lost", "reset"} {
		t.Run(mode, func(t *testing.T) {
			f := readyRescue(t)
			f.host("node", rescueIP, 101)
			args := []string{"node"}
			want := []string{"GET /server", "GET /key"}
			if mode != "preview" {
				args = append(args, "--apply")
				want = append(want, activateRescue)
			}
			if mode != "activate" {
				args = append(args, "--reset")
			}
			if mode == "refused" || mode == "lost" {
				f.failAt = resetRescue
				f.failure = mode
			}
			if mode != "activate" && mode != "preview" {
				want = append(want, resetRescue)
			}
			out := f.invoke(f.failAt == "", args...)
			requireRescueHistory(t, f, want...)
			if mode == "reset" {
				if !strings.Contains(out, "autark8s hetzner host rescue "+rescueIP+" --last") {
					t.Fatal("missing IP history command")
				}
			} else if strings.Contains(out, "--last") {
				t.Fatal("suggested history without accepted reset")
			}
		})
	}
}

func TestRescueHistoryInvalidOS(t *testing.T) {
	f := newLastRescue(t)
	f.record["os"] = []string{"linux"}
	f.record["password"] = "fixture-rescue-password"
	out := f.read(rescueIP, false)
	keyReport(t, out, "invalid Robot rescue history")
}

func TestRescueHistoryFractionalBootTime(t *testing.T) {
	f := newLastRescue(t)
	f.record["boot_time"] = lastBootTime + ".123"
	out := f.read(rescueIP, true)
	keyReport(t, out, "boot time: unavailable")
	checkLastFingerprints(t, out)
}

func TestRescueNamesTheBrokenHostFile(t *testing.T) {
	f := readyRescue(t)
	writeFile(t, "topology/hosts/spare\x1b[2J.yaml", "name: spare\n")
	keyReport(t, f.invoke(false, rescueIP), `"spare\\x1b\[2J" is not a host's name: lower-case letters, digits and dashes, starting with a letter`)
	f.expect()
}

// serverLines are the first line of a preview at rescueIP, by the project's host there.
var serverLines = map[string]string{"": "Server 101 198.51.100.10\n", "node": "Server 101 198.51.100.10 (node)\n"}

func TestRescueShowsTheServerAndItsHostWhenItHasOne(t *testing.T) {
	for host, want := range serverLines {
		f := readyRescue(t)
		if host != "" {
			f.host(host, rescueIP, 101)
		}
		if out := f.invoke(true, rescueIP); !strings.HasPrefix(out, want) {
			t.Errorf("with the host %q, want %q first: %s", host, want, out)
		}
	}
}

func TestResetShowsTheServerAndItsHostWhenItHasOne(t *testing.T) {
	for host, want := range serverLines {
		f := newResetFixture(t)
		if host != "" {
			f.host(host, rescueIP, 101)
		}
		if out := f.runReset(rescueIP, true); !strings.HasPrefix(out, want) {
			t.Errorf("with the host %q, want %q first: %s", host, want, out)
		}
	}
}
