# Findings

Read on `main` at `102c15aa`, 2026-12-26. What the later iterations rest on.

## A tenant's other parts

- **A tenant's Alertmanager route and its place in Grafana are made by hand** ([the runbook](../../../docs/runbooks/add-an-observability-tenant.md)). The LGTM starter writes them once, for the clusters there are then (`cli/internal/component/component.go:107`).

## A cluster in rootless containers

From the spike of the Kubernetes upgrade plan, 2026-12-26 (branch `upgrade-container-spike`, commit `b05f7484`; its lead's summary of the worker's report, not run again here).

- **A full Kubernetes runs on `images/talos-test-node` in rootless podman:** three control planes and a worker, all nodes Ready and all pods Running about 70 seconds after the containers start, with Talos's default network (flannel and kube-proxy). It passed three of three runs on a GitHub `ubuntu-24.04` runner.
- **Ordinary pods reach Ready,** and pod to pod across nodes and service DNS from another node work.
- **A pod can't reach a Service whose backend is on its own node:** the host has no `br_netfilter` and a rootless container can't load it. Seen locally, not on the runner.
- **A run costs** about 4.2 GiB of volumes, a 249 MB node image and about 46 image pulls with nothing cached. The nodes must reach `registry.k8s.io` and `ghcr.io`.
- **Not tried there:** Flux's controllers, a HelmRelease, a DaemonSet with the node's paths such as Alloy's, one control plane.
- **Cilium can't run in them.** The kernel refuses every eBPF map and program in a rootless container, with every capability given: `mount bpffs` is denied, `map create failed: Operation not permitted`, a program load ends in `-EPERM`. The platform's Cilium 1.20.6 stops in `mount-bpf-fs`, and with every optional eBPF feature off the agent still exits. No Helm value changes it. This plan's own spike, 2026-12-26: branch `cilium-container-spike`, `spike/cilium-containers/REPORT.md`, on Fedora 45 with kernel 7.3.10 and podman 6.2.1.
- **So a cluster's Flux layers can't become Ready there:** the controllers layer holds Cilium. Not tried: rootful podman, a BPF token, Flux's layer on flannel without Cilium.

## A tenant without an Alertmanager config

Read on 2026-12-29 in the source of Mimir 3.2.7, the version of the pinned chart `mimir-distributed` 6.2.3. Not seen live.

- The chart sets a fallback config, one receiver that sends nowhere (`values.yaml`, `alertmanager.fallbackConfig`).
- To use it for a tenant with no config, Mimir first stores an empty config for the tenant (`pkg/alertmanager/multitenant.go`, `alertmanagerFromFallbackConfig`).
- The platform keeps the configs in local storage (`cli/internal/component/starters/lgtm/alertmanager-patch.yaml:18-21`), which is read-only (`pkg/alertmanager/alertstore/local/store.go`, `SetAlertConfig`). The store fails, and Mimir answers that tenant's requests with a 500, "Failed to initialize the Alertmanager".
- A config that is there and blank takes the fallback without a write (`multitenant.go`, `setConfig`).
