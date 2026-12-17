// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// tellOfLogout says, in a remote session of a user without lingering, that their last logout stops their servers. It
// says nothing when systemd-logind does not tell either.
func tellOfLogout(ctx context.Context, w io.Writer) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if logind(ctx, "show-session", "self")["Remote"] != "yes" {
		return
	}
	user := logind(ctx, "show-user", strconv.Itoa(os.Getuid()))
	if user["Linger"] != "no" || user["Name"] == "" {
		return
	}
	fmt.Fprintf(w, "Your servers stop at your last logout; `loginctl enable-linger %s` keeps them running.\n", user["Name"])
}

// logind is what loginctl shows of a session or a user, by property; empty when it cannot.
func logind(ctx context.Context, command, of string) map[string]string {
	out, err := exec.CommandContext(ctx, "loginctl", command, of, "--property=Remote", "--property=Linger", "--property=Name").Output()
	if err != nil {
		return nil
	}
	shown := map[string]string{}
	for line := range strings.Lines(string(out)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		shown[name] = value
	}
	return shown
}
