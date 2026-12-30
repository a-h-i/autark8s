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
	"time"
)

type lastActivation struct {
	Number int    `json:"server_number"`
	IP     string `json:"server_ip"`
	OS     string `json:"os"`
	Boot   string `json:"boot_time"`
	Hosts  []struct {
		Key struct {
			Algorithm   string `json:"type"`
			Fingerprint string `json:"fingerprint"`
		} `json:"key"`
	} `json:"host_key"`
}

// LastRescue reports Robot's historical activation for the selected server.
func LastRescue(ctx context.Context, root string, out, warnings io.Writer, target string) error {
	r, s, _, err := resolveRescue(ctx, root, target, warnings)
	if err != nil {
		return err
	}
	var raw jsontext.Value
	if err := r.get(ctx, fmt.Sprintf("/boot/%d/rescue/last", s.Number), &raw); err != nil {
		return err
	}
	var reply struct {
		Rescue lastActivation `json:"rescue"`
	}
	if json.Unmarshal(raw, &reply) != nil {
		return errors.New("invalid Robot rescue history")
	}
	v := reply.Rescue
	if v.Number != s.Number || v.IP != s.IP {
		return errors.New("last rescue identity does not match the selected server")
	}
	v.show(out)
	return nil
}

func (v lastActivation) show(out io.Writer) {
	switch v.OS {
	case "linux", "linuxold", "freebsd":
	default:
		v.OS = "unavailable"
	}
	if _, err := time.Parse(time.DateTime, v.Boot); err != nil || len(v.Boot) != len(time.DateTime) {
		v.Boot = "unavailable"
	}
	fmt.Fprintf(out, "Last rescue activation for server %d (%s)\nOS: %s\nReported boot time: %s\n", v.Number, v.IP, v.OS, v.Boot)
	fmt.Fprintln(out, "Historical record only. Verify the running system and SSH trust independently.")
	missing := len(v.Hosts) == 0
	for _, row := range v.Hosts {
		k := row.Key
		switch k.Algorithm {
		case "ED25519", "RSA", "ECDSA":
		default:
			missing = true
			continue
		}
		fp := "SHA256:" + k.Fingerprint
		if !hostFingerprint.MatchString(fp) {
			missing = true
			continue
		}
		fmt.Fprintf(out, "Host key %s %s\n", k.Algorithm, fp)
	}
	if missing {
		fmt.Fprintln(out, "One or more host fingerprints unavailable.")
	}
}
