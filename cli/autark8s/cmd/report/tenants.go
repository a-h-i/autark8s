// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package report

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

var tenantRemoval = release.DocsURL("") + "/runbooks/add-an-observability-tenant/#remove-a-tenant"

// Tenants says which tenants leave the ingest and what stays of them, and which Slack keys have no webhook or no tenant, one line
// each.
func Tenants(t entail.Tenants) []string {
	var lines []string
	for _, tenant := range t.Leaving {
		lines = append(lines, fmt.Sprintf("%s leaves the ingest: no Alertmanager config, and nothing in Grafana. Its data and its alert rules stay stored until they are deleted, and a rule that still fires reaches nobody: %s", tenant, tenantRemoval))
	}
	for _, tenant := range t.Unfilled {
		lines = append(lines, fmt.Sprintf("the alerts of %s go nowhere: its key in %s, the Slack webhooks, is empty. Fill it in with `sops edit %s`, and run `autark8s cluster sync %s`", tenant, t.Slack, t.Slack, t.Ingest))
	}
	for _, key := range t.Unknown {
		lines = append(lines, fmt.Sprintf("%s has a key in %s, the Slack webhooks, and is no tenant of the ingest: correct its name with `sops edit %s`, or take it out with `%s`", topology.Printable(key), t.Slack, t.Slack, TakesOut(t.Slack, key)))
	}
	return lines
}

// secretKey is a key that Kubernetes takes in a Secret.
var secretKey = regexp.MustCompile(`^[-._a-zA-Z0-9]+$`)

// TakesOut is the command that takes a key out of the Slack file.
func TakesOut(file, key string) string {
	switch {
	case !secretKey.MatchString(key):
		return "sops edit " + file
	case strings.HasPrefix(key, "-"):
		return "autark8s observability slack remove -- " + key
	}
	return "autark8s observability slack remove " + key
}
