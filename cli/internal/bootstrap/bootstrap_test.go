// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bootstrap

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/platform"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const (
	repository = "../../.."
	policies   = "kubernetes/ci/configs/security/"
)

// testCluster is a copy of the fixture project's cluster ci and of the platform's files, with stubs of the tools that reach
// a cluster. kubectl records its calls and what it is asked to apply; the files in state say how it answers.
type testCluster struct{ root, platform, state string }

func newCluster(t *testing.T) testCluster {
	t.Helper()
	for _, name := range []string{"kustomize", "flux"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is not installed")
		}
	}
	wasTries, wasPause := tries, pause
	tries, pause = 4, time.Millisecond
	t.Cleanup(func() { tries, pause = wasTries, wasPause })
	c := testCluster{t.TempDir(), t.TempDir(), t.TempDir()}
	for _, dir := range []string{"topology", "kubernetes"} {
		copyFolder(t, filepath.Join(repository, "fixture-projects/forgejo", dir), filepath.Join(c.root, dir))
	}
	settings, err := os.ReadFile(filepath.Join(repository, "fixture-projects/forgejo/autark8s.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c.write(t, "autark8s.yaml", string(settings))
	copyFolder(t, filepath.Join(repository, "kubernetes"), c.platform)
	t.Setenv(platform.FolderVar, c.platform)
	c.write(t, policies+"kustomization.yaml", "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ../../../autark8s/configs/security\n  - ours.yaml\n")
	c.policy(t, "ours")

	bin := t.TempDir()
	stub := func(name, script string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/usr/bin/env bash\nS="+c.state+"\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("helm", "echo \"helm $*\" >>$S/calls\n")
	stub("sops", "[[ ! -e $S/no-key ]] || { echo no age key >&2; exit 1; }\ncase \"$*\" in *flux_deploy_key*) echo KEY ;; *cluster_age_key*) echo AGE ;; esac\n")
	// late <name>: fails as often as the file <name>-fails says.
	stub("kubectl", `echo "kubectl $*" >>$S/calls
late() { left=$(cat $S/$1-fails 2>/dev/null || echo 0); ((left == 0)) && return; echo $((left - 1)) >$S/$1-fails; return 1; }
case " $* " in
	*" config view "*) echo https://api.ci.internal:6443 ;;
	*"/readyz "*) late api ;;
	*"=Established "*) late crds ;;
	*" get nodes "*) late nodes && seq -f 'node/n%g' 50 ;;
	*" get crd "*) [[ ! -e $S/unreachable ]] || { echo "connection refused" >&2; exit 1; }; [[ ! -e $S/managed ]] || echo crd ;;
	*" get "*) if grep -qxF -- "$2/$5" $S/managed 2>/dev/null; then echo found; fi ;;
	*" -f - "*) [[ ! -e $S/slow ]] || trap '' TERM; cat >$S/applied-$(ls $S | grep -c '^applied-').yaml; [[ ! -e $S/slow ]] || sleep 0.5 ;;
esac
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return c
}

func copyFolder(t *testing.T, from, to string) {
	t.Helper()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
}

func (c testCluster) write(t *testing.T, rel, text string) {
	t.Helper()
	path := filepath.Join(c.root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// policy writes the cluster's own policy, with the description.
func (c testCluster) policy(t *testing.T, description string) {
	t.Helper()
	c.write(t, policies+"ours.yaml", fmt.Sprintf("apiVersion: cilium.io/v2\nkind: CiliumClusterwideNetworkPolicy\nmetadata:\n  name: ours\nspec:\n  description: %q\n  endpointSelector: {}\n", description))
}

// edit replaces text that a file holds once.
func edit(t *testing.T, path, old, text string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil || strings.Count(string(raw), old) != 1 {
		t.Fatalf("%s: %q is not in it once, %v", path, old, err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), old, text, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (c testCluster) answer(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.state, name), []byte(text+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// run plans and installs the phases, and returns the plan's steps and what was logged.
func (c testCluster) run(t *testing.T, phases ...Phase) (string, error) {
	t.Helper()
	return c.runContext(context.Background(), t, phases...)
}

func (c testCluster) runContext(ctx context.Context, t *testing.T, phases ...Phase) (string, error) {
	t.Helper()
	env := envOf(t, c.root)
	b, err := Build(ctx, env, release.GitHub{}, "ci", phases, t.TempDir())
	if err != nil {
		return "", err
	}
	var log bytes.Buffer
	reached, err := Connect(ctx, env, "kubeconfig", &log)
	if err != nil {
		return log.String(), err
	}
	plan, err := b.Plan(ctx, reached)
	if err != nil {
		return log.String(), err
	}
	if got := c.applied(t); len(got) > 0 {
		t.Errorf("the plan applied %v", slices.Collect(maps.Keys(got)))
	}
	err = b.Install(ctx, reached, plan, &log)
	return strings.Join(plan.Steps, "\n") + "\n" + log.String(), err
}

func (c testCluster) calls(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(c.state, "calls"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// called is the index of the first call that has text, or -1.
func (c testCluster) called(t *testing.T, text string) int {
	t.Helper()
	return slices.IndexFunc(c.calls(t), func(call string) bool { return strings.Contains(call, text) })
}

// applied are the objects that were applied, by kind and name.
func (c testCluster) applied(t *testing.T) map[string]map[string]any {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(c.state, "applied-*.yaml"))
	objects := map[string]map[string]any{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		for {
			var o map[string]any
			if dec.Decode(&o) != nil {
				break
			}
			objects[fmt.Sprint(o["kind"], " ", o["metadata"].(map[string]any)["name"])] = o
		}
	}
	return objects
}

// secret is the data of an applied Secret, decoded.
func secret(t *testing.T, o map[string]any) map[string]string {
	t.Helper()
	data := map[string]string{}
	for key, value := range o["data"].(map[string]any) {
		raw, err := base64.StdEncoding.DecodeString(value.(string))
		if err != nil {
			t.Fatal(err)
		}
		data[key] = string(raw)
	}
	return data
}

func TestAFullRunInstallsCiliumThenThePoliciesThenFlux(t *testing.T) {
	c := newCluster(t)
	out, err := c.run(t, Phases...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	order := []string{"helm upgrade --install cilium", "rollout status daemonset/cilium", "get nodes -o name", "--for=condition=Ready nodes",
		"--for=condition=Established", "--field-manager=kustomize-controller", "--field-manager=cluster-bootstrap", "helm upgrade --install flux-operator"}
	for i, text := range order {
		if at := c.called(t, text); at < 0 || i > 0 && at < c.called(t, order[i-1]) {
			t.Errorf("%q at %d of:\n%s", text, at, strings.Join(c.calls(t), "\n"))
		}
	}
	for _, call := range c.calls(t) {
		if strings.Contains(call, " apply ") && !strings.Contains(call, " --server-side ") {
			t.Errorf("not applied server-side: %s", call)
		}
		if strings.Contains(call, "helm upgrade --install cilium") && strings.Contains(call, "--wait") {
			t.Errorf("waits for pods the policies still hold back: %s", call)
		}
	}
	applied := c.applied(t)
	for _, want := range []string{"CiliumClusterwideNetworkPolicy ours", "CiliumClusterwideNetworkPolicy egress-to-dns", "Namespace flux-system", "Secret sops-age", "FluxInstance flux"} {
		if applied[want] == nil {
			t.Errorf("%s was not applied", want)
		}
	}
	labels := applied["Namespace flux-system"]["metadata"].(map[string]any)["labels"].(map[string]any)
	if labels["autark8s.org/api-server-access"] != "true" {
		t.Errorf("flux-system's labels %v", labels)
	}
	if got := secret(t, applied["Secret sops-age"]); got["age.agekey"] != "AGE\n" {
		t.Errorf("sops-age holds %v", got)
	}
}

func TestWhatFluxManagesIsLeftAlone(t *testing.T) {
	c := newCluster(t)
	c.answer(t, "managed", "kube-system/cilium\nflux-system/infra-configs\nflux-system/flux-operator")
	out, err := c.run(t, Phases...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if c.called(t, "helm ") >= 0 {
		t.Error("ran helm")
	}
	applied := c.applied(t)
	if applied["CiliumClusterwideNetworkPolicy ours"] != nil {
		t.Error("applied the policies")
	}
	if applied["FluxInstance flux"] == nil || c.called(t, "--for=condition=Ready nodes") < 0 {
		t.Errorf("neither the FluxInstance nor the wait for the nodes ran again")
	}
	if !strings.Contains(out, "security: skip the policies, which Flux's infra-configs applies; `autark8s cluster bootstrap ci --only security`") {
		t.Errorf("does not say how to apply the policies:\n%s", out)
	}
}

func TestSecurityAloneAppliesThePoliciesEvenWhenFluxDoes(t *testing.T) {
	c := newCluster(t)
	c.answer(t, "managed", "flux-system/infra-configs")
	if out, err := c.run(t, Security); err != nil || c.applied(t)["CiliumClusterwideNetworkPolicy ours"] == nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestAClusterThatDoesNotAnswerIsNotTakenForANewOne(t *testing.T) {
	c := newCluster(t)
	c.answer(t, "unreachable", "")
	if _, err := c.run(t, Phases...); err == nil || !strings.Contains(err.Error(), "connection refused") || c.called(t, "helm ") >= 0 {
		t.Fatalf("%v, ran\n%s", err, strings.Join(c.calls(t), "\n"))
	}
}

func TestThePoliciesAreBuiltAsFluxBuildsThem(t *testing.T) {
	c := newCluster(t)
	c.policy(t, "${CLUSTER_NAME} of ${DNS_DOMAIN}")
	c.write(t, "kubernetes/ci/cluster-vars.yaml", "data: { CLUSTER_NAME: ci, DNS_DOMAIN: example.org }\n")
	if out, err := c.run(t, Security); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := c.applied(t)["CiliumClusterwideNetworkPolicy ours"]["spec"].(map[string]any)["description"]; got != "ci of example.org" {
		t.Errorf("substituted as %q", got)
	}

	c = newCluster(t)
	t.Setenv("STRAY_VAR", "x")
	c.policy(t, "${STRAY_VAR}")
	if _, err := c.run(t, Security); err == nil || !strings.Contains(err.Error(), "STRAY_VAR") || c.called(t, "kubectl") >= 0 {
		t.Errorf("a variable from the environment: %v", err)
	}

	c = newCluster(t)
	if err := os.RemoveAll(filepath.Join(c.root, policies)); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(t, Security); err != nil || c.applied(t)["CiliumClusterwideNetworkPolicy egress-to-dns"] == nil {
		t.Errorf("a cluster without policies of its own: %v\n%s", err, out)
	}
}

func TestFluxIsInstalledAsThePlatformBuildsIt(t *testing.T) {
	c := newCluster(t)
	edit(t, filepath.Join(c.platform, "cluster/flux-system/flux-operator.yaml"), `version: "0.65.0"`, `version: "9.8.7"`)
	edit(t, filepath.Join(c.root, "kubernetes/ci/ci.autark8s.yaml"), "  path: ./kubernetes/autark8s/cluster\n", "  path: ./kubernetes/autark8s/cluster\n  components: [flux-system/image-automation]\n")
	if out, err := c.run(t, Flux); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if c.called(t, "helm upgrade --install flux-operator oci://ghcr.io/controlplaneio-fluxcd/charts/flux-operator --namespace flux-system --version 9.8.7 ") < 0 {
		t.Errorf("ran\n%s", strings.Join(c.calls(t), "\n"))
	}
	spec := c.applied(t)["FluxInstance flux"]["spec"].(map[string]any)
	sync := spec["sync"].(map[string]any)
	if sync["url"] != "ssh://git@github.com/a-h-i/autark8s" || sync["path"] != "kubernetes/ci" || !slices.Contains(spec["components"].([]any), any("image-automation-controller")) {
		t.Errorf("the FluxInstance is %v", spec)
	}
}

// setRepo makes url the project's repository, with the known_hosts lines, and renders its settings file.
func (c testCluster) setRepo(t *testing.T, url string, lines ...string) {
	t.Helper()
	const was = "ssh://git@github.com/a-h-i/autark8s"
	block := url + "\n  known_hosts:"
	for _, l := range lines {
		block += "\n    - '" + l + "'"
	}
	if len(lines) == 0 {
		block += " []"
	}
	edit(t, filepath.Join(c.root, "autark8s.yaml"), was, block)
	edit(t, filepath.Join(c.root, "kubernetes/settings/repo-vars.yaml"), "REPO_SYNC_URL: "+was, "REPO_SYNC_URL: "+url)
}

const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDxDCZpDPp5gmbsAMM37S8Kdlom46Wcbnw2LEOrDjgtZ"

func TestFluxGetsTheHostKeysOfTheRepositorysHost(t *testing.T) {
	for name, tc := range map[string]struct {
		url   string
		lines []string
		want  string
	}{
		"github.com without keys":     {"ssh://git@github.com/o/p", nil, "github.com ssh-ed25519 "},
		"another host":                {"ssh://git@git.example.com/o/p", []string{"git.example.com " + key}, "git.example.com " + key},
		"another host and port":       {"ssh://git@git.example.com:2222/o/p", []string{"[git.example.com]:2222 " + key}, "[git.example.com]:2222 " + key},
		"HTTPS, which checks no key":  {"https://git.example.com/o/p", nil, ""},
		"github.com beside a pattern": {"ssh://git@github.com/o/p", []string{"git.example.com " + key}, "github.com ssh-ed25519 "},
	} {
		c := newCluster(t)
		c.setRepo(t, tc.url, tc.lines...)
		out, err := c.run(t, Flux)
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
			continue
		}
		got := secret(t, c.applied(t)["Secret flux-system"])
		hosts, set := got["known_hosts"]
		if got["identity"] != "KEY\n" || set != (tc.want != "") || !strings.Contains(hosts, tc.want) {
			t.Errorf("%s: flux-system holds %v", name, got)
		}
	}
}

func TestAHostWithoutAKeyStopsBeforeTheClusterIsReached(t *testing.T) {
	for url, lines := range map[string][]string{
		"ssh://git@git.example.com/o/p":      nil,
		"ssh://git@git.example.com:2222/o/p": {"git.example.com " + key},
	} {
		c := newCluster(t)
		c.setRepo(t, url, lines...)
		_, err := c.run(t, Phases...)
		if err == nil || !strings.Contains(err.Error(), "autark8s repo host-keys") || c.called(t, " ") >= 0 {
			t.Errorf("%s: %v, ran\n%s", url, err, strings.Join(c.calls(t), "\n"))
		}
	}
}

func TestKeysThatCannotBeDecryptedStopBeforeTheClusterIsChanged(t *testing.T) {
	c := newCluster(t)
	c.answer(t, "no-key", "")
	_, err := c.run(t, Phases...)
	if err == nil || !strings.Contains(err.Error(), "no age key") || c.called(t, "helm ") >= 0 || len(c.applied(t)) > 0 {
		t.Errorf("%v, ran\n%s", err, strings.Join(c.calls(t), "\n"))
	}
}

func TestThePlanSaysWhatFluxCannotReadOverHTTPS(t *testing.T) {
	const says = "only if it is public"
	c := newCluster(t)
	if out, err := c.run(t, Flux); err != nil || strings.Contains(out, says) {
		t.Errorf("over SSH: %v\n%s", err, out)
	}
	c = newCluster(t)
	c.setRepo(t, "https://git.example.com/o/p")
	if out, err := c.run(t, Flux); err != nil || !strings.Contains(out, says) {
		t.Errorf("over HTTPS: %v\n%s", err, out)
	}
}

func TestARenderedURLThatIsNotTheProjectsStopsTheBootstrap(t *testing.T) {
	c := newCluster(t)
	edit(t, filepath.Join(c.root, "autark8s.yaml"), "ssh://git@github.com/a-h-i/autark8s", "ssh://git@github.com/o/moved")
	if _, err := c.run(t, Flux); err == nil || !strings.Contains(err.Error(), "autark8s cluster sync ci --files-only") || c.called(t, " ") >= 0 {
		t.Error(err)
	}
}

func TestThePhasesWaitForTheClusterAndGiveUp(t *testing.T) {
	for file, says := range map[string]string{"api-fails": "the API at https://api.ci.internal:6443 is not ready", "nodes-fails": "nodes registered", "crds-fails": "CRDs are not established"} {
		c := newCluster(t)
		c.answer(t, file, "2")
		if out, err := c.run(t, CNI, Security); err != nil {
			t.Errorf("%s: %v\n%s", file, err, out)
		}
		c = newCluster(t)
		c.answer(t, file, "1000")
		if _, err := c.run(t, CNI, Security); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestACancelDuringTheLastApplyIsAnErrorOnlyWhenWorkIsLeft(t *testing.T) {
	for _, phases := range [][]Phase{{Security}, {Security, Flux}} {
		c := newCluster(t)
		c.answer(t, "slow", "")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			for ctx.Err() == nil {
				if _, err := os.Stat(filepath.Join(c.state, "applied-0.yaml")); err == nil {
					cancel()
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		out, err := c.runContext(ctx, t, phases...)
		if ctx.Err() == nil {
			t.Fatal("nothing was applied")
		}
		if left := len(phases) > 1; left != (err != nil) || left && err.Error() != "context canceled in the flux phase; run the command again to finish" || !strings.HasSuffix(out, "security: done\n") {
			t.Errorf("%v: error %v\n%s", phases, err, out)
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

func TestTheSettingsAreFoundInAProjectWhosePathIsAPattern(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project[1]")
	for file, data := range map[string]string{"kubernetes/ci/cluster-vars.yaml": "data: { A: a }\n", "kubernetes/settings/dns-vars.yaml": "data: { B: b }\n"} {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if vars, err := substitutions(root, "ci"); err != nil || !slices.Equal(vars, []string{"A=a", "B=b"}) {
		t.Errorf("got %v, %v", vars, err)
	}
}
