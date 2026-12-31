// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	backupSettingsFile = "kubernetes/t/etcd-backup/settings.yaml"
	backupPolicyFile   = "kubernetes/t/etcd-backup/to-object-store.yaml"
	backupFluxFile     = "kubernetes/t/etcd-backup.yaml"
	backupSecretFile   = "kubernetes/t/etcd-backup/etcd-backup-s3.sops.yaml"
	backupKey          = "age1t2zjrp096vcn42fg3wsdypwfu386033w5suefrm30hgk6kppxq3qdrq30g"
	goodCredential     = "apiVersion: v1\nkind: Secret\nmetadata: { name: etcd-backup-s3, namespace: etcd-backup }\nstringData:\n  access-key-id: ENC[a]\n  secret-access-key: ENC[b]\n"
	worker             = "t-1: { host: h1, storage_pool: vms }"
	ownEntryPoint      = "kind: Kustomization\nresources:\n  - cluster-vars.yaml\n"
)

// backupsAt is etcd.backups with the endpoint, encrypted to a key of its own.
func backupsAt(endpoint string) string {
	return "etcd: { backups: { schedule: \"17 2 * * *\", s3: { bucket: snapshots, endpoint: \"" + endpoint + "\", region: region-1 }, recipients: [" + backupKey + "] } }\n"
}

// newBackups has the cluster t with a schedule and its credential.
func newBackups(t *testing.T) string {
	t.Helper()
	root := newProject(t, worker)
	setCluster(t, root, backupsAt("https://s3.example.com"), worker)
	write(t, root, "kubernetes/t/kustomization.yaml", ownEntryPoint)
	write(t, root, backupSecretFile, goodCredential)
	return root
}

// refused holds that the plan of t is refused with each of the texts.
func refused(t *testing.T, root string, texts ...string) {
	t.Helper()
	_, err := forCluster(root, "t", nil)
	if err == nil {
		t.Fatal("not refused")
	}
	for _, text := range texts {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("%q does not say %q", err, text)
		}
	}
}

// planned is the text the plan of t leaves in the file.
func planned(t *testing.T, root, file string) string {
	t.Helper()
	p, err := forCluster(root, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.text(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTheSnapshotJobReachesItsStoreAlone(t *testing.T) {
	for endpoint, want := range map[string][]string{
		"https://s3.example.com":           {"matchName: s3.example.com", "matchName: snapshots.s3.example.com", `port: "443"`},
		"https://S3.example.com:9000/path": {"matchName: s3.example.com", `port: "9000"`},
		"https://192.0.2.7:9000":           {"192.0.2.7/32", `port: "9000"`},
	} {
		root := newBackups(t)
		setCluster(t, root, backupsAt(endpoint), worker)
		policy := planned(t, root, backupPolicyFile)
		for _, text := range want {
			if !strings.Contains(policy, text) {
				t.Errorf("%s: the policy lacks %s:\n%s", endpoint, text, policy)
			}
		}
		if strings.Contains(policy, "toFQDNs") == strings.Contains(policy, "toCIDR") {
			t.Errorf("%s: the policy names not one of a host and an address:\n%s", endpoint, policy)
		}
	}
}

func TestTheSnapshotJobTrustsTheProjectsRootsWhileThereAreSome(t *testing.T) {
	const kustomization, callers = "kubernetes/t/etcd-backup/kustomization.yaml", "controllers/trust-roots/callers"
	root := newBackups(t)
	if text := planned(t, root, kustomization); strings.Contains(text, callers) {
		t.Errorf("without a root the job reads the bundle:\n%s", text)
	}
	write(t, root, "trust/root.pem", read(t, "../../../fixture-projects/forgejo/trust", "fixture-root.pem"))
	write(t, root, "autark8s.yaml", read(t, root, "autark8s.yaml")+"trust: { roots: [trust/root.pem] }\n")
	if text := planned(t, root, kustomization); !strings.Contains(text, callers) {
		t.Errorf("with a root the job does not read the bundle:\n%s", text)
	}
}

func TestACredentialTheSnapshotJobCannotReadIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ was, is, says string }{
		"another name":      {"name: etcd-backup-s3", "name: other", "is not the Secret etcd-backup-s3"},
		"another namespace": {"namespace: etcd-backup", "namespace: other", "is not the Secret etcd-backup-s3"},
		"a missing key":     {"  secret-access-key: ENC[b]\n", "", "no value for secret-access-key"},
		"an empty value":    {"ENC[a]", `""`, "no value for access-key-id"},
	} {
		t.Run(name, func(t *testing.T) {
			root := newBackups(t)
			write(t, root, backupSecretFile, strings.Replace(goodCredential, c.was, c.is, 1))
			refused(t, root, backupSecretFile, c.says)
		})
	}
}

func TestAPatchThatOpensTheTalosAPIIsFoundWhereverItIs(t *testing.T) {
	for file, patch := range map[string]string{
		"all/second.yaml":             "machine: {}\n---\napiVersion: v1alpha1\nkind: KubeTalosAPIAccessConfig\n",
		"pools/workers/features.yaml": "- op: add\n  path: /machine/features/kubernetesTalosAPIAccess\n  value: { enabled: true }\n",
		"nodes/t-1.yaml":              "- op: add\n  path: /machine/features\n  value: { kubernetesTalosAPIAccess: { enabled: true } }\n",
	} {
		t.Run(file, func(t *testing.T) {
			root := newBackups(t)
			write(t, root, "talos/t/patches/all/other.yaml", "machine: { sysctls: { a: b } }\n")
			planned(t, root, backupFluxFile)
			write(t, root, "talos/t/patches/"+file, patch)
			refused(t, root, "talos/t/patches/"+file)
			setCluster(t, root, "", worker)
			if _, err := forCluster(root, "t", nil); err != nil {
				t.Errorf("refused without etcd.backups too: %v", err)
			}
		})
	}
}

func TestAPatchThatOpensTheTalosAPIIsFoundBehindALink(t *testing.T) {
	for link, patch := range map[string]string{
		"talos/t/patches":              "controlplane/access.yaml",
		"talos/t/patches/controlplane": "access.yaml",
	} {
		t.Run(link, func(t *testing.T) {
			root := newBackups(t)
			write(t, root, "shared/"+patch, "apiVersion: v1alpha1\nkind: KubeTalosAPIAccessConfig\n")
			if err := os.MkdirAll(filepath.Join(root, filepath.Dir(link)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "shared"), filepath.Join(root, link)); err != nil {
				t.Fatal(err)
			}
			refused(t, root, link+"/"+patch)
		})
	}
}

func TestTheSnapshotJobNeedsAWorkerItMayRunOn(t *testing.T) {
	const pool = "role: worker\n"
	for effect, runs := range map[string]bool{"NoSchedule": false, "NoExecute": false, "PreferNoSchedule": true} {
		root := newBackups(t)
		const topology = "topology/clusters/t.yaml"
		text := read(t, root, topology)
		if strings.Count(text, pool) != 1 {
			t.Fatalf("no one worker pool in:\n%s", text)
		}
		write(t, root, topology, strings.Replace(text, pool, pool+"    taints: [{ key: a, value: b, effect: "+effect+" }]\n", 1))
		if _, err := forCluster(root, "t", nil); (err == nil) != runs {
			t.Errorf("%s: %v", effect, err)
		}
	}
}

func TestAFileOfTheProjectsOwnIsNeitherReplacedNorRemoved(t *testing.T) {
	const ours = "kind: Kustomization\n"
	root := newBackups(t)
	write(t, root, backupFluxFile, ours)
	refused(t, root, backupFluxFile, "a file of yours")

	setCluster(t, root, "", worker)
	write(t, root, backupSettingsFile, ours)
	write(t, root, "kubernetes/t/kustomization.yaml", ownEntryPoint+"  - etcd-backup.yaml\n")
	p, err := forCluster(root, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range p.Paths() {
		if strings.Contains(path, "etcd-backup") || path == "kubernetes/t/kustomization.yaml" {
			t.Errorf("the plan changes %s", path)
		}
	}
}

func TestWithoutSnapshotsWhatElseIsAtTheirPathsStays(t *testing.T) {
	for name, file := range map[string]string{
		"a file where the folder would be": "kubernetes/t/etcd-backup",
		"a folder where a file would be":   backupFluxFile + "/own.yaml",
		"a folder in the folder":           backupSettingsFile + "/own.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			root := newBackups(t)
			setCluster(t, root, "", worker)
			if err := os.RemoveAll(filepath.Join(root, "kubernetes/t/etcd-backup")); err != nil {
				t.Fatal(err)
			}
			write(t, root, file, "kind: Kustomization\n")
			p, err := forCluster(root, "t", nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range p.Paths() {
				if strings.Contains(path, "etcd-backup") {
					t.Errorf("the plan changes %s", path)
				}
			}
		})
	}
}

func TestSnapshotsNobodyCouldOpenAreRefused(t *testing.T) {
	root := newBackups(t)
	setCluster(t, root, strings.Replace(backupsAt("https://s3.example.com"), ", recipients: ["+backupKey+"]", "", 1), worker)
	refused(t, root, "no admin in autark8s.yaml has an age key", "admin add")

	broken := backupKey[:len(backupKey)-1] + "q"
	setCluster(t, root, strings.Replace(backupsAt("https://s3.example.com"), backupKey, broken, 1), worker)
	refused(t, root, "etcd.backups.recipients", broken)
}

func TestTurningSnapshotsOffRemovesWhatSyncWroteAndNoMore(t *testing.T) {
	root := newBackups(t)
	p, err := forCluster(root, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Snapshots.Action != Create {
		t.Errorf("turning on is %q", p.Snapshots.Action)
	}
	if _, err := p.files.Save(); err != nil {
		t.Fatal(err)
	}
	setCluster(t, root, "", worker)
	if p, err = forCluster(root, "t", nil); err != nil {
		t.Fatal(err)
	}
	if p.Snapshots.Action != Remove {
		t.Errorf("turning off is %q", p.Snapshots.Action)
	}
	if _, err := p.files.Save(); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(filepath.Join(root, "kubernetes/t/etcd-backup"))
	if err != nil || len(left) != 1 || left[0].Name() != filepath.Base(backupSecretFile) {
		t.Errorf("the folder keeps %v, %v", left, err)
	}
	if text := read(t, root, "kubernetes/t/kustomization.yaml"); text != ownEntryPoint {
		t.Errorf("the entry point is\n%s", text)
	}
	if p, err = forCluster(root, "t", nil); err != nil || p.Snapshots.Action != "" || slices.Contains(p.Paths(), backupFluxFile) {
		t.Errorf("a second sync still removes: %q, %v", p.Snapshots.Action, err)
	}
}
