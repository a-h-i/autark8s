// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package ssh builds the options of the platform's direct ssh calls.
package ssh

// unshared turns off connection sharing: a shared session skips the call's own host key check.
var unshared = []string{"-o", "ControlMaster=no", "-o", "ControlPath=none"}

// Options returns options after the ones that turn connection sharing off, which ssh then takes over any other value.
func Options(options ...string) []string {
	return append(append([]string{}, unshared...), options...)
}
