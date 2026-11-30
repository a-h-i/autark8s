# Labelling convention

The labels this repo sets, so that observability and other tools can aggregate by them, and scheduling, policies and checks can select on them.

## Principles

- **Kubernetes' well-known and recommended keys first.**
- **Our own keys only under `autark8s.org/`,** and only when something selects on them: scheduling, a policy, a selector or a query someone runs.
- **Labels are for selecting.** Annotations hold everything else: descriptions, links and tool settings.
- **Values match the names in the repo:** a pool's key, a VM's name, a host's `name`.

## Nodes

On every node. The module `tofu/modules/topology` derives the last three from the [topology](../topology/README.md):

| Label | Value |
|---|---|
| `kubernetes.io/hostname` | The VM's name. |
| `topology.kubernetes.io/zone` | The host's `name`. |
| `topology.kubernetes.io/region` | The host's `region`, such as `fsn1.hetzner`. |
| `autark8s.org/pool` | The node pool's name. |

A pool can add its own labels in the topology.

## Our keys

Every `autark8s.org/` key, and what selects on it. A new key gets its row here in the same change.

| Key | On | Value | Selected by |
|---|---|---|---|
| `autark8s.org/pool` | Nodes, as a label; a pool may also use it as a taint key | The node pool's name | Scheduling: node selectors, affinity and tolerations |
| `autark8s.org/resourceset` | The `ResourceSetInputProvider`s in `kubernetes/clusters/<cluster>/lb-pools.yaml` | The name of the ResourceSet that reads them: `lb-pools` | That ResourceSet's `inputsFrom` selector |
| `autark8s.org/helm-strategy` | A `HelmRelease` | `own`: it sets its own install and upgrade strategy | `kubernetes/clusters/base/helm-defaults`, which patches every HelmRelease without it |
| `autark8s.org/helm-drift-detection` | A `HelmRelease` | `own`: it sets its own drift detection | `kubernetes/clusters/base/helm-defaults`, which patches every HelmRelease without it |
| `autark8s.org/api-server-access` | A `Namespace` | `"true"`: the pods in it may reach the API server | The cluster-wide policy `api-server-labelled-namespaces` in `kubernetes/infrastructure/configs/base/security` |
| `autark8s.org/world-ingress` | A pod | `"true"`: it may receive traffic from outside the cluster | The cluster-wide policy `deny-world-ingress` in `kubernetes/infrastructure/configs/base/security`, which denies it to every pod without this label |
