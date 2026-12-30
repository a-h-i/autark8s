// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// clusterProject is a project with host-1 and the admin ada, whose age key is a throwaway one; it skips without the
// tools a cluster's secrets need.
func clusterProject(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"sops", "talosctl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	root := projectWithHost(t)
	if _, err := Init(root, Platform{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := addAge(t, root, "ada", testAge("ada")); err != nil {
		t.Fatal(err)
	}
	if err := setValue(root, []string{"repo", "url"}, "ssh://git@github.com/example-org/example-project"); err != nil {
		t.Fatal(err)
	}
	if err := setValue(root, []string{"dns", "infra", "zone"}, "infra.example.com"); err != nil {
		t.Fatal(err)
	}
	return root
}

func newCluster(name string, state *S3State) NewCluster {
	c := goodCluster()
	c.Name, c.APIHostname = name, "k8s."+name+".infra.example.com"
	n := NewCluster{Topology: c, Tofu: TofuRoot{Modules: "../modules"}, Kubernetes: KubernetesFolder{Artifact: "oci://ghcr.io/a-h-i/autark8s/kubernetes", Tag: "v0.1.0", Digest: "sha256:" + strings.Repeat("ab", 32)}}
	n.Tofu.State.S3 = state
	return n
}

var bucketA = &S3State{Bucket: "bucket-a", Endpoint: "https://s3.example.com", Region: "region-1"}

// tree lists every file under root but .git, with its content.
func tree(t *testing.T, root string) map[string]string {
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

// stubEntailed is an Entailed that writes what write does to paths.
type stubEntailed struct {
	paths []string
	write func() error
}

func (s stubEntailed) Paths() []string { return s.paths }

func (s stubEntailed) Write(context.Context, tool.Env) error { return s.write() }

// noVerifier is for artifacts that need no verification.
type noVerifier struct{}

func (noVerifier) Artifact(string, string) (string, error) {
	return "", errors.New("nothing to verify")
}

func entailsNothing() (Entailed, error) { return stubEntailed{write: func() error { return nil }}, nil }

func addCluster(t *testing.T, root string, c NewCluster) (ClusterAdded, error) {
	t.Helper()
	return AddCluster(context.Background(), tooltest.Env(t, root), c, noVerifier{}, entailsNothing)
}

// sopsRecipientsOf returns the age recipients the encrypted file is encrypted to, failing when it is not encrypted.
func sopsRecipientsOf(t *testing.T, path string) []string {
	t.Helper()
	var file struct {
		SOPS struct {
			MAC string `yaml:"mac"`
			Age []struct {
				Recipient string `yaml:"recipient"`
			} `yaml:"age"`
		} `yaml:"sops"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &file); err != nil || file.SOPS.MAC == "" {
		t.Fatalf("%s is not encrypted: %v", path, err)
	}
	var all []string
	for _, a := range file.SOPS.Age {
		all = append(all, a.Recipient)
	}
	return all
}

func TestAddClusterWritesEveryPartAndItsSecretsEncryptedToTheAdmins(t *testing.T) {
	root := clusterProject(t)
	added, err := addCluster(t, root, newCluster("ci", bucketA))
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"topology/clusters/ci.yaml", "talos/ci/patches/all/.gitkeep", "talos/ci/patches/pools/controlplane/.gitkeep",
		"tofu/clusters/ci/versions.tf", "kubernetes/ci/kustomization.yaml", "talos/ci/kubernetes-ca.crt",
	} {
		if !slices.Contains(added.Created, filepath.Join(root, rel)) {
			t.Errorf("%s is not created", rel)
		}
	}
	for _, rel := range []string{"talos/ci/bootstrap.sops.yaml", "talos/ci/secrets.sops.yaml", "tofu/clusters/ci/state.sops.yaml", "tofu/clusters/ci/backend.sops.yaml"} {
		if got := sopsRecipientsOf(t, filepath.Join(root, rel)); !slices.Equal(got, []string{testAge("ada")}) {
			t.Errorf("%s is encrypted to %v, want the admin's key alone", rel, got)
		}
	}
	if want := []string{filepath.Join(root, "tofu/clusters/ci/backend.sops.yaml")}; !slices.Equal(added.Skeletons, want) {
		t.Errorf("skeletons %v, want %v", added.Skeletons, want)
	}
	if !strings.HasPrefix(added.DeployKey, "ssh-ed25519 ") || !strings.HasSuffix(added.DeployKey, " flux-ci") {
		t.Errorf("deploy key %q", added.DeployKey)
	}
	raw, _ := os.ReadFile(filepath.Join(root, "talos/ci/kubernetes-ca.crt"))
	if block, _ := pem.Decode(raw); block == nil {
		t.Error("kubernetes-ca.crt is not PEM")
	} else if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		t.Errorf("kubernetes-ca.crt: %v", err)
	}
	settings, err := ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	recipient := settings.Clusters["ci"].AgeKey
	if ageRecipient(recipient) != nil || !added.StateDefault || settings.State.Default == nil || *settings.State.Default.S3 != *bucketA {
		t.Errorf("project file: cluster key %q, state %+v (set: %v)", recipient, settings.State, added.StateDefault)
	}
	if current, err := SOPSIsCurrent(root); err != nil || !current {
		t.Errorf(".sops.yaml is not current: %v", err)
	}
	if config, _ := os.ReadFile(filepath.Join(root, SOPSFile)); !strings.Contains(string(config), recipient) {
		t.Error(".sops.yaml does not name the cluster's key")
	}
	for path := range tree(t, root) {
		if strings.Contains(filepath.Base(path), ".sops.yaml.") {
			t.Errorf("a temporary file is left: %s", path)
		}
	}
}

func TestASecondClusterTakesTheProjectDefaultAndOneWithItsOwnLeavesIt(t *testing.T) {
	root := clusterProject(t)
	if _, err := addCluster(t, root, newCluster("ci", bucketA)); err != nil {
		t.Fatal(err)
	}
	second, err := addCluster(t, root, newCluster("second", nil))
	if err != nil {
		t.Fatal(err)
	}
	own := &S3State{Bucket: "bucket-b", Endpoint: "https://s3.example.org", Region: "region-2"}
	if _, err := addCluster(t, root, newCluster("third", own)); err != nil {
		t.Fatal(err)
	}
	versions := func(c string) string {
		raw, _ := os.ReadFile(filepath.Join(root, "tofu/clusters", c, "versions.tf"))
		return string(raw)
	}
	if second.StateDefault || !strings.Contains(versions("second"), `"bucket-a"`) || !strings.Contains(versions("third"), `"bucket-b"`) {
		t.Errorf("second: default set %v, versions.tf:\n%s", second.StateDefault, versions("second"))
	}
	if s, _ := ReadSettings(root); *s.State.Default.S3 != *bucketA {
		t.Errorf("the default became %+v", *s.State.Default.S3)
	}
}

func TestAddClusterRefusesAClusterWithAnyPartAndWritesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(root string)
		says    string
	}{
		"its topology file": {func(root string) {
			_ = writeNew(filepath.Join(root, "topology/clusters/ci.yaml"), []byte("name: ci\n"))
		}, "already exists"},
		"its Talos folder": {func(root string) { _ = os.MkdirAll(filepath.Join(root, "talos/ci"), 0o755) }, "already exists"},
		"its key in the project file": {func(root string) {
			_ = setValue(root, []string{"clusters", "ci", "age_key"}, testAge("old ci"))
		}, "clusters.ci"},
		"a .sops.yaml behind the project file": {func(root string) {
			_ = os.WriteFile(filepath.Join(root, SOPSFile), []byte("creation_rules: []\n"), 0o644)
		}, "secret sync"},
		"no state": {nil, "no state backend"},
		"an API name outside the infra zone": {func(root string) {
			_ = setValue(root, []string{"dns", "infra", "zone"}, "other.example.org")
		}, "not below the cluster's infra zone ci.other.example.org"},
		"no infra zone": {func(root string) {
			_ = SetIngest(root, Ingest{URL: "https://ingest.example.com/acme"})
			_ = setValue(root, []string{"dns", "infra", "zone"}, "")
		}, "states no dns.infra.zone"},
	} {
		root := clusterProject(t)
		if c.prepare != nil {
			c.prepare(root)
		}
		before := tree(t, root)
		state := bucketA
		if name == "no state" {
			state = nil
		}
		_, err := addCluster(t, root, newCluster("ci", state))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want an error saying %q", name, err, c.says)
		}
		if after := tree(t, root); !maps.Equal(before, after) {
			t.Errorf("%s: a refused run changed the project", name)
		}
	}
}

func TestAddClusterThatFailsAfterItsFirstWriteLeavesTheProjectAsItWasWithItsEmptyFolders(t *testing.T) {
	root := clusterProject(t)
	clusters := filepath.Join(root, "tofu", "clusters")
	if err := os.MkdirAll(clusters, 0o755); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	if err := os.Chmod(clusters, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(clusters, 0o755) })
	_, err := addCluster(t, root, newCluster("ci", bucketA))
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("got %v, want a permission error", err)
	}
	if after := tree(t, root); !maps.Equal(before, after) {
		t.Errorf("the project changed: %d files before, %d after", len(before), len(after))
	}
	if _, err := os.Stat(filepath.Join(root, "talos", "ci")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("talos/ci/ is left behind")
	}
}

func TestAddClusterThatFailsOnItsLastStepPutsBothProjectFilesBack(t *testing.T) {
	root := clusterProject(t)
	before := tree(t, root)
	sops := filepath.Join(root, SOPSFile)
	if err := os.Chmod(sops, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sops, 0o644) })
	_, err := addCluster(t, root, newCluster("ci", bucketA))
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("got %v, want a permission error", err)
	}
	after := tree(t, root)
	for path, content := range before {
		if after[path] != content {
			t.Errorf("%s changed or is gone", path)
		}
	}
	if len(after) != len(before) {
		t.Errorf("%d files and folders before, %d after", len(before), len(after))
	}
}

func TestAddClusterThatFailsToWriteWhatItEntailsPutsBackEveryFileThatChanged(t *testing.T) {
	root := clusterProject(t)
	changed, removed := "kubernetes/settings/dns-vars.yaml", "kubernetes/settings/repo-vars.yaml"
	created := "kubernetes/new/folder/vars.yaml"
	if err := os.WriteFile(filepath.Join(root, removed), []byte("data: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	broken := errors.New("broken halfway")
	_, err := AddCluster(context.Background(), tooltest.Env(t, root), newCluster("ci", bucketA), noVerifier{}, func() (Entailed, error) {
		return stubEntailed{[]string{changed, removed, created}, func() error {
			return errors.Join(os.WriteFile(filepath.Join(root, changed), []byte("changed\n"), 0o644),
				os.Remove(filepath.Join(root, removed)), writeNew(filepath.Join(root, created), []byte("new\n")), broken)
		}}, nil
	})
	if !errors.Is(err, broken) || strings.Contains(err.Error(), "undo:") {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

func TestAddClusterThatCannotUndoNamesWhatIsLeft(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	root := clusterProject(t)
	talos := filepath.Join(root, "talos")
	t.Cleanup(func() { _ = os.Chmod(talos, 0o755) })
	broken := errors.New("broken")
	added, err := AddCluster(context.Background(), tooltest.Env(t, root), newCluster("ci", bucketA), noVerifier{}, func() (Entailed, error) {
		if err := os.Chmod(talos, 0o555); err != nil {
			return nil, err
		}
		return nil, broken
	})
	left := filepath.Join(talos, "ci")
	if !errors.Is(err, broken) || !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), "undo: ") || !strings.Contains(err.Error(), left) {
		t.Fatalf("got %v, want the cause and %s as left", err, left)
	}
	if len(added.Created) != 0 {
		t.Errorf("a failed run reports %v as created", added.Created)
	}
	if settings, err := ReadSettings(root); err != nil || settings.Clusters["ci"].AgeKey != "" {
		t.Errorf("the project file is not put back: %v", err)
	}
}

func TestKubernetesCASaysWhatIsWrongWithTheBundle(t *testing.T) {
	for bundle, says := range map[string]string{
		"certs: [":                       "is not YAML: yaml:",
		"certs: {}":                      "certs.k8s.crt is empty",
		"certs:\n  k8s:\n    crt: '!!!'": "is not base64: illegal base64",
	} {
		if _, err := kubernetesCA([]byte(bundle)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", bundle, err, says)
		}
	}
}

func TestAddClusterRefusesLeftoverACMEEmailAndInvalidCertificates(t *testing.T) {
	for name, tc := range map[string]struct{ edit, want string }{
		"leftover acme_email":  {"dns:\n  acme_email: admin@example.com\n  infra: { zone: infra.example.com }\n", "autark8s update"},
		"null acme_email":      {"dns:\n  acme_email: null\n  infra: { zone: infra.example.com }\n", "autark8s update"},
		"invalid certificates": {"dns:\n  infra: { zone: infra.example.com }\ncertificates:\n  issuers: {}\n", "certificates.issuers"},
		"missing ca_roots":     {"dns:\n  infra: { zone: infra.example.com }\ncertificates:\n  issuers:\n    corp:\n      acme: { server: https://acme.corp.internal/dir, challenge: dns01, ca_roots: [trust/gone.pem] }\n", "trust/gone.pem: certificates.issuers.corp.acme.ca_roots names it, but there is no such file"},
		"empty ca_roots":       {"dns:\n  infra: { zone: infra.example.com }\ncertificates:\n  issuers:\n    corp:\n      acme: { server: https://acme.corp.internal/dir, challenge: dns01, ca_roots: [] }\n", "autark8s.yaml: certificates.issuers.corp.acme.ca_roots must be a list of paths"},
	} {
		t.Run(name, func(t *testing.T) {
			root := projectWithHost(t)
			write := func(rel, s string) {
				if err := os.WriteFile(filepath.Join(root, rel), []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(File, "observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n"+tc.edit)
			before := tree(t, root)
			_, err := addCluster(t, root, newCluster("ci", bucketA))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if !maps.Equal(before, tree(t, root)) {
				t.Error("AddCluster changed files on refusal")
			}
		})
	}
}

func TestUnrelatedCommandsIgnoreMalformedCertificates(t *testing.T) {
	root := t.TempDir()
	if cmd := exec.Command("git", "init", "-q", root); cmd.Run() != nil {
		t.Fatal("git init failed")
	}
	const badCerts = "certificates:\n  issuers:\n    selfsigned:\n      acme:\n        server: http://bad\n"
	content := badCerts + "repo:\n  url: ssh://git@github.com/o/old\n"
	if err := os.WriteFile(filepath.Join(root, File), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AddAdmin(context.Background(), tooltest.Env(t, root), "ada", AdminKeys{Age: testAge("ada")}); err != nil {
		t.Fatalf("AddAdmin failed: %v", err)
	}
	u, err := gitrepo.ParseURL("ssh://git@github.com/o/new")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetRepo(root, Repo{URL: u}); err != nil {
		t.Fatalf("SetRepo failed: %v", err)
	}
	if _, err := RenderSOPS(root); err != nil {
		t.Fatalf("RenderSOPS failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), badCerts) {
		t.Errorf("certificates section was altered:\n%s", got)
	}
}

func TestAddClusterSeedsCertificateIssuersFromProject(t *testing.T) {
	t.Run("declared ACME issuers sorted", func(t *testing.T) {
		root := clusterProject(t)
		const company = "    company-ca: { acme: { server: https://acme.corp.internal/directory, challenge: dns01 } }\n"
		p := filepath.Join(root, File)
		orig, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		updated := strings.Replace(string(orig), "  issuers:\n", "  issuers:\n"+company, 1)
		if updated == string(orig) {
			t.Fatalf("starter autark8s.yaml missing certificates.issuers:\n%s", orig)
		}
		if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := addCluster(t, root, newCluster("ci", bucketA)); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(topology.ClusterFile(root, "ci"))
		if err != nil {
			t.Fatal(err)
		}
		want := "# Certificate issuers this cluster runs: names from certificates.issuers in autark8s.yaml, and/or selfsigned.\ncertificates:\n  issuers: [company-ca, letsencrypt-dns01]\n"
		if !strings.Contains(string(raw), want) {
			t.Errorf("topology/clusters/ci.yaml missing %q:\n%s", want, raw)
		}
	})
	t.Run("omitted when project declares none", func(t *testing.T) {
		root := clusterProject(t)
		if err := editProject(root, func(doc *yaml.Node) error {
			for i := 0; i+1 < len(doc.Content); i += 2 {
				if doc.Content[i].Value == "certificates" {
					doc.Content = append(doc.Content[:i], doc.Content[i+2:]...)
					break
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := addCluster(t, root, newCluster("ci", bucketA)); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(topology.ClusterFile(root, "ci"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "certificates:") {
			t.Errorf("topology/clusters/ci.yaml unexpectedly set certificates:\n%s", raw)
		}
	})
}
