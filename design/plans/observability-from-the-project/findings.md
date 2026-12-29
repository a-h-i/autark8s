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

## Retention in the three stores

Read on 2026-12-29 in the platform's files and upstream's source. Nothing was run; the charts were rendered once, for the restarts.

- **Today's periods are in the platform's files:** Mimir 30 days with `ci` at 14 days and `hosts` at a year (`kubernetes/apps/lgtm/mimir/helmrelease.yaml:271-280`); Loki 30 days, a year for `{log_type="audit"}` in every tenant, `ci` at 14 days and `hosts` at a year (`loki/helmrelease.yaml:121-137`); Tempo 14 days and no tenant named (`tempo/helmrelease.yaml:64`). No test pins a value.
- **Loki applies the period in force to every stored chunk,** so a shorter period deletes logs already there (`pkg/compactor/retention/expiration.go`, `Expired`, at v3.7.0). Its retention page says a change is "not retroactive"; the source says otherwise. A period of zero keeps forever.
- **Loki's stream rules:** a tenant with rules of its own does not read the default rules, and a rule's period is 24 hours or more ([research](../../research/loki.md#retention), not read again).
- **Tempo takes a tenant's period when it is not zero,** and with a default of zero it marks every finished block for deletion (`tempodb/retention.go`, `retainTenant`, at v3.1.1). So Tempo has no value for forever.
- **Tempo's override for a tenant replaces the defaults for it,** the span metrics' processors among them ([research](../../research/tempo.md#retention-and-per-tenant-overrides), not read again).
- **Mimir:** a period of zero keeps forever, and the overrides are read again without a restart ([research](../../research/mimir.md#per-tenant-retention), not read again).
- **Loki copies the default stream rules to a tenant, and a tenant's own list replaces them** (`pkg/validation/limits.go`, at v3.7.0, read by the design's reviewer).
- **What restarts,** from the reviewer's render of the pinned charts with the platform's values: a tenant's override in Tempo changes the config checksum of its pod; a changed default does so in Loki, and in Mimir on 15 pod templates; a tenant's override in Mimir or Loki changes the runtime ConfigMap only.
- **Tempo's default period is a Go duration,** which has no `d`; a tenant's is a Prometheus duration and takes it (`tempodb/config.go`, `modules/overrides/config.go`, read by the reviewer).

## The periods through a ResourceSet

From a spike on 2026-12-29 with the pinned helm, kustomize and flux-operator and the three pinned charts. Rendered and read; nothing ran on a cluster.

- **Flux merges the values a HelmRelease reads from a ConfigMap first, and its own `spec.values` over them** (helm-controller 1.7.3 of Flux 2.10.2; ran its merge function). Maps merge and lists are replaced. So with the periods in the platform's `spec.values` a rendered default, `ci` or `hosts` has no effect, and with them removed a person's patch of `spec.values` wins over the rendered ones.
- **One input can hold a map of tenants and the template loops over it** (ran `flux-operator build resourceset`). One input per tenant cannot fill one ConfigMap.
- **`helm template` of the three charts with the rendered values** showed every period of a test case: defaults, `hosts`, a cluster with three of its own, and an audit rule only for the cluster that states another audit period.
- **A ConfigMap that is optional and missing gives the chart's own periods:** a day in Tempo, forever in Mimir and Loki (read).
- **Flux reconciles a HelmRelease at once when a ConfigMap it reads changes,** if the ConfigMap carries `reconcile.fluxcd.io/watch: Enabled`; otherwise at its interval (read).
- **A ResourceSet reads inputs only from its own namespace** (read).
- **Moving to this arrangement with no tenant stated changes no pod template** (compared the renders).
- **Flux does not substitute `${...}` in these three HelmReleases;** each turns it off.
- **Only a cluster shows:** a HelmRelease waiting and then upgrading, the reconcile at once, and each store taking the config and reporting the periods.

## Signing in with tokens

From the spike of [#1748](https://github.com/a-h-i/autark8s/issues/1748), run on 2026-12-29 on the `full` stage with Envoy Gateway 1.10.1 and Alloy 1.23.0, a second cluster in kind, and a local gateway for the cases that break things. Its scripts are on the branch `ingest-sign-in-spike`. Seen live unless marked read.

- **The gateway checks a token against keys given inline,** with no URL to fetch (`SecurityPolicy`, `jwt.providers[].localJWKS`). A policy takes at most 16 providers; a second route with its own policy goes past that.
- **One provider per tenant, and a rule that ties the provider to `X-Scope-OrgID`,** keeps writers apart: 25 local cases and the ingest's real stores, none passed as another. The writer sends its tenant and the gateway checks it; today the gateway sets it.
- **A key set that is not JSON, or has no keys, is accepted by the policy and rejected by Envoy,** which then keeps the old listener. After a restart of the gateway there is none. The password list has the same flaw upstream (envoyproxy/gateway#10494, read).
- **Alloy drops what a 401 refuses and retries what a 503 refuses.** With the refusals turned into 503 (`BackendTrafficPolicy`, `responseOverride`), nothing was lost across an ended token or a writer's API server that was down.
- **A cluster:** Alloy reads the service account token again for each request (`bearer_token_file`; traces through `local.file` and `otelcol.auth.bearer`), and went through renewals with no restart. The issuer is the cluster's API endpoint. The key set derived from `certs.k8sserviceaccount.key` in the cluster's Talos secrets equals the one the cluster serves. The kubelet renews at 80% of a token's life or after 24 hours (read), so 48 hours leaves a day for an API server that is down.
- **A host:** a timer signed a token with an Ed25519 key kept on the host, and Alloy read each new one, with SELinux enforcing. Hosts have no `openssl` command. A one-hour token with no "not before" time passed with the clock 15 minutes off either way.
- **Both schemes at once:** one policy cannot hold both (envoyproxy/gateway#8491, read). A second route that repeats the paths and matches a bearer token can. A host went from password to token by a reload with no line lost.
- **A stronger hash is not coming soon:** envoyproxy/gateway#8969 and envoyproxy/envoy#36278 are open with no milestone (read on 2026-12-29).
- **Not tried:** the platform's own Alloy releases and `autark8s update` in this scheme, a host's reboot, a clock that is really off, the renewal after 24 hours, several replicas of the gateway.
