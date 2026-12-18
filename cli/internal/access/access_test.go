// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package access

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const topologyFile = "name: t\nid: 7\napi_hostname: api.t.example\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n" +
	"      t-cp-2: { ip_last_octet: 11 }\n      t-cp-1: { ip_last_octet: 10 }\n"

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

// stub puts first on PATH a tool with the script as its body.
func stub(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, name), "#!/bin/sh\n"+script+"\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// inMemory sets XDG_RUNTIME_DIR to a folder findmnt says is on tmpfs, and returns it.
func inMemory(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("findmnt is Linux's")
	}
	stub(t, "findmnt", "echo tmpfs")
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	return dir
}

// cluster is a project with the cluster t, whose Talos secrets are made here and encrypted to an age key made here.
func cluster(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"sops", "talosctl"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is not installed")
		}
	}
	root := t.TempDir()
	identity, recipient, err := secrets.AgeKey()
	if err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(t.TempDir(), "keys.txt")
	write(t, keys, identity+"\n", 0o600)
	t.Setenv("SOPS_AGE_KEY_FILE", keys)
	write(t, filepath.Join(root, ".sops.yaml"), "creation_rules:\n  - age: "+recipient+"\n", 0o644)
	write(t, filepath.Join(root, "topology", "clusters", "t.yaml"), topologyFile, 0o644)
	bundle, err := secrets.TalosSecrets(context.Background(), envOf(t, root), "v1.14")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := secrets.Encrypt(context.Background(), envOf(t, root), "talos/t/secrets.sops.yaml", bundle)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "talos", "t", "secrets.sops.yaml"), string(encrypted), 0o644)
	return root
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	found, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range found {
		names = append(names, e.Name())
	}
	return names
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestTheCertificateHasItsRoleAndLifetimeAndChainsToTheClustersCA(t *testing.T) {
	run, root := inMemory(t), cluster(t)
	c, err := Mint(context.Background(), envOf(t, root), "t", "os:operator", 1)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(c.Cert)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cert.Subject.Organization, []string{"os:operator"}) {
		t.Errorf("roles %v", cert.Subject.Organization)
	}
	if left := time.Until(cert.NotAfter); left <= 0 || left > 61*time.Minute {
		t.Errorf("valid for %s", left)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(c.CA)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		t.Errorf("does not chain to the CA: %v", err)
	}
	if left := entries(t, filepath.Join(run, "autark8s", "t")); len(left) != 0 {
		t.Errorf("left in the runtime folder: %v", left)
	}

	out, err := c.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(out), &fields); err != nil || len(fields) != 3 {
		t.Fatalf("%d fields, %v", len(fields), err)
	}
	for _, name := range []string{"ca_certificate", "client_certificate", "client_key"} {
		value, err := base64.StdEncoding.DecodeString(fields[name])
		if err != nil || !bytes.HasPrefix(value, []byte("-----BEGIN ")) {
			t.Errorf("%s is not base64 of PEM", name)
		}
	}
}

func TestTheTalosconfigIsForTheFirstControlPlaneThroughTheAPIName(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "topology", "clusters", "t.yaml"), topologyFile, 0o644)
	path, err := Certificate{CA: []byte("ca"), Cert: []byte("cert"), Key: []byte("key")}.Talosconfig(root, "t", dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var config struct {
		Context  string
		Contexts map[string]struct {
			Endpoints, Nodes []string
			CA, Crt, Key     string
		}
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	c := config.Contexts["t"]
	if config.Context != "t" || !slices.Equal(c.Endpoints, []string{"api.t.example"}) || !slices.Equal(c.Nodes, []string{"10.32.7.10"}) ||
		c.CA != "Y2E=" || c.Crt != "Y2VydA==" || c.Key != "a2V5" {
		t.Errorf("talosconfig %+v", config)
	}
	if mode(t, path) != 0o600 || !slices.Equal(entries(t, dir), []string{"talosconfig"}) {
		t.Errorf("mode %o, files %v", mode(t, path), entries(t, dir))
	}
}

func TestAClusterWithoutTalosSecretsIsNamed(t *testing.T) {
	inMemory(t)
	if _, err := Mint(context.Background(), envOf(t, t.TempDir()), "t", AdminRole, 1); err == nil || !strings.Contains(err.Error(), "no Talos secrets for t: talos/t/secrets.sops.yaml") {
		t.Errorf("got %v", err)
	}
}

// fakeTalos stubs talosctl, whose kubeconfig command fails the first fails times, and sops; it returns the file that counts them.
func fakeTalos(t *testing.T, fails string) (root, count string) {
	t.Helper()
	root, count = t.TempDir(), filepath.Join(t.TempDir(), "count")
	write(t, filepath.Join(root, "topology", "clusters", "t.yaml"), topologyFile, 0o644)
	write(t, filepath.Join(root, "talos", "t", "secrets.sops.yaml"), "", 0o644)
	stub(t, "sops", "printf eA==")
	stub(t, "talosctl", `case "$*" in
gen*) touch client.key client.csr client.crt; exit ;;
esac
echo x >>`+count+`
[ "$(wc -l <`+count+`)" -gt `+fails+` ] || { echo "rpc error: proxy refused" >&2; exit 1; }
for last; do :; done
echo fetched >"$last"`)
	return root, count
}

func TestTheKubeconfigIsFetchedAgainUntilTheAPIAnswers(t *testing.T) {
	run := inMemory(t)
	root, count := fakeTalos(t, "3")
	env, dir := envOf(t, root), filepath.Join(run, "autark8s", "t")
	var log bytes.Buffer
	path, err := Kubeconfig(context.Background(), env, "t", dir, Wait{Tries: 60, Log: &log})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "fetched\n" || mode(t, path) != 0o600 || !slices.Equal(entries(t, dir), []string{"kubeconfig"}) {
		t.Errorf("%q, mode %o, files %v", raw, mode(t, path), entries(t, dir))
	}
	asked, _ := os.ReadFile(count)
	if bytes.Count(asked, []byte("x")) != 4 || strings.Count(log.String(), "waiting for the API proxy of t: talosctl: rpc error: proxy refused") != 1 {
		t.Errorf("asked %d times, said %q", bytes.Count(asked, []byte("x")), log.String())
	}
}

func TestTheKubeconfigFetchGivesUpWithWhatTheAPISaid(t *testing.T) {
	run := inMemory(t)
	root, count := fakeTalos(t, "1000")
	dir := filepath.Join(run, "autark8s", "t")
	_, err := Kubeconfig(context.Background(), envOf(t, root), "t", dir, Wait{Tries: 3, Log: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), "no kubeconfig for t from the API proxy") || !strings.Contains(err.Error(), "rpc error: proxy refused") {
		t.Errorf("got %v", err)
	}
	asked, _ := os.ReadFile(count)
	if bytes.Count(asked, []byte("x")) != 3 || len(entries(t, dir)) != 0 {
		t.Errorf("asked %d times, left %v", bytes.Count(asked, []byte("x")), entries(t, dir))
	}
}

// oidcProject has what an OIDC kubeconfig needs, with a sops and a talosctl that fail.
func oidcProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "topology", "clusters", "t.yaml"), topologyFile, 0o644)
	write(t, filepath.Join(root, "talos", "t", "kubernetes-ca.crt"), "the CA\n", 0o644)
	write(t, filepath.Join(root, "talos", "oidc.yaml"), "issuer_url: https://issuer.example.com/realm\nclient_id: clusters\n", 0o644)
	return root
}

func TestTheOIDCKubeconfigSignsInWithKubelogin(t *testing.T) {
	path, err := OIDCKubeconfig(oidcProject(t), "t", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var config struct {
		Clusters []struct {
			Name    string
			Cluster struct {
				Server string
				CA     string `yaml:"certificate-authority-data"`
			}
		}
		Contexts []struct {
			Name    string
			Context struct{ Cluster, User string }
		}
		Current string `yaml:"current-context"`
		Users   []struct {
			Name string
			User struct {
				Exec struct {
					Command string
					Args    []string
				}
			}
		}
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if c := config.Clusters[0]; c.Cluster.Server != "https://api.t.example:6443" || c.Cluster.CA != base64.StdEncoding.EncodeToString([]byte("the CA\n")) {
		t.Errorf("cluster %+v", c)
	}
	c, u := config.Contexts[0], config.Users[0]
	if config.Current != c.Name || c.Context.Cluster != config.Clusters[0].Name || c.Context.User != u.Name {
		t.Errorf("current context %q, contexts %+v, user %s", config.Current, c, u.Name)
	}
	want := "kubectl oidc-login get-token --oidc-issuer-url=https://issuer.example.com/realm --oidc-client-id=clusters --oidc-pkce-method=S256 --oidc-extra-scope=profile --token-cache-storage=keyring"
	if got := u.User.Exec.Command + " " + strings.Join(u.User.Exec.Args, " "); got != want {
		t.Errorf("signs in with %q", got)
	}
}

func TestTheOIDCKubeconfigNamesWhatIsMissing(t *testing.T) {
	root := oidcProject(t)
	write(t, filepath.Join(root, "talos", "oidc.yaml"), "issuer_url: \"\"\nclient_id: \"\"\n", 0o644)
	if _, err := OIDCKubeconfig(root, "t", t.TempDir()); err == nil || !strings.Contains(err.Error(), "talos/oidc.yaml names no issuer_url and client_id") {
		t.Errorf("no issuer: %v", err)
	}
	os.Remove(filepath.Join(root, "talos", "t", "kubernetes-ca.crt"))
	if _, err := OIDCKubeconfig(root, "t", t.TempDir()); err == nil || !strings.Contains(err.Error(), "talos/t/kubernetes-ca.crt") {
		t.Errorf("no CA: %v", err)
	}
}

func TestTheRuntimeFolderIsTheOwnersAloneAndInMemory(t *testing.T) {
	run := inMemory(t)
	ours := filepath.Join(run, "autark8s", "t")
	if err := os.MkdirAll(ours, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := RuntimeDir(context.Background(), envOf(t, t.TempDir()), "t")
	if err != nil || dir != ours || mode(t, ours) != 0o700 || mode(t, filepath.Dir(ours)) != 0o700 {
		t.Errorf("%s, %v, modes %o and %o", dir, err, mode(t, ours), mode(t, filepath.Dir(ours)))
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	stub(t, "findmnt", "echo ext4")
	if _, err := RuntimeDir(context.Background(), envOf(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "is not on tmpfs") || len(entries(t, os.Getenv("XDG_RUNTIME_DIR"))) != 0 {
		t.Errorf("on a disk: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := RuntimeDir(context.Background(), envOf(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "no findmnt") {
		t.Errorf("without findmnt: %v", err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := RuntimeDir(context.Background(), envOf(t, t.TempDir()), "t"); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR is not set") {
		t.Errorf("unset: %v", err)
	}
}

func TestOnlyADiskAttachedFromRAMIsARAMDisk(t *testing.T) {
	stub(t, "hdiutil", `cat <<'INFO'
framework : 1
================================================
image-path      : /Users/a/file.dmg
/dev/disk4          GUID_partition_scheme
/dev/disk4s1        Apple_HFS    /Volumes/file
================================================
image-path      : ram://131072
/dev/disk5          /Volumes/ram
INFO`)
	for device, want := range map[string]bool{"/dev/disk5": true, "/dev/disk5s1": true, "/dev/disk4s1": false, "/dev/disk1s1": false, "tmpfs": false} {
		stub(t, "df", "echo Filesystem; echo '"+device+" 1 1 1 1% /x'")
		err := onRAMDisk(context.Background(), envOf(t, t.TempDir()), "/x")
		if (err == nil) != want || (err != nil && !strings.Contains(err.Error(), "XDG_RUNTIME_DIR (/x) is not on a RAM disk: make one with autark8s-ramdisk")) {
			t.Errorf("%s: %v", device, err)
		}
	}
}

// envOf is the environment of the project at root.
func envOf(t *testing.T, root string) tool.Env {
	t.Helper()
	env, err := tool.For(root)
	if err != nil {
		t.Fatal(err)
	}
	return env
}
