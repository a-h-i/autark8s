// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

// projectTree lists every file and folder under root, with each file's content.
func projectTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			files[path] = "folder"
			return nil
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestClusterAddListsTheClusterAndWaitsForApply(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	args := slices.DeleteFunc(clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1"), func(arg string) bool { return arg == "--apply" })
	out, err := run(t, append([]string{"--project", root}, args...)...)
	want := strings.Join([]string{
		"",
		"ci: 1 change",
		"",
		" 1. Cluster ci",
		"      create topology/clusters/ci.yaml (API k8s.ci.infra.example.com, control plane host-1)",
		"      create talos/ci/ and tofu/clusters/ci/",
		"      create kubernetes/ci/ (platform v0.0.1)",
		"      update autark8s.yaml and .sops.yaml",
		"      add clusters.ci.age_key",
		"      add state.default",
		"      set state.default.s3.bucket to state",
		"",
		"dry run: nothing changed; pass --apply to make the change",
		"",
	}, "\n")
	if err != nil || out != want {
		t.Errorf("%v, printed:\n%s\nwant:\n%s", err, out, want)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("changed the project without --apply")
	}
}

func TestClusterAddWithModulesThatDoNotVerifyWritesNothing(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.0.1": "bad signature"}},
		append([]string{"--project", root}, clusterArgs("ci", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.0.1", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}

func TestClusterAddPinsThePlatformReleaseByItsVerifiedDigest(t *testing.T) {
	entry := func(root string) string {
		raw, err := os.ReadFile(filepath.Join(root, "kubernetes", "ci", "ci.autark8s.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	given := "sha256:" + strings.Repeat("ab", 32)
	for name, c := range map[string]struct {
		flags []string
		want  string
	}{
		"the release's artifact": {nil, "    digest: " + fakeDigest("v0.0.1") + "\n"},
		"a digest given":         {[]string{"--digest", given}, "    digest: " + given + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t)
			args := append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1")...)
			if _, err := run(t, append(args, c.flags...)...); err != nil {
				t.Fatal(err)
			}
			if got := entry(root); !strings.Contains(got, c.want) {
				t.Errorf("the entry file lacks %q:\n%s", c.want, got)
			}
		})
	}
}

func TestClusterAddFromAnotherArtifactWithoutItsDigestWritesNothing(t *testing.T) {
	for name, artifact := range map[string]string{
		"a mirror": "oci://registry.example.com/mirror/kubernetes",
		"a fork":   "oci://ghcr.io/example-org/autark8s/kubernetes",
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t)
			before := projectTree(t, root)
			_, err := run(t, append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1", "--artifact", artifact)...)...)
			if err == nil || !strings.Contains(err.Error(), "--digest") {
				t.Fatalf("got %v, want --digest named", err)
			}
			if !maps.Equal(before, projectTree(t, root)) {
				t.Error("a refused run changed the project")
			}
		})
	}
}

func TestClusterAddWithAPlatformReleaseThatDoesNotVerifyWritesNothing(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.0.1": "bad signature"}},
		append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}

func TestClusterAddSaysTheRepositoryIsMissingBeforeItAsksForAnything(t *testing.T) {
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	_, err := run(t, "--project", root, "cluster", "add")
	if err == nil || !strings.Contains(err.Error(), "autark8s repo set") {
		t.Errorf("got %v, want the repo.url message", err)
	}
}

// clusterArgs are cluster add's arguments for the cluster name on host-1 with a state bucket, then extra.
func clusterArgs(name string, extra ...string) []string {
	return append([]string{"cluster", "add", name, "--host", "host-1", "--api-hostname", "k8s." + name + ".infra.example.com",
		"--state-s3-bucket", "state", "--state-s3-endpoint", "https://s3.example.com", "--state-s3-region", "region-1", "--apply"}, extra...)
}

// clusterProject makes a project with host-1 and an admin's throwaway age key, ready for a cluster.
func clusterProject(t *testing.T) string {
	t.Helper()
	needTools(t)
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	setRepo(t, root)
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "admin", "add", "ada", "--age", testAgeRecipient(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "host", "add", "host-1", "--address", "198.51.100.10", "--region", "fsn1.hetzner", "--cpus", "4", "--memory-mib", "65536", "--apply"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "topology", "hosts", "host-1.yaml"), []byte(topologytest.Host(t, "name: host-1\naddress: 198.51.100.10\nstorage:\n  volume_groups:\n    vms: { on: a }\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestClusterAddWarnsOnlyWhenItCannotVerifyTheArtifact(t *testing.T) {
	root := clusterProject(t)
	for cluster, c := range map[string]struct {
		artifact string
		warns    bool
	}{
		"ci":   {"oci://ghcr.io/a-h-i/autark8s/kubernetes", false},
		"prod": {"oci://registry.example.com/autark8s/kubernetes", true},
	} {
		out, err := run(t, append([]string{"--project", root}, clusterArgs(cluster, "--modules", "../m", "--artifact", c.artifact, "--tag", "v0.0.1", "--digest", fakeDigest("v0.0.1"))...)...)
		if err != nil {
			t.Fatal(err)
		}
		if warns := strings.Contains(out, "warning:"); warns != c.warns {
			t.Errorf("%s: warns %v, want %v:\n%s", c.artifact, warns, c.warns, out)
		}
	}
}

func TestClusterAddPinsTheModulesOnGhcrByTheirVerifiedDigest(t *testing.T) {
	root := clusterProject(t)
	for cluster, c := range map[string]struct{ modules, at, pin string }{
		"ghcr":   {"oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.1.0", "oci://ghcr.io/a-h-i/autark8s/tofu//", "?digest=" + fakeDigest("v0.1.0")},
		"digest": {"oci://ghcr.io/a-h-i/autark8s/tofu?digest=sha256:abc", "oci://ghcr.io/a-h-i/autark8s/tofu//", "?digest=sha256:abc"},
		"mirror": {"oci://registry.example.com/autark8s/tofu?tag=v0.1.0", "oci://registry.example.com/autark8s/tofu//", "?tag=v0.1.0"},
		"folder": {"../../../platform/tofu/modules", "../../../platform/tofu/modules/", ""},
	} {
		if _, err := run(t, append([]string{"--project", root}, clusterArgs(cluster, "--modules", c.modules, "--tag", "v0.0.1")...)...); err != nil {
			t.Fatalf("%s: %v", cluster, err)
		}
		main, err := os.ReadFile(filepath.Join(root, "tofu", "clusters", cluster, "main.tf"))
		if err != nil {
			t.Fatal(err)
		}
		for _, module := range []string{"cluster", "cluster-host"} {
			if want := `"` + c.at + module + c.pin + `"`; !strings.Contains(string(main), want) {
				t.Errorf("%s: main.tf has no source %s:\n%s", cluster, want, main)
			}
		}
	}
}

func TestClusterAddWritesNothingWhenTheModulesAreNotVerified(t *testing.T) {
	root := clusterProject(t)
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.1.0": "no matching signatures"}},
		append([]string{"--project", root}, clusterArgs("ci", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.1.0", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "no matching signatures") {
		t.Errorf("error %v, want what cosign said", err)
	}
	if _, err := os.Stat(filepath.Join(root, "topology", "clusters", "ci.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("wrote the cluster: %v", err)
	}
}

func TestClusterAddLeavesTheFilesThatFollowToTheSyncItNames(t *testing.T) {
	root := clusterProject(t)
	add := append([]string{"--project", root}, clusterArgs("ci", "--modules", "../modules", "--tag", "v0.0.1")...)
	settings := filepath.Join(root, "autark8s.yaml")
	before, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, settings, string(before)+"\nobservability: { ingest: { url: http://plain.example.com } }\n")
	if _, err := run(t, add...); err == nil || !strings.Contains(err.Error(), "observability.ingest.url") {
		t.Errorf("a URL that can't be used: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "topology", "clusters", "ci.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("wrote the cluster: %v", err)
	}

	writeFile(t, settings, string(before))
	out, err := run(t, add...)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "`autark8s cluster sync ci --files-only`\n")
	if _, err := run(t, "--project", root, "cluster", "sync", "ci", "--check"); err == nil || !strings.Contains(err.Error(), "run `autark8s cluster sync ci --files-only`\n  would create kubernetes/ci/cluster-vars.yaml") {
		t.Errorf("before the sync: %v", err)
	}
	if _, err := run(t, "--project", root, "cluster", "sync", "ci", "--files-only"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "--project", root, "cluster", "sync", "ci", "--check"); err != nil {
		t.Error(err)
	}
	vars := filepath.Join(root, "kubernetes", "ci", "cluster-vars.yaml")
	written, err := os.ReadFile(vars)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, vars, string(written)+"# behind\n")
	if _, err := run(t, "--project", root, "cluster", "sync", "ci", "--check"); err == nil || !strings.Contains(err.Error(), "run `autark8s cluster sync ci`\n  would change kubernetes/ci/cluster-vars.yaml") {
		t.Errorf("files behind the topology: %v", err)
	}
}

func TestClusterAddSaysWhatItWroteAndWhatComesNextWithoutAPrivateKey(t *testing.T) {
	root := clusterProject(t)
	out, err := runVerified(t, fakeVerifier{}, append([]string{"--project", root}, clusterArgs("ci", "--modules", "../modules", "--tag", "v0.0.1")...)...)
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(out, "set state.default.s3.bucket to state\n\n")
	after = regexp.MustCompile(`ssh-ed25519 [A-Za-z0-9+/=]+ flux-ci`).ReplaceAllString(after, "PUBLIC-KEY")
	want := strings.Join([]string{
		"created topology/clusters/ci.yaml",
		"created talos/ci/",
		"created tofu/clusters/ci/",
		"created kubernetes/ci/",
		"changed autark8s.yaml",
		"changed .sops.yaml",
		"next:",
		" 1. add this public key to the project's Git repository as a read-only deploy key named flux-ci",
		"    PUBLIC-KEY",
		" 2. fill in the state bucket's credentials, as an admin: `sops edit tofu/clusters/ci/backend.sops.yaml`",
		" 3. add its workers in topology/clusters/ci.yaml",
		" 4. at your DNS provider, add an A record for k8s.ci.infra.example.com with the IPv4 address of its control plane's host, or have autark8s make the records: `autark8s dns provider add <provider> --driver <driver> --set-infra`",
		" 5. make the files that follow: `autark8s cluster sync ci --files-only`",
		" 6. check the project: `mise run check`",
		" 7. commit and push",
		" 8. once its hosts are installed: configure them, which makes the cluster's bridge: `autark8s host configure host-1`",
		"",
	}, "\n")
	if after != want {
		t.Errorf("printed:\n%s\nwant:\n%s", after, want)
	}
}

func TestClusterAddGivesTheClusterAPostQuantumAgeKey(t *testing.T) {
	root := clusterProject(t)
	if _, err := run(t, append([]string{"--project", root}, clusterArgs("ci", "--modules", "../modules", "--tag", "v0.0.1")...)...); err != nil {
		t.Fatal(err)
	}
	settings, err := project.ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := age.ParseHybridRecipient(settings.Clusters["ci"].AgeKey); err != nil {
		t.Errorf("clusters.ci.age_key is not post-quantum: %v", err)
	}
}

func TestClusterAddRefusesAClusterThatExistsBeforeItVerifiesTheModules(t *testing.T) {
	root := clusterProject(t)
	if _, err := runVerified(t, fakeVerifier{}, append([]string{"--project", root}, clusterArgs("ci", "--modules", "../modules", "--tag", "v0.0.1")...)...); err != nil {
		t.Fatal(err)
	}
	_, err := runVerified(t, fakeVerifier{refuse: map[string]string{"v0.1.0": "no matching signatures"}},
		append([]string{"--project", root}, clusterArgs("ci", "--modules", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.1.0", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "clusters.ci is in autark8s.yaml already") {
		t.Errorf("error %v, want the refusal of a cluster that exists", err)
	}
}

func TestClusterAddTakesTheCLIsReleaseUnlessTheModulesAreGiven(t *testing.T) {
	root := clusterProject(t)
	for cluster, c := range map[string]struct{ version, modules, want string }{
		"own":   {"0.2.0", "", "oci://ghcr.io/a-h-i/autark8s/tofu//cluster?digest=" + fakeDigest("v0.2.0")},
		"given": {"0.2.0", "oci://ghcr.io/a-h-i/autark8s/tofu?tag=v0.1.0", "oci://ghcr.io/a-h-i/autark8s/tofu//cluster?digest=" + fakeDigest("v0.1.0")},
		"dev":   {"dev", "../modules", "../modules/cluster"},
	} {
		args := append([]string{"--project", root}, clusterArgs(cluster, "--tag", "v0.0.1")...)
		if c.modules != "" {
			args = append(args, "--modules", c.modules)
		}
		if _, err := runBuild(t, c.version, fakeVerifier{}, args...); err != nil {
			t.Fatalf("%s: %v", cluster, err)
		}
		main, err := os.ReadFile(filepath.Join(root, "tofu", "clusters", cluster, "main.tf"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(main), `"`+c.want+`"`) {
			t.Errorf("%s: main.tf has no source %s:\n%s", cluster, c.want, main)
		}
	}
}

func TestClusterAddWithoutModulesFailsOnABuildThatIsNotARelease(t *testing.T) {
	root := clusterProject(t)
	_, err := runBuild(t, "dev", fakeVerifier{}, append([]string{"--project", root}, clusterArgs("ci", "--tag", "v0.0.1")...)...)
	if err == nil || !strings.Contains(err.Error(), "not a release: pass --modules") {
		t.Errorf("error %v, want the build is not a release", err)
	}
	if _, err := os.Stat(filepath.Join(root, "topology", "clusters", "ci.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("wrote the cluster: %v", err)
	}
}

func TestClusterAddTakesTheCLIsReleaseOfThePlatformUnlessTheFlagsGiveAnother(t *testing.T) {
	root := clusterProject(t)
	for name, c := range map[string]struct {
		version string
		flags   []string
		want    string
		fails   string
	}{
		"own":        {"0.2.0", nil, "oci://ghcr.io/a-h-i/autark8s/kubernetes\n  ref:\n    tag: v0.2.0", ""},
		"other-tag":  {"0.2.0", []string{"--tag", "v0.1.0"}, "oci://ghcr.io/a-h-i/autark8s/kubernetes\n  ref:\n    tag: v0.1.0", ""},
		"mirror":     {"0.2.0", []string{"--artifact", "oci://registry.example.com/k", "--tag", "v0.1.0", "--digest", fakeDigest("v0.1.0")}, "oci://registry.example.com/k\n  ref:\n    tag: v0.1.0", ""},
		"mirror-own": {"0.2.0", []string{"--artifact", "oci://registry.example.com/k", "--digest", fakeDigest("v0.2.0")}, "oci://registry.example.com/k\n  ref:\n    tag: v0.2.0", ""},
		"dev":        {"dev", nil, "", "not a release: pass --tag"},
		"dev-tag":    {"dev", []string{"--tag", "v0.1.0"}, "oci://ghcr.io/a-h-i/autark8s/kubernetes\n  ref:\n    tag: v0.1.0", ""},
	} {
		_, err := runBuild(t, c.version, fakeVerifier{}, append(append([]string{"--project", root}, clusterArgs(name, "--modules", "../m")...), c.flags...)...)
		if c.fails != "" {
			if err == nil || !strings.Contains(err.Error(), c.fails) {
				t.Errorf("%s: error %v, want %q", name, err, c.fails)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sync, err := os.ReadFile(filepath.Join(root, "kubernetes", name, name+".autark8s.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(sync), c.want) {
			t.Errorf("%s: %s.autark8s.yaml lacks %q:\n%s", name, name, c.want, sync)
		}
	}
}

func TestClusterAddOutsideATerminalNamesEveryMissingValueAndTheStateOnlyWithoutADefault(t *testing.T) {
	root := clusterProject(t)
	_, err := run(t, "--project", root, "cluster", "add", "--tag", "v0.0.1", "--modules", "../m")
	if err == nil || err.Error() != "missing <name>, --host, --state-s3-bucket, --state-s3-endpoint, --state-s3-region" {
		t.Fatalf("got %v", err)
	}
	given := clusterArgs("ci", "--tag", "v0.0.1", "--modules", "../m", "--api-hostname", "api.ci.infra.example.com")
	if _, err := run(t, append([]string{"--project", root}, given...)...); err != nil {
		t.Fatal(err)
	}
	if got := apiName(t, root); got != "api.ci.infra.example.com" {
		t.Errorf("api_hostname is %q", got)
	}
	_, err = run(t, "--project", root, "cluster", "add", "second", "--tag", "v0.0.1", "--modules", "../m")
	if err == nil || err.Error() != "missing --host" {
		t.Errorf("with a default: got %v", err)
	}
	_, err = run(t, "--project", root, "cluster", "add", "second", "--host", "host-1", "--api-hostname", "k8s.second.infra.example.com", "--state-s3-bucket", "other", "--tag", "v0.0.1", "--modules", "../m")
	if err == nil || err.Error() != "missing --state-s3-endpoint, --state-s3-region" {
		t.Errorf("one state flag: got %v", err)
	}
}

func TestClusterAddAsksForTheSameValuesInATerminal(t *testing.T) {
	root := clusterProject(t)
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(iotest.OneByteReader(strings.NewReader("ci\nhost-1\nk8s.ci.infra.example.com\nstate\nhttps://s3.example.com\nregion-1\ny\n"))))
	cmd.SetArgs([]string{"--project", root, "cluster", "add", "--tag", "v0.0.1", "--modules", "../m"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	raw, err := os.ReadFile(filepath.Join(root, "tofu", "clusters", "ci", "versions.tf"))
	if err != nil || !strings.Contains(string(raw), `"state"`) || !strings.Contains(out.String(), "set state.default.s3.bucket to state\n") {
		t.Errorf("versions.tf %s, %v; output:\n%s", raw, err, out.String())
	}
}
