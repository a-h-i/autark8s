// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

func assertV01StopMessage(t *testing.T, msg string, wantClusters, rejectClusters []string) {
	t.Helper()
	for _, want := range append([]string{
		entail.LegacyDNSRunbook,
		"dns.infra.provider",
		"DNS_DOMAIN",
		"ACME_EMAIL",
		"kubernetes/settings/dns-vars.yaml",
		"autark8s.yaml",
	}, wantClusters...) {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	for _, c := range rejectClusters {
		if strings.Contains(msg, c) {
			t.Errorf("message unexpectedly names unaffected cluster %q:\n%s", c, msg)
		}
	}
}

func TestV030UpdateFromV01CommitsV02AndEndsCleanlyBeforeV030(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.0", "ci")
	base := git(t, root, "rev-parse", "--abbrev-ref", "HEAD")
	write(t, root, "kubernetes/observability/controllers/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/external-dns\n")
	write(t, root, "kubernetes/production/configs/kustomization.yaml", "kind: Kustomization\ncomponents:\n  - ../../autark8s/configs/letsencrypt-dns01/provider/azure-dns\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "legacy clusters")
	start := git(t, root, "rev-parse", "HEAD")

	o := update.Options{
		Releases:  releases("v0.1.0", "v0.2.0", "v0.2.1", "v0.3.0"),
		Snapshots: update.Snapshots{"v0.3.0": update.Registered()["v0.3.0"]},
		To:        "v0.3.0",
		Apply:     true,
	}
	res, err := runUpdate(t, root, o)
	if err != nil {
		t.Fatalf("expected clean exit 0 at v0.2, got err=%v\nout:\n%s", err, res.out)
	}
	if got := subjects(t, root, start); got != "chore(deps): update autark8s to v0.2.1\nchore(deps): update autark8s to v0.2.0" {
		t.Errorf("commits:\n%s", got)
	}
	if _, err := os.Stat(stateDir(root)); !os.IsNotExist(err) {
		t.Error(".git/autark8s-update/ still exists after clean early end")
	}
	if strings.Contains(read(t, root, "mise.toml"), "v0.3.0") {
		t.Error("mise.toml was bumped to v0.3.0")
	}
	assertV01StopMessage(t, res.out, []string{"observability", "production"}, []string{"ci"})

	// Merge v0.2 branch, migrate both clusters off v0.1 DNS, then run update again to reach v0.3.0.
	git(t, root, "checkout", "-q", base)
	git(t, root, "merge", "-q", "--ff-only", "deps/autark8s")
	write(t, root, "kubernetes/observability/controllers/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	write(t, root, "kubernetes/production/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "migrate off v0.1 DNS")

	res2, err := runUpdate(t, root, o)
	if err != nil {
		t.Fatalf("second update after migration failed: %v\nout:\n%s", err, res2.out)
	}
	if strings.Contains(res2.out, entail.LegacyDNSRunbook) {
		t.Errorf("second update unexpectedly printed v0.1 stop message:\n%s", res2.out)
	}
	if got := git(t, root, "log", "-1", "--format=%s"); got != "chore(deps): update autark8s to v0.3.0" {
		t.Errorf("second update HEAD %q, want v0.3.0 commit", got)
	}
}

func TestV030ContinueAfterV02ConflictEndsCleanlyBeforeV030(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.0", "ci")
	write(t, root, "kubernetes/production/controllers/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/external-dns\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "legacy production")
	start := git(t, root, "rev-parse", "HEAD")

	snaps := stopsAt("v0.2.0", false)
	snaps["v0.3.0"] = update.Registered()["v0.3.0"]
	o := update.Options{
		Releases:  releases("v0.1.0", "v0.2.0", "v0.2.1", "v0.3.0"),
		Snapshots: snaps,
		To:        "v0.3.0",
		Apply:     true,
	}
	if _, err := runUpdate(t, root, o); !errors.Is(err, update.ErrStopped) {
		t.Fatalf("expected v0.2.0 conflict stop, got %v", err)
	}
	write(t, root, stopFile, "a: 2\n")

	res, err := runWith(t, root, o, update.Continue)
	if err != nil {
		t.Fatalf("expected clean exit 0 after continue, got %v\nout:\n%s", err, res.out)
	}
	if got := subjects(t, root, start); got != "chore(deps): update autark8s to v0.2.1\nchore(deps): update autark8s to v0.2.0" {
		t.Errorf("commits:\n%s", got)
	}
	if _, err := os.Stat(stateDir(root)); !os.IsNotExist(err) {
		t.Error(".git/autark8s-update/ still exists")
	}
	assertV01StopMessage(t, res.out, []string{"production"}, []string{"ci"})
}

func newV02Project(t *testing.T) string {
	t.Helper()
	root := newProject(t, "v0.1.0", "ci")
	if _, err := runUpdate(t, root, update.Options{
		Releases:  releases("v0.1.0", "v0.2.5"),
		Snapshots: update.Snapshots{"v0.2.5": {EmbeddedTools: true}},
		To:        "v0.2.5",
		Apply:     true,
	}); err != nil {
		t.Fatalf("update fixture project to v0.2.5: %v", err)
	}
	return root
}

func TestV030UpdateRefusesBeforeBranchAndVerifyFromLastV02(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		files   map[string]string
		cluster string
	}{
		"external-dns resource": {
			files: map[string]string{
				"kubernetes/production/controllers/kustomization.yaml": "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/external-dns\n",
			},
			cluster: "production",
		},
		"external-dns provider": {
			files: map[string]string{
				"kubernetes/production/controllers/kustomization.yaml": "kind: Kustomization\ncomponents:\n  - ../../autark8s/controllers/external-dns/provider/route53\n",
			},
			cluster: "production",
		},
		"letsencrypt-dns01 resource": {
			files: map[string]string{
				"kubernetes/production/configs/kustomization.yaml": "kind: Kustomization\nresources:\n  - ../../autark8s/configs/letsencrypt-dns01\n",
			},
			cluster: "production",
		},
		"letsencrypt-dns01 provider": {
			files: map[string]string{
				"kubernetes/production/configs/kustomization.yaml": "kind: Kustomization\ncomponents:\n  - ../../autark8s/configs/letsencrypt-dns01/provider/azure-dns\n",
			},
			cluster: "production",
		},
		"dns.tf with dns.infra.provider": {
			files: map[string]string{
				"autark8s.yaml":           "dns:\n  infra:\n    zone: infra.example.com\n    provider: main\n",
				"tofu/clusters/ci/dns.tf": "# legacy\n",
			},
			cluster: "ci",
		},
		"dns.tf with DNS_DOMAIN in dns-vars.yaml": {
			files: map[string]string{
				"autark8s.yaml":                     "dns:\n  infra:\n    zone: infra.example.com\n",
				"tofu/clusters/ci/dns.tf":           "# legacy\n",
				"kubernetes/settings/dns-vars.yaml": "kind: ConfigMap\ndata:\n  DNS_DOMAIN: infra.example.com\n",
			},
			cluster: "ci",
		},
		"dns.tf with ACME_EMAIL in dns-vars.yaml": {
			files: map[string]string{
				"autark8s.yaml":                     "dns:\n  infra:\n    zone: infra.example.com\n",
				"tofu/clusters/ci/dns.tf":           "# legacy\n",
				"kubernetes/settings/dns-vars.yaml": "kind: ConfigMap\ndata:\n  ACME_EMAIL: \"\"\n",
			},
			cluster: "ci",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newV02Project(t)
			for f, content := range tc.files {
				write(t, root, f, content)
			}
			git(t, root, "add", "-A")
			git(t, root, "commit", "-qm", name)
			head := git(t, root, "rev-parse", "HEAD")
			branches := git(t, root, "branch", "--list")
			status := git(t, root, "status", "--porcelain")

			_, err := runUpdate(t, root, update.Options{
				Releases:  releases("v0.2.5", "v0.3.0"),
				Snapshots: update.Snapshots{"v0.3.0": update.Registered()["v0.3.0"]},
				Verify:    fakeVerifier{refuse: map[string]string{"v0.3.0": "verify must not run"}},
				To:        "v0.3.0",
				Apply:     true,
			})
			if err == nil {
				t.Fatalf("%s: expected refusal before v0.3.0", name)
			}
			if strings.Contains(err.Error(), "verify must not run") {
				t.Errorf("%s: verify ran before DNS gate: %v", name, err)
			}
			if git(t, root, "rev-parse", "HEAD") != head || git(t, root, "branch", "--list") != branches || git(t, root, "status", "--porcelain") != status {
				t.Errorf("%s: refused update changed git state or working tree", name)
			}
			if _, serr := os.Stat(stateDir(root)); !os.IsNotExist(serr) {
				t.Errorf("%s: refused update wrote .git/autark8s-update/", name)
			}
			assertV01StopMessage(t, err.Error(), []string{tc.cluster}, nil)
		})
	}
}

func TestV030UpdateAdvancesWhenMigratedOrKeepingOwnDNSTF(t *testing.T) {
	t.Parallel()
	cases := map[string]map[string]string{
		"migrated ADI cluster": {
			"kubernetes/ci/controllers/generated/kustomization.yaml": "resources:\n  - ../../../autark8s/controllers/external-dns/common\n",
			"kubernetes/ci/configs/generated/kustomization.yaml":     "components:\n  - ../../../autark8s/configs/letsencrypt-dns01/provider/adi\n",
		},
		"own dns.tf without provider or dns-vars.yaml": {
			"autark8s.yaml":           "dns:\n  infra:\n    zone: infra.example.com\n",
			"tofu/clusters/ci/dns.tf": "# own dns\n",
		},
		"own dns.tf with custom key in dns-vars.yaml": {
			"autark8s.yaml":                     "dns:\n  infra:\n    zone: infra.example.com\n",
			"tofu/clusters/ci/dns.tf":           "# own dns\n",
			"kubernetes/settings/dns-vars.yaml": "kind: ConfigMap\ndata:\n  CUSTOM_KEY: value\n",
		},
	}

	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := newV02Project(t)
			for f, content := range files {
				write(t, root, f, content)
			}
			git(t, root, "add", "-A")
			git(t, root, "commit", "-qm", name)

			res, err := runUpdate(t, root, update.Options{
				Releases:  releases("v0.2.5", "v0.3.0"),
				Snapshots: update.Snapshots{"v0.3.0": update.Registered()["v0.3.0"]},
				To:        "v0.3.0",
				Apply:     true,
			})
			if err != nil {
				t.Fatalf("%s: unexpected error %v\nout:\n%s", name, err, res.out)
			}
			if strings.Contains(res.out, entail.LegacyDNSRunbook) {
				t.Errorf("%s: unexpected v0.1 stop message:\n%s", name, res.out)
			}
			if got := git(t, root, "log", "-1", "--format=%s"); got != "chore(deps): update autark8s to v0.3.0" {
				t.Errorf("%s: got HEAD %q", name, got)
			}
			if _, ok := files["tofu/clusters/ci/dns.tf"]; ok {
				if _, err := os.Stat(filepath.Join(root, "tofu/clusters/ci/dns.tf")); err != nil {
					t.Errorf("%s: own dns.tf was removed: %v", name, err)
				}
			}
			if wantVars, ok := files["kubernetes/settings/dns-vars.yaml"]; ok {
				if got := read(t, root, "kubernetes/settings/dns-vars.yaml"); got != wantVars {
					t.Errorf("%s: custom dns-vars.yaml changed:\ngot:\n%s\nwant:\n%s", name, got, wantVars)
				}
			}
		})
	}
}

func TestV02TargetDoesNotRunV030DNSGate(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.1.0", "ci")
	write(t, root, "kubernetes/ci/controllers/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/controllers/external-dns\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-qm", "legacy ci")

	res, err := runUpdate(t, root, update.Options{
		Releases:  releases("v0.1.0", "v0.2.5", "v0.3.0"),
		Snapshots: update.Snapshots{"v0.3.0": update.Registered()["v0.3.0"]},
		To:        "v0.2.5",
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("unexpected error updating to v0.2.5: %v\nout:\n%s", err, res.out)
	}
	if strings.Contains(res.out, entail.LegacyDNSRunbook) {
		t.Errorf("v0.2.5 update unexpectedly triggered v0.3.0 DNS gate:\n%s", res.out)
	}
}
