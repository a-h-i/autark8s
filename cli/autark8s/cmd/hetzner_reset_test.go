// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"strings"
	"testing"
)

func TestResetBootModes(t *testing.T) {
	for _, mode := range []string{"rescue", "linux", "vnc", "windows"} {
		t.Run(mode+"/absent", func(t *testing.T) {
			f := newResetFixture(t)
			delete(f.boot, mode)
			out := f.runReset(rescueIP, false, "--apply")
			f.requestsExactly("GET /server", resetBootRead)
			keyReport(t, out, mode, "missing")
		})
		t.Run(mode+"/null", func(t *testing.T) {
			f := newResetFixture(t)
			f.boot[mode] = nil
			f.runReset(rescueIP, mode != "rescue", "--apply")
			if mode == "rescue" {
				f.requestsExactly("GET /server", resetBootRead)
			} else {
				f.requestsExactly("GET /server", resetBootRead, resetRescue)
			}
		})
		t.Run(mode+"/pending preview", func(t *testing.T) {
			f := newResetFixture(t)
			f.boot[mode] = resetMode(true)
			out := f.runReset(rescueIP, false)
			f.requestsExactly("GET /server", resetBootRead)
			keyReport(t, out, mode, "pending", "hardware reset", "stop")
		})
	}
}

func TestResetBootAmbiguity(t *testing.T) {
	for _, fault := range []string{"unknown", "multiple", "duplicate", "BOOT_NOT_AVAILABLE", "SERVER_NOT_FOUND"} {
		t.Run(fault, func(t *testing.T) {
			f := newResetFixture(t)
			switch fault {
			case "unknown":
				f.boot["raw-sentinel"] = resetMode(false)
			case "multiple":
				f.boot["rescue"] = resetMode(true)
				f.boot["windows"] = resetMode(true)
			case "duplicate":
				f.faultAt, f.status, f.body = resetBootRead, 200, `{"boot":{"rescue":{"server_number":101,"server_ip":"198.51.100.10","active":true,"active":false},"linux":null,"vnc":null,"windows":null}}`
			default:
				f.faultAt, f.status, f.body = resetBootRead, 404, fmt.Sprintf(`{"error":{"code":%q,"status":404,"message":"raw-sentinel"}}`, fault)
			}
			out := f.runReset(rescueIP, false, "--apply")
			f.requestsExactly("GET /server", resetBootRead)
			if fault == "multiple" {
				keyReport(t, out, "rescue", "windows", "ambiguous")
			}
			if fault == "BOOT_NOT_AVAILABLE" {
				keyReport(t, out, `GET /boot/101: 404 Not Found \(BOOT_NOT_AVAILABLE\)`)
			}
		})
	}
}

func TestResetConfirmedNumber(t *testing.T) {
	f := newResetFixture(t)
	f.faultAt, f.status, f.body = resetRescue, 200, `{"reset":{"server_number":101,"server_ip":"198.51.100.10","type":"hw","extra":"raw-sentinel"}}`
	out := f.runReset(rescueIP, true, "--apply")
	f.requestsExactly("GET /server", resetBootRead, resetRescue)
	keyReport(t, out, "accepted", "unverified")
	if strings.Contains(out, "--last") {
		t.Error("standalone reset mentioned rescue history")
	}
}
