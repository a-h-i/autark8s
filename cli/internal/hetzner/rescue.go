// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func rescueTarget(hosts []identity, servers []server, target string) (server, string, error) {
	address := target
	if topology.CheckIPv4(target) != nil {
		address = ""
		for _, h := range hosts {
			if h.Name == target {
				address = h.Address
			}
		}
		if address == "" {
			return server{}, "", errors.New("unknown project host")
		}
	}
	s, err := serverAt(servers, address)
	if err != nil {
		return server{}, "", err
	}
	if s.Number == 0 {
		return server{}, "", noServerAt(hosts, servers, address)
	}
	name, claimed := "", claims{}
	for _, h := range hosts {
		if !h.onHetzner() {
			if h.Address == address {
				return server{}, "", errors.New("address conflicts with non-Hetzner host")
			}
			continue
		}
		if h.Address != address {
			if _, err := h.is(s); err != nil {
				return server{}, "", err
			}
			continue
		}
		if _, err := h.match(servers); err != nil {
			return server{}, "", err
		}
		if err := claimed.add(h.Name, s.Number); err != nil {
			return server{}, "", err
		}
		name = h.Name
	}
	return s, name, nil
}

// noServerAt says that no server has the address, and what is wrong with the project host recorded there.
func noServerAt(hosts []identity, servers []server, address string) error {
	for _, h := range hosts {
		if h.Address != address {
			continue
		}
		if _, err := h.match(servers); err != nil {
			return fmt.Errorf("no Robot server matches the address: %w", err)
		}
	}
	return errors.New("no Robot server matches the address")
}

func (r robot) rescueKeys(ctx context.Context, admins []project.AdminSSHKey) ([]string, error) {
	rows, err := r.keyList(ctx)
	if err != nil {
		return nil, err
	}
	missing, _, err := compareKeys(admins, rows)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing Robot key for %s, run autark8s hetzner keys --apply", missing[0].Name)
	}
	var keys []string
	for _, a := range admins {
		keys = append(keys, ssh.FingerprintLegacyMD5(a.Public))
	}
	return keys, nil
}

func resolveRescue(ctx context.Context, root, target string, warnings io.Writer) (robot, server, string, error) {
	if topology.CheckIPv4(target) != nil {
		if err := topology.CheckName(topology.HostKind, target); err != nil {
			return robot{}, server{}, "", err
		}
	}
	p := model.Open(root)
	hosts, err := identities(p)
	if err != nil {
		return robot{}, server{}, "", err
	}
	warn(warnings, p)
	r, servers, err := inventory(ctx, root)
	if err != nil {
		return robot{}, server{}, "", err
	}
	s, name, err := rescueTarget(hosts, servers, target)
	return r, s, name, err
}

// RescueOptions say what Rescue does beyond the preview.
type RescueOptions struct {
	// Apply sends the change to Robot.
	Apply bool
	// Reset asks for a hardware reset once rescue is confirmed.
	Reset bool
}

// Rescue previews or enables Linux rescue at one server's next boot.
func Rescue(ctx context.Context, root string, out, warnings io.Writer, target string, opts RescueOptions) error {
	admins, err := project.AdminSSHKeys(root)
	if err != nil {
		return err
	}
	r, s, name, err := resolveRescue(ctx, root, target, warnings)
	if err != nil {
		return err
	}
	keys, err := r.rescueKeys(ctx, admins)
	if err != nil {
		return err
	}
	action := "Enable Linux rescue at next boot."
	if opts.Reset {
		action += " Immediate hardware reset stops all workloads."
	}
	previewRescue(out, s, name, action)
	if !opts.Apply {
		return nil
	}
	return r.activate(ctx, out, s, keys, opts.Reset)
}

// CancelRescue previews or cancels one server's pending rescue.
func CancelRescue(ctx context.Context, root string, out, warnings io.Writer, target string, apply bool) error {
	r, s, name, err := resolveRescue(ctx, root, target, warnings)
	if err != nil {
		return err
	}
	previewRescue(out, s, name, "Cancel pending rescue.")
	if !apply {
		return nil
	}
	var result struct {
		Rescue rescueState `json:"rescue"`
	}
	err = r.writeRescue(ctx, http.MethodDelete, rescuePath(s.Number), nil, &result)
	if err != nil || !result.Rescue.matches(s, false) {
		return writeFailure("Rescue cancellation", err)
	}
	fmt.Fprintln(out, "Pending rescue cancelled.")
	return nil
}

func previewRescue(out io.Writer, s server, name, action string) {
	if name != "" {
		name = " (" + name + ")"
	}
	fmt.Fprintf(out, "Server %d %s%s\n%s\n", s.Number, s.IP, name, action)
}

func rescuePath(server int) string { return fmt.Sprintf("/boot/%d/rescue", server) }

type rescueState struct {
	Number int    `json:"server_number"`
	IP     string `json:"server_ip"`
	Active *bool  `json:"active"`
}

func (v rescueState) matches(s server, active bool) bool {
	return v.Number == s.Number && v.IP == s.IP && v.Active != nil && *v.Active == active
}

func (r robot) writeRescue(ctx context.Context, method, path string, body io.Reader, result any) error {
	var raw jsontext.Value
	if err := r.request(ctx, method, path, body, &raw); err != nil {
		return err
	}
	if json.Unmarshal(raw, result) != nil {
		return errors.New("invalid Robot confirmation")
	}
	return nil
}

func writeFailure(action string, err error) error {
	var refused rejection
	if errors.As(err, &refused) {
		if refused.is(http.StatusConflict, "RESET_MANUAL_ACTIVE") {
			return fmt.Errorf("%s refused: %w. A manual reset is active and may still reboot the server", action, err)
		}
		return fmt.Errorf("%s refused: %w", action, err)
	}
	if err == nil {
		err = errors.New("confirmation missing or inconsistent")
	}
	return fmt.Errorf("%s uncertain: %w. Check Robot before acting again", action, err)
}

func (r robot) activate(ctx context.Context, out io.Writer, s server, keys []string, reset bool) error {
	var result struct {
		Rescue struct {
			rescueState
			OS    string `json:"os"`
			Keys  []any  `json:"authorized_key"`
			Hosts any    `json:"host_key"`
		} `json:"rescue"`
	}
	form := url.Values{"os": {"linux"}, "authorized_key[]": keys}
	err := r.writeRescue(ctx, http.MethodPost, rescuePath(s.Number), strings.NewReader(form.Encode()), &result)
	v := result.Rescue
	if err != nil || !v.matches(s, true) || v.OS != "linux" || !confirmedKeys(v.Keys, keys) {
		return fmt.Errorf("%w. No reset requested", writeFailure("Rescue activation", err))
	}
	fmt.Fprintln(out, "Linux rescue enabled for next boot.")
	showHostKeys(out, v.Hosts)
	if !reset {
		return nil
	}
	if err := r.hardwareReset(ctx, out, s); err != nil {
		return err
	}
	fmt.Fprintf(out, "Inspect the last activation: autark8s hetzner host rescue %s --last\n", s.IP)
	return nil
}

func confirmedKeys(got []any, want []string) bool {
	if len(got) != len(want) || len(want) == 0 {
		return false
	}
	pending := map[string]bool{}
	for _, fp := range want {
		pending[fp] = true
	}
	for _, entry := range got {
		fp, ok := entry.(string)
		if !ok {
			wrapper, _ := entry.(map[string]any)
			key, _ := wrapper["key"].(map[string]any)
			fp, ok = key["fingerprint"].(string)
			if len(wrapper) != 1 || !ok {
				return false
			}
		}
		fp = strings.ToLower(fp)
		if !pending[fp] {
			return false
		}
		delete(pending, fp)
	}
	return len(pending) == 0
}

var hostFingerprint = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

func showHostKeys(out io.Writer, raw any) {
	keys, _ := raw.([]any)
	missing := len(keys) == 0
	for _, entry := range keys {
		fp, _ := entry.(string)
		if !hostFingerprint.MatchString(fp) {
			key, _, _, rest, err := ssh.ParseAuthorizedKey([]byte(fp))
			if err != nil || len(rest) != 0 {
				missing = true
				continue
			}
			fp = ssh.FingerprintSHA256(key)
		}
		fmt.Fprintln(out, "Verify rescue host key independently:", fp)
	}
	if missing {
		fmt.Fprintln(out, "Rescue host keys missing or unsupported. Verify through the console.")
	}
}
