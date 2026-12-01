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

## Apps

A convention for the workloads you write; nothing checks it. [Adding an app](../docs/runbooks/add-an-app.md) uses it.

| Label | Value |
|---|---|
| `app.kubernetes.io/name` | The workload's own name: `backend`, `worker`. Services and policies select on it. |
| `app.kubernetes.io/component` | Its role, when one workload has several: `api`, `scheduler`. |
| `app.kubernetes.io/part-of` | The app's name. It tells apps apart in metrics and dashboards that span namespaces. |

- **One app, one namespace, named after the app.** The namespace is what groups an app.
- **Not on what a chart or an operator creates,** such as a database's pods: charts use the same keys with meanings of their own. Select those pods by the labels their chart or operator sets.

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
| `autark8s.org/public-address` | The `Service` of the Envoy proxies, set by the `EnvoyProxy` `default` | `"true"`: the Service takes a public address from the load-balancer pools | The `CiliumLoadBalancerIPPool`s that the `lb-pools` ResourceSet renders, in their `serviceSelector` |
| `autark8s.org/gateway-attach` | A `Namespace` | `"true"`: its `ListenerSet`s may attach to the Gateway | The Gateway `public` in `kubernetes/infrastructure/configs/base/gateway`, in `allowedListeners` |
| `autark8s.org/gateway-backend` | A pod | `"true"`: Envoy's proxies may send traffic to it | The cluster-wide policy `envoy-proxy-egress` in `kubernetes/infrastructure/configs/base/gateway/policies`; the pod's own policy must allow the proxies on its ports |
| `autark8s.org/alloy-config` | A `ConfigMap` Alloy reads | `"true"`: its files are an Alloy config | The `alloy-syntax` check, which validates every ConfigMap that has it |
| `autark8s.org/alertmanager-config` | A `ConfigMap` | `"true"`: each key is one tenant's Alertmanager config | The `alertmanager-config` check, which runs `amtool check-config` on every key |
| `autark8s.org/tenant` | A `PrometheusRule` | `hosts`: a rule about the servers, not the cluster | The observability cluster's Alloy, which syncs such a rule to the ruler tenant of that name; a rule without it goes to the cluster's own tenant |
| `autark8s.org/ruler` | A `PrometheusRule` | `loki`: a rule written in LogQL | Alloy's rule sync: it sends such a rule to Loki's ruler, and every other one to Mimir's |
| `autark8s.org/storage-drive` | StorageClasses | `nvme`, `ssd` or `hdd`; `mixed` on `any-disk` when its disks differ | Nothing selects on it yet |
| `autark8s.org/storage-raid` | StorageClasses | The RAID level, such as `"1"`, or `"none"`; `mixed` as above | Nothing selects on it yet |
| `autark8s.org/storage-encrypted` | StorageClasses | `"true"` or `"false"`; `mixed` as above | Nothing selects on it yet |

The three storage keys are an exception to "only when something selects on them": a StorageClass's parameters can't be changed on an existing class, so its type is written on it from the start. `scripts/render-storage` sets them, and every value is a string.
