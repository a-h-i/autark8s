// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
	"github.com/a-h-i/autark8s/cli/internal/update/updatetest"
)

// issuerPatch is where v0.2.3 kept a cluster's solvers.
func issuerPatch(cluster string) string {
	return "kubernetes/" + cluster + "/configs/generated/clusterissuer-patch.yaml"
}

// projectOfV023 is a committed v0.2.3 project whose clusters have the local writer, and a has the issuer patch.
func projectOfV023(t *testing.T, patch string, clusters ...string) string {
	t.Helper()
	root := newProject(t, "v0.2.3", clusters...)
	for _, c := range clusters {
		write(t, root, updatetest.OwnFile(c), updatetest.LocalKustomization)
	}
	write(t, root, issuerPatch("a"), patch)
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "as in v0.2.3")
	return root
}

func TestTheSyncAFailedIssuersStepAsksForIsAccepted(t *testing.T) {
	t.Parallel()
	root := projectOfV023(t, strings.Replace(updatetest.LegacyPatch, "- op: add", "- op: replace", 1), "a")
	opts := update.Options{Releases: releases("v0.2.3", "v0.2.4"), Snapshots: update.Registered(), Apply: true}
	if res, err := runUpdate(t, root, opts); err == nil || !strings.Contains(err.Error(), "run `autark8s cluster sync a --files-only`") {
		t.Fatalf("%v\n%s", err, res.out)
	}
	autark8s(t, "--project", root, "cluster", "sync", "a", "--files-only")
	synced := []string{issuerPatch("a"), "kubernetes/settings/generated/observability-vars.yaml"}
	if _, err := runWith(t, root, opts, update.Continue); err == nil || !strings.HasSuffix(err.Error(), "run --continue again:\n  "+strings.Join(synced, "\n  ")) {
		t.Fatalf("got %v, want a refusal that names %v", err, synced)
	}
	// The sync also writes the folders of the ingest's LGTM and the password of the hosts, which are new and stop no update.
	git(t, root, append([]string{"add", "kubernetes/a/apps/lgtm", "kubernetes/a/configs/platform-monitoring/lgtm", "ansible/inventory/group_vars"}, synced...)...)
	if res, err := runWith(t, root, opts, update.Continue); err != nil || !strings.Contains(res.out, "committed v0.2.4") {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := git(t, root, "status", "--porcelain"); got != "" {
		t.Errorf("left uncommitted:\n%s", got)
	}
	autark8s(t, "--project", root, "cluster", "sync", "a", "--check")
}

func TestTheIssuersMoveAlsoWhenTheIngestStops(t *testing.T) {
	t.Parallel()
	root := projectOfV023(t, updatetest.LegacyPatch, "a", "b")
	res, err := runUpdate(t, root, update.Options{Releases: releases("v0.2.3", "v0.2.4"), Snapshots: update.Registered(), Apply: true})
	if !errors.Is(err, update.ErrStopped) {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if _, err := os.Stat(filepath.Join(root, issuerPatch("a"))); !os.IsNotExist(err) {
		t.Errorf("the old issuer patch is still there: %v", err)
	}
}

func TestTwoLocalWritersStopTheUpdateUntilThePersonStatesTheIngest(t *testing.T) {
	t.Parallel()
	root := newProject(t, "v0.2.3", "a", "b")
	for _, c := range []string{"a", "b"} {
		write(t, root, updatetest.OwnFile(c), updatetest.LocalKustomization)
	}
	write(t, root, "kubernetes/settings/observability-vars.yaml", updatetest.V023Vars)
	write(t, root, "kubernetes/settings/kustomization.yaml", "kind: Kustomization\nresources:\n  - observability-vars.yaml\n  - repo-vars.yaml\n")
	if err := os.RemoveAll(filepath.Join(root, "kubernetes/settings/generated")); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "two local writers")
	opts := update.Options{Releases: releases("v0.2.3", "v0.2.4"), Snapshots: update.Registered(), Apply: true}

	res, err := runUpdate(t, root, opts)
	if !errors.Is(err, update.ErrStopped) || !strings.Contains(res.out, "the clusters a and b have Alloy's local writer") || !strings.Contains(res.out, "url: https://observability.infra.example.com") {
		t.Fatalf("%v\n%s", err, res.out)
	}
	res, err = runWith(t, root, opts, update.Continue)
	if !errors.Is(err, update.ErrStopped) || !strings.Contains(res.out, "the clusters a and b") {
		t.Fatalf("gone on with no ingest: %v\n%s", err, res.out)
	}
	stated := read(t, root, "autark8s.yaml") + "observability:\n  ingest: { cluster: b } # the big one\n"
	write(t, root, "autark8s.yaml", stated)
	res, err = runWith(t, root, opts, update.Continue)
	if err != nil {
		t.Fatalf("%v\n%s", err, res.out)
	}
	if got := read(t, root, "autark8s.yaml"); got != stated {
		t.Errorf("changed what the person wrote:\n%s", got)
	}
	if !strings.Contains(res.out, "the cluster a as it is") || !strings.Contains(res.out, "it has the local writer, and the ingest gives it the remote one") || read(t, root, updatetest.OwnFile("a")) != updatetest.LocalKustomization {
		t.Errorf("a: said\n%s", res.out)
	}
	if strings.Contains(read(t, root, updatetest.OwnFile("b")), "autark8s/controllers/alloy") {
		t.Errorf("b was not moved:\n%s", read(t, root, updatetest.OwnFile("b")))
	}
	if left := git(t, root, "status", "--porcelain"); left != "" {
		t.Errorf("not committed:\n%s", left)
	}
	if made := read(t, root, "kubernetes/b/controllers/generated/kustomization.yaml"); !strings.Contains(made, "controllers/alloy/write/local\n") {
		t.Errorf("b lost its local writer:\n%s", made)
	}
	autark8s(t, "--project", root, "cluster", "sync", "a", "--check")
}
