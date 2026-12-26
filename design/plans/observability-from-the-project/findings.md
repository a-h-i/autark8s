# Findings

Read on `main` at `102c15aa`, 2026-12-26.

## Today

- **A new cluster has Alloy and no writer.** `cli/internal/project/kubernetes/controllers.yaml.tmpl` lists `alloy` and the signals `metrics`, `logs` and `audit`. They forward to `prometheus.remote_write.default` and `loki.write.default`, which only `kubernetes/controllers/alloy/write/{local,remote}/write.alloy` define.
- **Nothing names the cluster of the ingest.** It is the one that has `app:lgtm` and `write/local` (`cli/internal/component/apps.go`, `alloy.go`). The ingest's name is `observability.base_remote_url`, else `https://observability.<dns.infra.zone>` (`cli/internal/project/ingest.go:16`), so "no ingest" can't be said while the zone is set.
- **The ingest's side takes the same name:** `kubernetes/apps/lgtm/listenerset.yaml:18` and `certificates.yaml:10` read `${OBSERVABILITY_REMOTE_HOST}` from `kubernetes/settings/observability-vars.yaml`, which both Flux layers require (`kubernetes/cluster/infrastructure.yaml:29`, `apps.yaml:31`).
- **A host's Alloy role refuses without a URL and a password** (`ansible/ansible_collections/autark8s/host/roles/alloy/tasks/main.yml:2`). It is the last role of `playbooks/host.yml:34`, and `playbooks/update.yml:19` runs its install tasks. No other role reads it. It also gives the `alloy` group the audit log.
- **The inventory leaves the URL out** when neither the setting nor the zone is set (`cli/internal/ansible/inventory.go:179`).
- **A writer's credential and its hash are made by hand,** and so are its Alertmanager route and its place in Grafana ([the runbook](../../../docs/runbooks/add-an-observability-tenant.md)). The LGTM starter writes them once, for the clusters there are then (`cli/internal/component/component.go:107`).

## The update

- **A step is tied to a release** and frozen once it is out (`cli/internal/update/snapshot.go:38`, [the release flow](../../../docs/contributing/release-flow.md)). v0.2.3 is the newest snapshot (`snapshot.go:65`), about to be tagged.
- **A step has moved entries into `generated/` before:** `cli/internal/update/generated_folder.go` did it for TopoLVM. On a set-up it doesn't recognise it changes nothing and says what to do (`:126`).
- **A step can add a key to `autark8s.yaml`** and keep the comments (`cli/internal/update/repo_block.go:169`).
- **`cluster sync` refuses an entry that both kustomizations would list** (`cli/internal/entail/entail.go:252`).
- **The generated kustomization has no `components`** yet (`cli/internal/entail/vars.go:97`).
- **A platform path that moves breaks a project that still lists it:** nothing aliases one. The paths under `controllers/alloy/` therefore stay.

## A neighbour

- **[Certificate issuers](../../dns.md#5-what-the-cluster-runs) is the pattern this plan follows.** A project without `certificates` has no ACME issuer, the update of v0.2.3 writes the key for a project that has one, and `check`, `cluster sync` and `cluster add` refuse a leftover `dns.acme_email` and name the update (`docs/releases/v0.2.3/certificate-issuers.yaml`). A cluster that lists the old issuer by hand keeps working.
- **sops leaves key names in clear** (`cli/internal/entail/tsig.go:41`), so a command can see that `hosts.sops.yaml` has `alloy_ingest_password` without a key.

## What the reviews found

- **The ingest's name does not follow its cluster's.** It is `observability.<zone>` whatever the cluster is called (`cli/internal/project/ingest.go:45`), and the update journey's ingest cluster is `obs` (`tests/update-journey/inputs.sh:14`).
- **Every sync writes the shared `observability-vars.yaml`** (`cli/internal/entail/entail.go:187`), which the writer, its egress policy, and LGTM's listener and certificate read.
- **`cluster add` derives the cluster's files itself** (`cli/autark8s/cmd/cluster/add.go:99`), and calls `IngestURL` before (`:67`, `cli/internal/project/clusteradd.go:129`).
- **`update` refuses a release that is not listed** (`cli/internal/update/update.go`, a reviewer's reading), so a live update waits for a candidate. The reference project moves after publication ([the release flow](../../../docs/contributing/release-flow.md)).
- **The `substitution` check refuses a variable with no key,** so a project with no ingest keeps both keys, empty (a reviewer's reading, not run).
- **A sync makes a TSIG secret with sops and the cluster's rule, and no age key** (`cli/internal/entail/tsig.go`, a reviewer's reading).

## What writing the first scenarios found

- **`component add <cluster> infra:alloy:write-remote` adds only the writer.** On the `small` fixture without its Alloy entries the cluster then does not build (the specification agent's run).
- **`autark8s update` does nothing on a project that pins the release already:** with v0.2.2 it prints `already on v0.2.2` (the same run).
- **`app:lgtm` with both keys of `observability-vars.yaml` empty fails `check`** on two objects with no host name, and neither message names the setting (the same run, on the `forgejo` fixture).
- **`alloy_ingest_url_unencrypted` is a documented setting** that replaces the address for hosts; the reference project and the `forgejo` fixture have it.
- **`autark8s repo set` is the neighbour for a command that sets a project's fact:** it writes the key, renders the shared settings file, and asks before it writes or takes `--apply` (`docs/cli/autark8s.md`).

## A cluster in rootless containers

From the spike of the Kubernetes upgrade plan, 2026-12-26 (branch `upgrade-container-spike`, commit `b05f7484`; its lead's summary of the worker's report, not run again here).

- **A full Kubernetes runs on `images/talos-test-node` in rootless podman:** three control planes and a worker, all nodes Ready and all pods Running about 70 seconds after the containers start, with Talos's default network (flannel and kube-proxy). It passed three of three runs on a GitHub `ubuntu-24.04` runner.
- **Ordinary pods reach Ready,** and pod to pod across nodes and service DNS from another node work.
- **A pod can't reach a Service whose backend is on its own node:** the host has no `br_netfilter` and a rootless container can't load it. Seen locally, not on the runner.
- **A run costs** about 4.2 GiB of volumes, a 249 MB node image and about 46 image pulls with nothing cached. The nodes must reach `registry.k8s.io` and `ghcr.io`.
- **Not tried there:** Flux's controllers, a HelmRelease, a DaemonSet with the node's paths such as Alloy's, one control plane.
- **Cilium can't run in them.** The kernel refuses every eBPF map and program in a rootless container, with every capability given: `mount bpffs` is denied, `map create failed: Operation not permitted`, a program load ends in `-EPERM`. The platform's Cilium 1.20.6 stops in `mount-bpf-fs`, and with every optional eBPF feature off the agent still exits. No Helm value changes it. This plan's own spike, 2026-12-26: branch `cilium-container-spike`, `spike/cilium-containers/REPORT.md`, on Fedora 45 with kernel 7.3.10 and podman 6.2.1.
- **So a cluster's Flux layers can't become Ready there:** the controllers layer holds Cilium. Not tried: rootful podman, a BPF token, Flux's layer on flannel without Cilium.

## Tried

- **Alloy builds from inside `generated/`.** With `alloy`, the three signals and `write/remote` in `controllers/generated/kustomization.yaml`, and a `metrics-drop.alloy` of the cluster's own and `signals/traces` as components of the cluster's kustomization, `kustomize build` (v5.8.3, a scratch copy of `kubernetes/controllers/alloy`) gives one `alloy-node` ConfigMap with all nine files, the cluster's `metrics-drop.alloy` in it, and the writer's patch on both HelmReleases.
- **An addition without Alloy does not build:** `signals/traces` with no `alloy` fails with "does not exist; cannot merge or replace" (a reviewer's build, not repeated).
- **Not tried:** what Flux does with a ConfigMap of `observability-vars` that has no ingest in it; a full `autark8s update` of a project.
