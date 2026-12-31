// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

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
	"sync"
	"syscall"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// addable is a project with host-1 and the admin ada, whose age key is a throwaway one, ready for a cluster; it skips without the
// tools a cluster's secrets need.
func addable(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"sops", "talosctl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	root := t.TempDir()
	if _, err := project.Init(root, project.Platform{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "topology/hosts/host-1.yaml", topologytest.Host(t, "name: host-1\nstorage: { volume_groups: { vms: { on: a }, data: { on: b } } }\n"))
	setIn(t, root, ada(t), "admins", "ada", "age_key")
	setIn(t, root, "ssh://git@github.com/example-org/example-project", "repo", "url")
	setIn(t, root, "infra.example.com", "dns", "infra", "zone")
	if _, err := project.RenderSOPS(root, keysOf(t, root)); err != nil {
		t.Fatal(err)
	}
	return root
}

var adaKey = sync.OnceValues(func() (string, error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", err
	}
	return id.Recipient().String(), nil
})

func ada(t *testing.T) string {
	t.Helper()
	key, err := adaKey()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// setIn sets a value of the project file.
func setIn(t *testing.T, root, value string, path ...string) {
	t.Helper()
	changeSettings(t, root, func(settings *yamledit.Node) { settings.Set(value, path...) })
}

func changeSettings(t *testing.T, root string, change func(settings *yamledit.Node)) {
	t.Helper()
	file, err := yamledit.Parse([]byte(textOf(t, root, project.File)))
	if err != nil {
		t.Fatal(err)
	}
	change(file.Docs()[0])
	text, err := file.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, project.File, string(text))
}

func keysOf(t *testing.T, root string) project.Keys {
	t.Helper()
	settings, err := project.ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	return settings.Keys
}

func newCluster(name string, state *project.S3State) project.NewCluster {
	c := project.Cluster{
		Name: name, Data: "internal", TalosVersion: project.DefaultTalosVersion, KubernetesVersion: project.DefaultKubernetesVersion,
		APIHostname: "k8s." + name + ".infra.example.com", Hosts: []string{"host-1"}, StoragePool: "vms",
	}
	n := project.NewCluster{Topology: c, Tofu: project.TofuRoot{Modules: "../modules"}, Kubernetes: project.KubernetesFolder{Artifact: "oci://ghcr.io/a-h-i/autark8s/kubernetes", Tag: "v0.1.0", Digest: "sha256:" + strings.Repeat("ab", 32)}}
	n.Tofu.State.S3 = state
	return n
}

var bucketA = &project.S3State{Bucket: "bucket-a", Endpoint: "https://s3.example.com", Region: "region-1"}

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

func entailsNothing(*Resolved) (Entailed, error) {
	return stubEntailed{write: func() error { return nil }}, nil
}

func addCluster(t *testing.T, root string, c project.NewCluster) (ClusterAdded, error) {
	t.Helper()
	return addWith(t, root, c, noVerifier{}, entailsNothing)
}

func addWith(t *testing.T, root string, c project.NewCluster, verify project.ArtifactVerifier, entail func(*Resolved) (Entailed, error)) (ClusterAdded, error) {
	t.Helper()
	planned, err := Open(root).AddCluster(c, verify)
	if err != nil {
		return ClusterAdded{}, err
	}
	return planned.Save(context.Background(), tooltest.Env(t, root), entail)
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
	root := addable(t)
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
		if got := sopsRecipientsOf(t, filepath.Join(root, rel)); !slices.Equal(got, []string{ada(t)}) {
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
	settings, err := project.ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	recipient := settings.Clusters["ci"].AgeKey
	if !strings.HasPrefix(recipient, "age1") || !added.StateDefault || settings.State.Default == nil || *settings.State.Default.S3 != *bucketA {
		t.Errorf("project file: cluster key %q, state %+v (set: %v)", recipient, settings.State, added.StateDefault)
	}
	if current, err := project.SOPSIsCurrent(root, settings.Keys); err != nil || !current {
		t.Errorf(".sops.yaml is not current: %v", err)
	}
	if config, _ := os.ReadFile(filepath.Join(root, project.SOPSFile)); !strings.Contains(string(config), recipient) {
		t.Error(".sops.yaml does not name the cluster's key")
	}
	for path := range tree(t, root) {
		if strings.Contains(filepath.Base(path), ".sops.yaml.") {
			t.Errorf("a temporary file is left: %s", path)
		}
	}
}

func TestASecondClusterTakesTheProjectDefaultAndOneWithItsOwnLeavesIt(t *testing.T) {
	root := addable(t)
	if _, err := addCluster(t, root, newCluster("ci", bucketA)); err != nil {
		t.Fatal(err)
	}
	second, err := addCluster(t, root, newCluster("second", nil))
	if err != nil {
		t.Fatal(err)
	}
	own := &project.S3State{Bucket: "bucket-b", Endpoint: "https://s3.example.org", Region: "region-2"}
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
	if s, _ := project.ReadSettings(root); *s.State.Default.S3 != *bucketA {
		t.Errorf("the default became %+v", *s.State.Default.S3)
	}
}

func TestAddClusterRefusesAClusterWithAnyPartAndWritesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(root string)
		says    string
	}{
		"its topology file": {func(root string) {
			writeFile(t, root, ciFile, "name: ci\n")
		}, "already exists"},
		"its Talos folder": {func(root string) { _ = os.MkdirAll(filepath.Join(root, "talos/ci"), 0o755) }, "already exists"},
		"its key in the project file": {func(root string) {
			setIn(t, root, ada(t), "clusters", "ci", "age_key")
		}, "clusters.ci"},
		"a .sops.yaml behind the project file": {func(root string) {
			_ = os.WriteFile(filepath.Join(root, project.SOPSFile), []byte("creation_rules: []\n"), 0o644)
		}, "secret sync"},
		"no state": {nil, "no state backend"},
		"an API name outside the infra zone": {func(root string) {
			setIn(t, root, "other.example.org", "dns", "infra", "zone")
		}, "not below the cluster's infra zone ci.other.example.org"},
		"no infra zone": {func(root string) {
			setIn(t, root, "https://ingest.example.com/acme", "observability", "ingest", "url")
			changeSettings(t, root, func(settings *yamledit.Node) { settings.Get("dns").Remove() })
		}, "states no dns.infra.zone"},
	} {
		root := addable(t)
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
	root := addable(t)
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
	root := addable(t)
	before := tree(t, root)
	sops := filepath.Join(root, project.SOPSFile)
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
	root := addable(t)
	changed, removed := "kubernetes/settings/dns-vars.yaml", "kubernetes/settings/repo-vars.yaml"
	created := "kubernetes/new/folder/vars.yaml"
	if err := os.WriteFile(filepath.Join(root, removed), []byte("data: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	broken := errors.New("broken halfway")
	_, err := addWith(t, root, newCluster("ci", bucketA), noVerifier{}, func(*Resolved) (Entailed, error) {
		return stubEntailed{[]string{changed, removed, created}, func() error {
			return errors.Join(os.WriteFile(filepath.Join(root, changed), []byte("changed\n"), 0o644),
				os.Remove(filepath.Join(root, removed)), project.WriteNew(filepath.Join(root, created), []byte("new\n")), broken)
		}}, nil
	})
	if !errors.Is(err, broken) || strings.Contains(err.Error(), "undo:") {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

func TestAddClusterThatFailsAfterWhatItEntailsChangedAFileOfTheClusterLeavesNothing(t *testing.T) {
	root := addable(t)
	before := tree(t, root)
	const own = "kubernetes/ci/kustomization.yaml"
	broken := errors.New("broken halfway")
	_, err := addWith(t, root, newCluster("ci", bucketA), noVerifier{}, func(*Resolved) (Entailed, error) {
		return stubEntailed{[]string{own}, func() error {
			return errors.Join(os.WriteFile(filepath.Join(root, own), []byte("changed\n"), 0o644), broken)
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
	root := addable(t)
	talos := filepath.Join(root, "talos")
	t.Cleanup(func() { _ = os.Chmod(talos, 0o755) })
	broken := errors.New("broken")
	added, err := addWith(t, root, newCluster("ci", bucketA), noVerifier{}, func(*Resolved) (Entailed, error) {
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
	if settings, err := project.ReadSettings(root); err != nil || settings.Clusters["ci"].AgeKey != "" {
		t.Errorf("the project file is not put back: %v", err)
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
			root := addable(t)
			write := func(rel, s string) {
				if err := os.WriteFile(filepath.Join(root, rel), []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(project.File, "observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n"+tc.edit)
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

func TestAddClusterSeedsCertificateIssuersFromProject(t *testing.T) {
	t.Run("declared ACME issuers sorted", func(t *testing.T) {
		root := addable(t)
		const company = "    company-ca: { acme: { server: https://acme.corp.internal/directory, challenge: dns01 } }\n"
		p := filepath.Join(root, project.File)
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
		root := addable(t)
		writeFile(t, root, project.File, withoutCertificates(t, root))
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

// withoutCertificates is the project file's text without its certificates.
func withoutCertificates(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, project.File))
	if err != nil {
		t.Fatal(err)
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	file.Docs()[0].Get("certificates").Remove()
	text, err := file.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// editingVerifier saves the project file as a person would while the command runs, after it has read it.
type editingVerifier struct{ path, text string }

func (v editingVerifier) Artifact(string, string) (string, error) {
	return "sha256:" + strings.Repeat("ab", 32), os.WriteFile(v.path, []byte(v.text), 0o644)
}

func TestAddClusterRefusesAFileThatWouldFailItsSchemaBeforeItMakesASecret(t *testing.T) {
	long := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		cluster project.NewCluster
		want    string
	}{
		"an API host name with a part too long": {newCluster(long, bucketA),
			"topology/clusters/" + long + ".yaml:\n  - at '/api_hostname': invalid hostname format\nnothing was written"},
		"a state endpoint the settings refuse": {newCluster("ci", &project.S3State{Bucket: "bucket-a", Endpoint: "HTTPS://s3.example.com", Region: "region-1"}),
			"autark8s.yaml:\n  - at '/state/default/s3/endpoint': failed pattern validation"},
	} {
		t.Run(name, func(t *testing.T) {
			root := addable(t)
			t.Setenv("PATH", "")
			before := tree(t, root)
			_, err := addCluster(t, root, c.cluster)
			if err == nil || err.Error() != c.want {
				t.Errorf("got %v, want %s", err, c.want)
			}
			if !maps.Equal(before, tree(t, root)) {
				t.Error("the project changed")
			}
		})
	}
}

func TestAddClusterRefusesSettingsItDidNotPlanFromBeforeItMakesASecret(t *testing.T) {
	root := addable(t)
	t.Setenv("PATH", "")
	settings := filepath.Join(root, project.File)
	want := tree(t, root)
	edited := want[settings] + "# saved meanwhile\n"
	c := newCluster("ci", bucketA)
	c.Kubernetes.Digest = ""
	_, err := addWith(t, root, c, editingVerifier{settings, edited}, entailsNothing)
	if refusal := "autark8s.yaml changed while this ran, and is kept as it is now: run this again"; err == nil || err.Error() != refusal {
		t.Errorf("got %v, want %s", err, refusal)
	}
	want[settings] = edited
	if got := tree(t, root); !maps.Equal(want, got) {
		t.Errorf("the project is not the one before plus the edit: %d entries, want %d", len(got), len(want))
	}
}

// whenRead runs then as the file at path is next opened to be read, before the reader gets its text.
func whenRead(t *testing.T, path string, then func()) {
	t.Helper()
	text, err := os.ReadFile(path)
	aside := path + ".aside"
	if err := errors.Join(err, syscall.Mkfifo(aside, 0o600), os.Rename(aside, path)); err != nil {
		t.Error(err)
		return
	}
	go func() {
		pipe, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			return
		}
		if err := errors.Join(os.WriteFile(aside, text, 0o644), os.Rename(aside, path)); err != nil {
			t.Error(err)
		}
		then()
		if _, err := pipe.Write(text); err != nil {
			t.Error(err)
		}
		_ = pipe.Close()
	}()
}

func TestAddClusterKeepsAnEditOfTheSettingsMadeJustBeforeItWritesThem(t *testing.T) {
	root := addable(t)
	settings, host := filepath.Join(root, project.File), filepath.Join(root, "topology/hosts/host-1.yaml")
	want := tree(t, root)
	edited := want[settings] + "# saved meanwhile\n"
	planned, err := Open(root).AddCluster(newCluster("ci", bucketA), noVerifier{})
	if err != nil {
		t.Fatal(err)
	}
	// Save reads the host before it makes the secrets and again before it writes, and .sops.yaml just before it writes the settings.
	whenRead(t, host, func() {
		whenRead(t, host, func() {
			whenRead(t, filepath.Join(root, project.SOPSFile), func() { writeFile(t, root, project.File, edited) })
		})
	})
	_, err = planned.Save(context.Background(), tooltest.Env(t, root), entailsNothing)
	refused(t, err, "autark8s.yaml changed while this ran, and is kept as it is now: run this again")
	want[settings] = edited
	if got := tree(t, root); !maps.Equal(want, got) {
		t.Errorf("the project is not the one before plus the edit: %d entries, want %d; the edit is kept: %t", len(got), len(want), got[settings] == edited)
	}
}

func TestAddClusterRefusesANameThePlatformsFilesCantHold(t *testing.T) {
	root := addable(t)
	const want = "no cluster is named on: YAML can read it as true, false or null, and the platform's files need it to be text"
	before := tree(t, root)
	_, err := addCluster(t, root, newCluster("on", bucketA))
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

// A vSwitch file that has no part in the new cluster stops it before an artifact is verified, so before any secret.
func TestAddClusterRefusesAWrongVSwitchFileBeforeItVerifiesTheModules(t *testing.T) {
	root := addable(t)
	writeFile(t, root, "topology/vswitches/old.yaml", "name: other\nclusters: {}\n")
	before := tree(t, root)
	c := newCluster("ci", bucketA)
	c.Tofu.Modules = release.ModuleArtifact + "?tag=v0.1.0"
	_, err := addWith(t, root, c, noVerifier{}, entailsNothing)
	if want := "topology/vswitches/old.yaml: name is other, but the file is old.yaml: correct the one that is wrong"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, tree(t, root)) {
		t.Error("the project changed")
	}
}

// beside gives the project the cluster prod with an ID of its own, a second host and a vSwitch with prod on it.
func beside(t *testing.T, root string) {
	t.Helper()
	writeFile(t, root, prodFile, topologytest.Cluster(t, "name: prod\nid: 1\ntelemetry: { signals: [logs] }\nnode_pools: { cps: { role: controlplane, nodes: { prod-1: { host: b } } } }\n"))
	writeFile(t, root, "topology/hosts/b.yaml", topologytest.Host(t, "name: b\naddress: 192.0.2.8\nstorage: { volume_groups: { vms: { on: disk } } }\n"))
	writeFile(t, root, otherSwitch, "name: storage\nvlan: 4001\nclusters:\n  prod: { addresses: [] }\n")
}

func TestAddClusterRefusesAFaultInWhatItUsesBeforeItVerifiesOrMakesASecret(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(t *testing.T, root string)
		says    string
	}{
		"an unknown section of the settings": {func(t *testing.T, root string) {
			writeFile(t, root, project.File, textOf(t, root, project.File)+"observabilty: {}\n")
		}, "observabilty"},
		"a fault in the default state": {func(t *testing.T, root string) {
			setIn(t, root, "HTTPS://s3.example.com", "state", "default", "s3", "endpoint")
		}, "/state/default/s3"},
		"a key that is none":    {func(t *testing.T, root string) { setIn(t, root, "age1x", "clusters", "prod", "age_key") }, "/clusters/prod/age_key"},
		"a root without a file": {func(t *testing.T, root string) { setList(t, root, "trust/gone.pem", "trust", "roots") }, "trust/gone.pem"},
		"a fault in the first host": {func(t *testing.T, root string) {
			writeFile(t, root, "topology/hosts/host-1.yaml", textOf(t, root, "topology/hosts/host-1.yaml")+"adress: 192.0.2.1\n")
		}, "adress"},
		"a fault in the second host": {func(t *testing.T, root string) {
			writeFile(t, root, "topology/hosts/b.yaml", textOf(t, root, "topology/hosts/b.yaml")+"adress: 192.0.2.1\n")
		}, "adress"},
		"a first host without a file": {func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "topology/hosts/host-1.yaml")); err != nil {
				t.Fatal(err)
			}
		}, "no host file for host-1"},
		"a second host without a file": {func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "topology/hosts/b.yaml")); err != nil {
				t.Fatal(err)
			}
		}, "no host file for b"},
		"a fault in another cluster's telemetry": {func(t *testing.T, root string) { edit(t, root, prodFile, "[logs]", "logs") }, "/telemetry/signals"},
		"a fault in the vSwitch it is on": {func(t *testing.T, root string) {
			writeFile(t, root, ciSwitch, "name: ingress\nvlan: 7\nclusters: { ci: { addresses: [] } }\n")
		}, "/vlan"},
		"two vSwitches that list it": {func(t *testing.T, root string) {
			writeFile(t, root, ciSwitch, "name: ingress\nvlan: 4000\nclusters: { ci: { addresses: [] } }\n")
			edit(t, root, otherSwitch, "prod:", "ci:")
		}, "more than one vSwitch file"},
	} {
		t.Run(name, func(t *testing.T) {
			root := addable(t)
			beside(t, root)
			c.prepare(t, root)
			before := tree(t, root)
			spec := newCluster("ci", bucketA)
			spec.Topology.Hosts = []string{"host-1", "b"}
			spec.Kubernetes.Digest = ""
			_, err := Open(root).AddCluster(spec, noVerifier{})
			refused(t, err, c.says)
			if !maps.Equal(before, tree(t, root)) {
				t.Error("the project changed")
			}
		})
	}
}

func setList(t *testing.T, root, value string, path ...string) {
	t.Helper()
	changeSettings(t, root, func(settings *yamledit.Node) { settings.Append(value, path...) })
}

func TestAddClusterWarnsOfAFaultItDoesNotUse(t *testing.T) {
	root := addable(t)
	beside(t, root)
	edit(t, root, prodFile, "talos_version: v1.15.0", "talos_version: 1.15.0")
	edit(t, root, otherSwitch, "vlan: 4001", "vlan: 7")
	p := Open(root)
	if _, err := p.AddCluster(newCluster("ci", bucketA), noVerifier{}); err != nil {
		t.Fatal(err)
	}
	if want := "warning: this command does not use what is wrong in " + prodFile + ", " + otherSwitch + ": run `autark8s check`"; p.Elsewhere() != want {
		t.Errorf("got %q, want %q", p.Elsewhere(), want)
	}
}

func TestABadNameUnderClustersDoesNotStopAddCluster(t *testing.T) {
	root := addable(t)
	setIn(t, root, ada(t), "clusters", "Stray", "age_key")
	if _, err := project.RenderSOPS(root, keysOf(t, root)); err != nil {
		t.Fatal(err)
	}
	if _, err := addCluster(t, root, newCluster("ci", bucketA)); err != nil {
		t.Error(err)
	}
}

func TestWhatAnAddedClusterEntailsIsPlannedFromAllClustersAndItsWrittenFiles(t *testing.T) {
	root := addable(t)
	beside(t, root)
	const file = "kubernetes/ci/kustomization.yaml"
	var planned *Resolved
	_, err := addWith(t, root, newCluster("ci", bucketA), noVerifier{}, func(used *Resolved) (Entailed, error) {
		planned = used
		if text, err := used.Files().Text(filepath.Join(root, file)); err != nil || string(text) != textOf(t, root, file) {
			t.Errorf("%s is %q, %v", file, text, err)
		}
		return entailsNothing(used)
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range planned.Clusters {
		names = append(names, c.Name)
	}
	if planned.Cluster.ID != 2 || !slices.Equal(names, []string{"ci", "prod"}) || planned.Hosts["host-1"].Name != "host-1" {
		t.Errorf("the cluster is %+v, among %v, on %+v", planned.Cluster, names, planned.Hosts)
	}
}

func TestAddClusterThatFailsLeavesSettingsThatChangedSinceItWroteThem(t *testing.T) {
	for name, change := range map[string]func(path string) error{
		"edited": func(path string) error {
			text, err := os.ReadFile(path)
			return errors.Join(err, os.WriteFile(path, append(text, "# saved meanwhile\n"...), 0o644))
		},
		"removed": os.Remove,
		"edited and not readable": func(path string) error {
			return errors.Join(os.WriteFile(path, []byte("# mine\n"), 0o644), os.Chmod(path, 0o200))
		},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "edited and not readable" && os.Getuid() == 0 {
				t.Skip("root reads every file")
			}
			root := addable(t)
			settings := filepath.Join(root, project.File)
			want := tree(t, root)
			broken := errors.New("broken")
			_, err := addWith(t, root, newCluster("ci", bucketA), noVerifier{}, func(used *Resolved) (Entailed, error) {
				if err := errors.Join(used.Files().Check(), change(settings)); err != nil {
					t.Fatal(err)
				}
				if err := used.Files().Check(); err == nil {
					t.Error("what follows would be written over settings that changed")
				}
				if info, err := os.Stat(settings); err == nil {
					_ = os.Chmod(settings, 0o644)
					want[settings] = textOf(t, root, project.File)
					_ = os.Chmod(settings, info.Mode().Perm())
				} else {
					delete(want, settings)
				}
				return nil, broken
			})
			if !errors.Is(err, broken) {
				t.Errorf("got %v", err)
			}
			refused(t, err, "undo: "+settings+" changed since this run wrote it, and is left as it is now")
			_ = os.Chmod(settings, 0o644)
			if !maps.Equal(want, tree(t, root)) {
				t.Error("the project is not the one before with the settings as they were left")
			}
		})
	}
}

func TestAddClusterRefusesAFileItPlannedFromThatChangedBeforeItMakesASecret(t *testing.T) {
	root := addable(t)
	t.Setenv("PATH", "")
	host := filepath.Join(root, "topology/hosts/host-1.yaml")
	want := tree(t, root)
	want[host] += "# saved meanwhile\n"
	spec := newCluster("ci", bucketA)
	spec.Kubernetes.Digest = ""
	_, err := addWith(t, root, spec, editingVerifier{host, want[host]}, entailsNothing)
	refused(t, err, host+" changed during operation")
	if !maps.Equal(want, tree(t, root)) {
		t.Error("the project is not the one before plus the edit")
	}
}
