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
	"strings"
)

// Reset checks the next boot before an optional standalone hardware reset.
func Reset(ctx context.Context, root string, out, warnings io.Writer, target string, apply bool) error {
	r, s, name, err := resolveRescue(ctx, root, target, warnings)
	if err != nil {
		return err
	}
	if name != "" {
		name = " (" + name + ")"
	}
	fmt.Fprintf(out, "Server %d %s%s\nA hardware reset immediately stops all workloads.\n", s.Number, s.IP, name)
	if err := r.checkBoot(ctx, s); err != nil {
		return fmt.Errorf("hardware reset withheld: %w", err)
	}
	fmt.Fprintln(out, "No pending Robot boot override. Disk boot and unlock remain unverified.")
	if !apply {
		return nil
	}
	return r.hardwareReset(ctx, out, s)
}

func (r robot) checkBoot(ctx context.Context, s server) error {
	var raw jsontext.Value
	if err := r.get(ctx, fmt.Sprintf("/boot/%d", s.Number), &raw); err != nil {
		return fmt.Errorf("boot lookup failed: %w", err)
	}
	var reply struct {
		Boot map[string]*rescueState `json:"boot"`
	}
	if json.Unmarshal(raw, &reply) != nil {
		return errors.New("invalid Robot boot settings")
	}
	modes := []string{"rescue", "linux", "vnc", "windows"}
	var pending []string
	for _, mode := range modes {
		state, present := reply.Boot[mode]
		if !present || state == nil && mode == "rescue" {
			return fmt.Errorf("missing %s boot settings", mode)
		}
		if state == nil {
			continue
		}
		if state.Number != s.Number || state.IP != s.IP || state.Active == nil {
			return fmt.Errorf("invalid %s boot identity or active state", mode)
		}
		if *state.Active {
			pending = append(pending, mode)
		}
	}
	if len(reply.Boot) != len(modes) {
		return errors.New("unknown Robot boot mode")
	}
	if len(pending) > 1 {
		return fmt.Errorf("ambiguous pending boot modes: %s", strings.Join(pending, ", "))
	}
	if len(pending) == 1 {
		return fmt.Errorf("pending Robot boot mode: %s", pending[0])
	}
	return nil
}

func (r robot) hardwareReset(ctx context.Context, out io.Writer, s server) error {
	var reply struct {
		Reset struct {
			IP     string `json:"server_ip"`
			Number *int   `json:"server_number"`
			Type   string `json:"type"`
		} `json:"reset"`
	}
	err := r.writeRescue(ctx, http.MethodPost, fmt.Sprintf("/reset/%d", s.Number), strings.NewReader("type=hw"), &reply)
	a := reply.Reset
	if err != nil || a.IP != s.IP || a.Type != "hw" || a.Number != nil && *a.Number != s.Number {
		return writeFailure("Hardware reset", err)
	}
	fmt.Fprintln(out, "Hardware reset accepted. Boot unverified.")
	return nil
}
