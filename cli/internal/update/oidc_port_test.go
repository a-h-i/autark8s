// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"strings"
	"testing"
)

func TestAProjectsSignInSettingsGainTheIssuersPortOnce(t *testing.T) {
	t.Parallel()
	const settings = "kubernetes/settings/operator-oidc-vars.yaml"
	now := "  # The issuer's host name and port: the Cilium policies of Grafana, Radar and OpenBao allow that port on that host.\n" +
		"  OIDC_HOST_PORT: \"443\"\n"
	was := "  # The issuer's host name: the Cilium policies of Grafana, Radar and OpenBao allow it.\n"
	byHand := was + "  OIDC_HOST: sso.example.org\n  OIDC_HOST_PORT: \"8444\"\n"

	for name, c := range map[string]struct{ before, after func(fresh string) string }{
		"without the key": {func(f string) string { return strings.Replace(f, now, was, 1) }, func(f string) string { return f }},
		"with the key":    {func(string) string { return "data:\n" + byHand }, func(string) string { return "data:\n" + byHand }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newProject(t, "v0.2.4", "a")
			fresh := read(t, root, settings)
			if !strings.Contains(fresh, now) {
				t.Fatalf("a new project's settings lack %q:\n%s", now, fresh)
			}
			commitFiles(t, root, map[string]string{settings: c.before(fresh)})

			res, err := runUpdate(t, root, toV030(t, ""))
			if err != nil {
				t.Fatalf("%v\n%s", err, res.out)
			}
			if got, want := read(t, root, settings), c.after(fresh); got != want {
				t.Errorf("%s:\n%s\nwant:\n%s", settings, got, want)
			}
		})
	}
}
