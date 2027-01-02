// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package effects

import (
	"fmt"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/entail"
)

// Unwritten names each DNS provider that lacks its writer file, and any opted-in ACME issuer waiting on a cluster with no DNS provider.
func Unwritten(cluster string, files entail.Plan) []string {
	what := "external-dns"
	if files.HasACMEIssuers {
		what = "external-dns or DNS-01 solver"
	}
	var lines []string
	for _, p := range files.Unwritten {
		lines = append(lines, fmt.Sprintf("dns: no %s for %s: run `autark8s cluster dns writer add %s %s`", what, p, cluster, p))
	}
	if len(files.WaitingACMEIssuers) > 0 {
		lines = append(lines, fmt.Sprintf("dns: no DNS-01 solver for %s: no DNS provider covers %s yet (configure dns.infra.provider or dns.app_zones and its writer file)", strings.Join(files.WaitingACMEIssuers, ", "), cluster))
	}
	return lines
}

// StoppedDNS says which names the cluster no longer writes, and what becomes of their records.
func StoppedDNS(cluster string, files entail.Plan) []string {
	if len(files.StoppedDNS) == 0 {
		return nil
	}
	what := "external-dns"
	if files.HasACMEIssuers {
		what = "external-dns and certificates"
	}
	return []string{fmt.Sprintf("this stops %s on %s for %s: their records stay as they are and are no longer updated", what, cluster, strings.Join(files.StoppedDNS, ", "))}
}

// Unstated names the command that states an identity, for each writer the cluster has that sync could grant its zones to.
func Unstated(cluster string, files entail.Plan, unstated []string) []string {
	var lines []string
	for _, p := range unstated {
		if slices.Contains(files.Unwritten, p) {
			continue
		}
		lines = append(lines, fmt.Sprintf("info: dns.writers.%s is unset; grant zones automatically with `autark8s cluster dns writer add %s %s --writer <principal>` (leave unset if the writer already has its rights)", p, cluster, p))
	}
	return lines
}

// SelfSignedIngest says what a self-signed certificate does to the telemetry that the cluster receives. already says that selfsigned was
// the default issuer before.
func SelfSignedIngest(cluster string, already bool) string {
	verb := "becomes"
	if already {
		verb = "is"
	}
	return fmt.Sprintf("selfsigned %s the default issuer of %s, which receives the telemetry: hosts and clusters that don't trust its certificate deliver nothing, unless you patch that certificate to another issuer", verb, cluster)
}

// AlloyRemoved says what goes with the Alloy that the cluster loses, or "".
func AlloyRemoved(cluster string, a entail.Alloy) string {
	if !a.Removed {
		return ""
	}
	rules := "its alert rules are"
	if a.RemovedHostRules {
		rules = "its alert rules and the hosts' are"
	}
	return fmt.Sprintf("this removes Alloy from %s: it sends nothing, and %s no longer synced", cluster, rules)
}

// VolumesWarning says what Flux does to the volumes of a cluster that loses TopoLVM.
const VolumesWarning = "make sure no valuable data is left on its TopoLVM volumes before Flux applies this change from main"

// TopoLVMRemoved says that the files take TopoLVM out of the cluster.
func TopoLVMRemoved(cluster string) []string {
	return []string{
		fmt.Sprintf("this removes TopoLVM from %s: its storage classes and its node pods", cluster),
		"  remove your own patches of its storage classes too, such as the one that makes a class the default",
	}
}

// bundleWarning says what becomes of a pod that mounts the bundle once it is gone.
const bundleWarning = "the ConfigMap and the Secret autark8s-trust-roots leave every namespace: a pod of yours that mounts either without optional: true won't start again, and a Postgres object store of yours that names the Secret as its endpointCA needs it taken out first"

// TrustRoots says that the files add the trusted roots' part to the cluster, or take it out.
func TrustRoots(cluster string, action entail.Action) []string {
	switch action {
	case entail.Create:
		return []string{fmt.Sprintf("this adds trust-manager to %s, with a bundle of the public roots and the project's in every namespace", cluster)}
	case entail.Remove:
		return []string{
			fmt.Sprintf("this removes trust-manager and its bundle from %s, and the platform's patches that read it from the controllers and apps layers", cluster),
			"  " + bundleWarning,
		}
	}
	return nil
}
