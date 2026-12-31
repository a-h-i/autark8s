// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

func TestDNSInfraSetNamesThePasswordsAMovedIngestAddressWillBeSent(t *testing.T) {
	const warning = "the ingest's address is new, and https://mon.infra.example.org will be sent the passwords in these files"
	for name, c := range map[string]struct {
		ingest string
		args   []string
		warns  bool
	}{
		"the zone moves the address": {"{ cluster: mon }", []string{"--zone", "infra.example.org"}, true},
		"the address is stated":      {"{ cluster: mon, url: https://telemetry.example.com }", []string{"--zone", "infra.example.org"}, false},
		"only the provider changes":  {"{ cluster: mon }", []string{"--provider", "main"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			root := infraProject(t, "", "main")
			writeFile(t, filepath.Join(root, "autark8s.yaml"), projectFile(t, root)+"observability: { ingest: "+c.ingest+" }\n")
			// A placeholder: the warning reads only that the password is there.
			writeFile(t, filepath.Join(root, project.HostsSecrets), "alloy_ingest_password: ENC[stub]\n")
			before := projectFile(t, root)
			out, err := run(t, append([]string{"--project", root, "dns", "infra", "set"}, c.args...)...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := strings.Contains(out, warning) && strings.Contains(out, project.HostsSecrets); got != c.warns {
				t.Errorf("warns %v, want %v:\n%s", got, c.warns, out)
			}
			if projectFile(t, root) != before {
				t.Error("a dry run changed the project file")
			}
		})
	}
}
