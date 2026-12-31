// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package access

import (
	"bytes"
	"context"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	talosx509 "github.com/siderolabs/crypto/x509"
	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const topologyFile = "name: t\nid: 7\nkubernetes_version: v1.37.4\napi_hostname: api.t.example\nhosts: [h]\nrequirements: { data: internal }\ntalos_version: v1.15.0\nextensions: []\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n" +
	"      t-cp-2: { host: h, ip_last_octet: 11, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10 }\n      t-cp-1: { host: h, ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10 }\n"

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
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
	bundle, err := secrets.TalosSecrets(context.Background(), tooltest.Env(t, root), "v1.14")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := secrets.Encrypt(context.Background(), tooltest.Env(t, root), "talos/t/secrets.sops.yaml", bundle)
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
	tooltest.RuntimeDir(t)
	root := cluster(t)
	started := time.Now()
	c, err := Mint(context.Background(), tooltest.Env(t, root), "t", "os:reader,os:operator", 1)
	ended := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(c.Cert)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cert.Subject.Organization, []string{"os:reader", "os:operator"}) {
		t.Errorf("roles %v", cert.Subject.Organization)
	}
	// Talos refuses a client certificate with any other use beside this one.
	if !slices.Equal(cert.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}) {
		t.Errorf("uses %v", cert.ExtKeyUsage)
	}
	// A certificate's times are whole seconds.
	if first, last := started.Add(time.Hour).Truncate(time.Second), ended.Add(time.Hour); cert.NotAfter.Before(first) || cert.NotAfter.After(last) {
		t.Errorf("asked for 1 hour, valid until %s, not from %s to %s", cert.NotAfter, first, last)
	}
	if span := cert.NotAfter.Sub(cert.NotBefore); span != time.Hour+time.Minute {
		t.Errorf("asked for 1 hour, and a minute for a node whose clock is behind: valid for %s", span)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(c.CA)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Errorf("does not chain to the CA: %v", err)
	}
	if left := entries(t, clusterFolder(t, tooltest.Env(t, root))); len(left) != 0 {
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

func TestARoleTalosDoesNotKnowIsRefused(t *testing.T) {
	for _, role := range []string{"os:amdin", "", "os:reader,", "os:reader,os:amdin"} {
		if _, err := Mint(context.Background(), tooltest.Env(t, t.TempDir()), "t", role, 1); err == nil || !strings.Contains(err.Error(), "unknown Talos role") {
			t.Errorf("%q: got %v", role, err)
		}
	}
}

func TestTheCertificateIsSignedByACAOfEitherKindTalosMakes(t *testing.T) {
	for name, kind := range map[string]talosx509.Option{
		"Ed25519, up to Talos 1.14": talosx509.SignatureAlgorithm(x509.PureEd25519),
		"P-384, from Talos 1.15":    talosx509.ECDSACurve(elliptic.P384()),
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, "talos", "t", "secrets.sops.yaml"), "", 0o644)
			tooltest.Stub(t, "sops", `case "$*" in `+tooltest.TalosCA(t, kind)+` esac`)
			for _, hours := range []int{1, 2} {
				c, err := Mint(context.Background(), tooltest.Env(t, root), "t", AdminRole, hours)
				if err != nil {
					t.Fatal(err)
				}
				client, err := tls.X509KeyPair(c.Cert, c.Key)
				if err != nil {
					t.Fatal(err)
				}
				if span := client.Leaf.NotAfter.Sub(client.Leaf.NotBefore); span != time.Duration(hours)*time.Hour+time.Minute {
					t.Errorf("asked for %d hours, and a minute for a node whose clock is behind: valid for %s", hours, span)
				}
				roots := x509.NewCertPool()
				roots.AppendCertsFromPEM(c.CA)
				if _, err := client.Leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
					t.Errorf("does not chain to the CA: %v", err)
				}
			}
		})
	}
}

func TestTheTalosconfigIsForTheFirstControlPlaneThroughTheAPIName(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "topology", "clusters", "t.yaml"), topologyFile, 0o644)
	path, err := Certificate{CA: []byte("ca"), Cert: []byte("cert"), Key: []byte("key")}.Talosconfig(clusterT(t, root), dir)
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
	tooltest.RuntimeDir(t)
	if _, err := Mint(context.Background(), tooltest.Env(t, t.TempDir()), "t", AdminRole, 1); err == nil || !strings.Contains(err.Error(), "no Talos secrets for t: talos/t/secrets.sops.yaml") {
		t.Errorf("got %v", err)
	}
}

// fakeTalos stubs talosctl, whose kubeconfig command fails the first fails times, and sops; it returns the file that counts them.
// The same path with .args has the arguments of the last one.
func fakeTalos(t *testing.T, fails string) (root, count string) {
	t.Helper()
	root, count = t.TempDir(), filepath.Join(t.TempDir(), "count")
	write(t, filepath.Join(root, "topology", "clusters", "t.yaml"), topologyFile, 0o644)
	write(t, filepath.Join(root, "talos", "t", "secrets.sops.yaml"), "", 0o644)
	tooltest.Stub(t, "sops", `case "$*" in `+tooltest.TalosCA(t)+` esac`)
	tooltest.Stub(t, "talosctl", `echo x >>`+count+`
echo "$*" >`+count+`.args
[ "$(wc -l <`+count+`)" -gt `+fails+` ] || { echo "rpc error: proxy refused" >&2; exit 1; }
for last; do :; done
echo fetched >"$last"`)
	return root, count
}

func TestTheKubeconfigIsFetchedAgainUntilTheAPIAnswers(t *testing.T) {
	tooltest.RuntimeDir(t)
	root, count := fakeTalos(t, "3")
	env := tooltest.Env(t, root)
	dir := clusterFolder(t, env)
	var log bytes.Buffer
	path, err := Kubeconfig(context.Background(), env, clusterT(t, root), dir, Wait{Tries: 60, Log: &log})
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
	tooltest.RuntimeDir(t)
	root, count := fakeTalos(t, "1000")
	env := tooltest.Env(t, root)
	dir := clusterFolder(t, env)
	_, err := Kubeconfig(context.Background(), env, clusterT(t, root), dir, Wait{Tries: 3, Log: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), "no kubeconfig for t from the API proxy") || !strings.Contains(err.Error(), "rpc error: proxy refused") {
		t.Errorf("got %v", err)
	}
	asked, _ := os.ReadFile(count)
	if bytes.Count(asked, []byte("x")) != 3 || len(entries(t, dir)) != 0 {
		t.Errorf("asked %d times, left %v", bytes.Count(asked, []byte("x")), entries(t, dir))
	}
}

func TestAKubeconfigFetchThatHangsEndsAtItsLimit(t *testing.T) {
	tooltest.RuntimeDir(t)
	root, _ := fakeTalos(t, "0")
	tooltest.Stub(t, "talosctl", "exec sleep 20")
	env := tooltest.Env(t, root)
	_, err := Kubeconfig(context.Background(), env, clusterT(t, root), clusterFolder(t, env), Once(100*time.Millisecond))
	if err == nil || !strings.HasSuffix(err.Error(), "asked 1 times: talosctl did not answer in time") {
		t.Errorf("got %v", err)
	}
}

func TestTheKubeconfigRequestNamesTheControlPlaneThatTakesIt(t *testing.T) {
	tooltest.RuntimeDir(t)
	root, count := fakeTalos(t, "0")
	env := tooltest.Env(t, root)
	if _, err := Kubeconfig(context.Background(), env, clusterT(t, root), clusterFolder(t, env), Wait{Tries: 1, Log: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(count + ".args")
	if !strings.Contains(string(args), " kubeconfig --nodes 127.0.0.1 ") {
		t.Errorf("talosctl got %q", args)
	}
}

// clusterFolder is the runtime folder of the project's cluster t.
func clusterFolder(t *testing.T, env tool.Env) string {
	t.Helper()
	dir, err := runtimedir.Cluster(context.Background(), env, "t")
	if err != nil {
		t.Fatal(err)
	}
	return dir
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
	root := oidcProject(t)
	path, err := OIDCKubeconfig(root, clusterT(t, root), t.TempDir())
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
	if _, err := OIDCKubeconfig(root, clusterT(t, root), t.TempDir()); err == nil || !strings.Contains(err.Error(), "talos/oidc.yaml names no issuer_url and client_id") {
		t.Errorf("no issuer: %v", err)
	}
	os.Remove(filepath.Join(root, "talos", "t", "kubernetes-ca.crt"))
	if _, err := OIDCKubeconfig(root, clusterT(t, root), t.TempDir()); err == nil || !strings.Contains(err.Error(), "talos/t/kubernetes-ca.crt") {
		t.Errorf("no CA: %v", err)
	}
}

func TestTheKubernetesCAIsTheBundlesCertificateByteForByte(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "talos", "t", "secrets.sops.yaml"), "{}\n", 0o644)
	pem := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(pem))
	for _, printed := range []string{encoded, encoded + "\n"} {
		tooltest.Stub(t, "sops", "printf '%s' '"+printed+"'")
		ca, err := KubernetesCA(context.Background(), tooltest.Env(t, root), "t")
		if err != nil || string(ca) != pem {
			t.Errorf("sops printed %q: %q, %v", printed, ca, err)
		}
	}
}

// clusterT is the project's cluster t.
func clusterT(t *testing.T, root string) topology.Cluster {
	t.Helper()
	c, err := topology.ReadCluster(root, "t")
	if err != nil {
		t.Fatal(err)
	}
	return c
}
