// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package effects

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

// Passwords says what the plan's passwords leave for a person, one line each. It says nothing of a list that no key here opens
// while no password is made.
func Passwords(p entail.Passwords) []string {
	var lines []string
	if made := users(p.Made); made != "" {
		switch {
		case p.NoReceiver:
			lines = append(lines, fmt.Sprintf("the ingest learns the password of %s once %s runs LGTM: `autark8s cluster sync %s` says what LGTM waits for, and adds it", made, p.Ingest, p.Ingest))
		case p.NoList || slices.Contains(p.Unopened, p.List):
			lines = append(lines, fmt.Sprintf("the ingest does not accept %s yet, as no key here opens %s: an admin brings the password in with `autark8s cluster sync %s`", made, strings.Join(p.Unopened, ", "), p.Ingest))
		}
	}
	if len(p.Unopened) > 0 && !p.NoList && !slices.Contains(p.Unopened, p.List) {
		lines = append(lines, NotCompared(p))
	}
	for _, c := range p.ByHand {
		switch c.User {
		case "":
			lines = append(lines, fmt.Sprintf("the credential of %s has a password and no username: it and the ingest's line for it are kept by hand", c.Cluster))
		default:
			line := fmt.Sprintf("%s sends to the ingest as the user %s, not as %s: its credential and that user's line in the ingest's list are kept by hand. Its alerts are those of the tenant %s", c.Cluster, c.User, c.Cluster, c.User)
			if !c.IsTenant {
				line += fmt.Sprintf(": keep a config for it in %s/%s.yaml, or they are lost", path.Join(entail.LGTMFolder(p.Ingest), entail.OwnConfigs), c.User)
			}
			lines = append(lines, line)
		}
	}
	return lines
}

// HostsPassword says that the plan makes the password of the hosts and brings it into the ingest's list, or is empty.
func HostsPassword(p entail.Passwords) string {
	if !slices.Contains(p.Made, project.HostsUser) || p.NoReceiver || p.NoList || slices.Contains(p.Unopened, p.List) {
		return ""
	}
	return fmt.Sprintf("the hosts get a password, in %s, and the ingest's list, %s, takes it in: they send once this is pushed and `autark8s host configure` has run", project.HostsSecrets, p.List)
}

// NotCompared says that the ingest's list and the writers' passwords were not compared, for want of a key.
func NotCompared(p entail.Passwords) string {
	return fmt.Sprintf("not compared with the ingest's list, as no key here opens it: %s", strings.Join(p.Unopened, ", "))
}

// Resent names the credentials that a new address will be sent, or is empty.
func Resent(r entail.Resent) string {
	if len(r.Files) == 0 {
		return ""
	}
	return fmt.Sprintf("the ingest's address is new, and %s will be sent the passwords in these files; if the new one uses another, or is not to have it, replace it with `sops edit` before you push and before the next `autark8s host configure`: %s", r.Address, strings.Join(r.Files, ", "))
}

// users are the writers for a person.
func users(names []string) string {
	var out []string
	for _, name := range names {
		if name == project.HostsUser {
			name = "the hosts"
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}
