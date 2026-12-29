// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package report

import (
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

var tenantRunbook = release.DocsURL("") + "/runbooks/add-an-observability-tenant/"

// Passwords says what the plan's passwords leave for a person, one line each. It says nothing of a list that no key here opens
// while no password is made.
func Passwords(p entail.Passwords) []string {
	var lines []string
	if made := users(p.Made); made != "" {
		switch {
		case p.NoReceiver:
			lines = append(lines, fmt.Sprintf("the ingest learns the password of %s when LGTM is added to %s: `autark8s cluster component add %s app:lgtm`", made, p.Ingest, p.Ingest))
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
		case c.Cluster:
			lines = append(lines, fmt.Sprintf("the cluster %s has the name of the user %s, which all hosts send with: its credential and its line in the ingest's list are kept by hand", c.Cluster, c.User))
		default:
			lines = append(lines, fmt.Sprintf("%s sends to the ingest as the user %s, not as %s: its credential and that user's line in the ingest's list are kept by hand", c.Cluster, c.User, c.Cluster))
		}
	}
	for _, cluster := range p.Silent {
		lines = append(lines, fmt.Sprintf("the ingest has no Alertmanager config for %s, so its alerts reach nobody: add it as %s says", cluster, tenantRunbook))
	}
	return lines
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
