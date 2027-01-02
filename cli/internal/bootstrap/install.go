// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bootstrap

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/wait"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	namespace = "flux-system"
	// ownManager applies what Flux never manages, and the FluxInstance until Flux does.
	ownManager = "cluster-bootstrap"
	// fluxManager is Flux's own field manager: it owns every field from the start, so a field later removed from git goes.
	fluxManager = "kustomize-controller"
)

// tries and pause are how long the cluster has for each thing it is waited for: five minutes.
var (
	tries = 60
	pause = 5 * time.Second
)

// Plan is what the phases would do to a cluster as it is.
type Plan struct {
	// Steps say what each phase does, one line each.
	Steps []string

	install map[Phase]bool
}

// Cluster is the cluster the phases run on, through one kubeconfig.
type Cluster struct {
	env tool.Env
	log io.Writer
}

// Connect waits for the API the kubeconfig names to be ready.
func Connect(ctx context.Context, env tool.Env, kubeconfig string, log io.Writer) (Cluster, error) {
	c := Cluster{env.With("KUBECONFIG", kubeconfig), log}
	server, err := c.kubectl(ctx, nil, "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}")
	if err != nil {
		return c, err
	}
	fmt.Fprintf(log, "waiting for the API at %s\n", server)
	return c, c.until(ctx, fmt.Sprintf("the API at %s is not ready", server), func() (bool, error) {
		_, err := c.kubectl(ctx, nil, "get", "--raw=/readyz")
		return err == nil, err
	})
}

// Plan asks the cluster what Flux manages already: the phases leave that alone. Security as the only phase is the recovery
// for a cluster whose policies Flux can't apply, so it applies them all the same.
func (b *Bootstrap) Plan(ctx context.Context, c Cluster) (Plan, error) {
	force := slices.Equal(b.phases, []Phase{Security})
	p := Plan{install: map[Phase]bool{}}
	step := func(format string, args ...any) { p.Steps = append(p.Steps, fmt.Sprintf(format, args...)) }
	for _, phase := range b.phases {
		kind, ns, name := "helmreleases.helm.toolkit.fluxcd.io", "kube-system", "cilium"
		switch phase {
		case Security:
			kind, ns, name = "kustomizations.kustomize.toolkit.fluxcd.io", namespace, "infra-configs"
		case Flux:
			ns, name = namespace, "flux-operator"
		}
		managed, err := c.exists(ctx, kind, ns, name)
		if err != nil {
			return p, err
		}
		switch {
		case phase == CNI && managed:
			step("cni: leave Cilium to Flux, which manages it")
		case phase == CNI:
			step("cni: install Cilium %s", b.ciliumVersion)
		case phase == Security && managed && !force:
			step("security: skip the policies, which Flux's infra-configs applies; `autark8s cluster bootstrap %s --only security` applies them all the same", b.cluster)
		case phase == Security:
			step("security: apply the policies of kubernetes/%s", b.policiesFrom)
		case phase == Flux:
			if managed {
				step("flux: leave the Flux Operator to Flux, which manages it")
			} else {
				step("flux: install the Flux Operator %s", b.operatorVersion)
			}
			step("flux: apply the Secrets flux-system and sops-age, and the FluxInstance, which syncs %s from %s", b.syncRef, b.Repo.URL)
			if !b.Repo.URL.SSH {
				step("flux: it gets only the SSH deploy key, which is no use over HTTPS, so it can read the repository only if it is public")
			}
		}
		p.install[phase] = !managed || phase == Security && force
	}
	return p, nil
}

// Install decrypts the keys Flux gets, then runs the phases, as the plan says, and says on log what it does.
func (b *Bootstrap) Install(ctx context.Context, c Cluster, p Plan, log io.Writer) error {
	c.log = log
	if slices.Contains(b.phases, Flux) {
		if err := b.decryptKeys(ctx); err != nil {
			return err
		}
	}
	for _, phase := range b.phases {
		run := map[Phase]func(context.Context, Cluster, bool) error{CNI: b.installCilium, Security: b.applyPolicies, Flux: b.installFlux}[phase]
		err := run(ctx, c, p.install[phase])
		if err != nil && ctx.Err() != nil {
			return fmt.Errorf("%w in the %s phase; run the command again to finish", ctx.Err(), phase)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", phase, err)
		}
		c.say(phase, "done")
	}
	return nil
}

func (b *Bootstrap) decryptKeys(ctx context.Context) (err error) {
	bundle := "talos/" + b.cluster + "/bootstrap.sops.yaml"
	if b.deployKey, err = secrets.Value(ctx, b.env, bundle, "flux_deploy_key"); err != nil {
		return err
	}
	b.ageKey, err = secrets.Value(ctx, b.env, bundle, "cluster_age_key")
	return err
}

func (b *Bootstrap) installCilium(ctx context.Context, c Cluster, install bool) error {
	if install {
		c.say(CNI, "installing Cilium "+b.ciliumVersion)
		args := []string{"upgrade", "--install", "cilium", "cilium", "--repo", "https://helm.cilium.io", "--namespace", "kube-system", "--version", b.ciliumVersion}
		for _, values := range b.ciliumValues {
			args = append(args, "-f", values)
		}
		if _, err := c.env.Output(ctx, nil, "helm", args...); err != nil {
			return err
		}
		// Only the agents: under default deny the chart's other pods aren't ready before the security phase.
		c.say(CNI, "waiting for the Cilium agents")
		if _, err := c.kubectl(ctx, nil, "-n", "kube-system", "rollout", "status", "daemonset/cilium", "--timeout=10m"); err != nil {
			return err
		}
	}
	c.say(CNI, fmt.Sprintf("waiting for %d nodes to register", b.nodes))
	err := c.until(ctx, fmt.Sprintf("fewer than %d nodes registered", b.nodes), func() (bool, error) {
		out, err := c.kubectl(ctx, nil, "get", "nodes", "-o", "name")
		return err == nil && len(strings.Fields(out)) >= b.nodes, err
	})
	if err != nil {
		return err
	}
	c.say(CNI, "waiting for every node to be Ready")
	_, err = c.kubectl(ctx, nil, "wait", "--for=condition=Ready", "nodes", "--all", "--timeout=10m")
	return err
}

func (b *Bootstrap) applyPolicies(ctx context.Context, c Cluster, install bool) error {
	if !install {
		return nil
	}
	// Cilium registers its CRDs after it starts.
	c.say(Security, "waiting for Cilium's policy CRDs")
	err := c.until(ctx, "Cilium's policy CRDs are not established", func() (bool, error) {
		_, err := c.kubectl(ctx, nil, "wait", "--for=condition=Established", "--timeout=5s", "crd/ciliumnetworkpolicies.cilium.io", "crd/ciliumclusterwidenetworkpolicies.cilium.io")
		return err == nil, err
	})
	if err != nil {
		return err
	}
	c.say(Security, "applying kubernetes/"+b.policiesFrom)
	return c.apply(ctx, fluxManager, b.policies)
}

func (b *Bootstrap) installFlux(ctx context.Context, c Cluster, installOperator bool) error {
	// Under default deny, the label is the operator's only way to the API server until Flux's own policies exist.
	ns, err := yamledit.Marshal(map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{
		"name": namespace, "labels": map[string]string{"autark8s.org/api-server-access": "true"}}})
	if err != nil {
		return err
	}
	if err := c.apply(ctx, ownManager, ns); err != nil {
		return err
	}
	if installOperator {
		c.say(Flux, "installing the Flux Operator "+b.operatorVersion)
		if _, err := c.env.Output(ctx, nil, "helm", "upgrade", "--install", "flux-operator", "oci://ghcr.io/controlplaneio-fluxcd/charts/flux-operator",
			"--namespace", namespace, "--version", b.operatorVersion, "--wait", "--timeout", "10m"); err != nil {
			return err
		}
	}
	c.say(Flux, "applying the Secrets flux-system and sops-age")
	source := map[string][]byte{"identity": b.deployKey}
	if b.knownHosts != "" {
		source["known_hosts"] = []byte(b.knownHosts)
	}
	if err := c.applySecret(ctx, namespace, source); err != nil {
		return err
	}
	if err := c.applySecret(ctx, "sops-age", map[string][]byte{"age.agekey": b.ageKey}); err != nil {
		return err
	}
	c.say(Flux, "applying the FluxInstance, which syncs "+b.syncRef+" from "+b.Repo.URL.String())
	return c.apply(ctx, ownManager, b.instance)
}

// applySecret sets the keys of a Secret of Flux's namespace and leaves its other keys as they are.
func (c Cluster) applySecret(ctx context.Context, name string, values map[string][]byte) error {
	data := map[string]string{}
	for key, value := range values {
		data[key] = base64.StdEncoding.EncodeToString(value)
	}
	secret, err := yamledit.Marshal(map[string]any{"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
		"metadata": map[string]string{"name": name, "namespace": namespace}, "data": data})
	if err != nil {
		return err
	}
	return c.apply(ctx, ownManager, secret)
}

// apply applies objects server-side: their values go to kubectl on stdin, and none lands in a last-applied annotation.
func (c Cluster) apply(ctx context.Context, manager string, objects []byte) error {
	_, err := c.kubectl(ctx, objects, "apply", "--server-side", "--field-manager="+manager, "-f", "-")
	return err
}

// exists says whether the object is there; a kind the cluster doesn't know has none.
func (c Cluster) exists(ctx context.Context, kind, ns, name string) (bool, error) {
	out, err := c.kubectl(ctx, nil, "get", "crd", kind, "--ignore-not-found", "-o", "name")
	if err != nil || out == "" {
		return false, err
	}
	out, err = c.kubectl(ctx, nil, "-n", ns, "get", kind, name, "--ignore-not-found", "-o", "name")
	return out != "", err
}

func (c Cluster) kubectl(ctx context.Context, stdin []byte, args ...string) (string, error) {
	out, err := c.env.Output(ctx, stdin, "kubectl", args...)
	return strings.TrimSpace(string(out)), err
}

// until asks every pause until done says yes, and fails with what after the last try.
func (c Cluster) until(ctx context.Context, what string, done func() (bool, error)) error {
	try := 0
	return wait.Until(ctx, pause, func() (bool, error) {
		try++
		ok, err := done()
		if ok || try < tries {
			return ok, nil
		}
		if ctx.Err() != nil {
			return true, ctx.Err()
		}
		return true, errors.Join(fmt.Errorf("%s after %s", what, time.Duration(tries)*pause), err)
	})
}

func (c Cluster) say(phase Phase, what string) { fmt.Fprintf(c.log, "%s: %s\n", phase, what) }

// ParsePhase reads a phase's name.
func ParsePhase(name string) (Phase, error) {
	if p := Phase(name); slices.Contains(Phases, p) {
		return p, nil
	}
	return "", fmt.Errorf("no phase %q: cni, security or flux", name)
}
