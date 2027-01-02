# Labelling convention

The labels this repo sets, so that observability and other tools can aggregate by them, and scheduling, policies and checks can select on them.

## Principles

- **Kubernetes' well-known and recommended keys first.**
- **Our own keys only under `autark8s.org/`,** and only when something selects on them: scheduling, a policy, a selector or a query someone runs.
- **Labels are for selecting.** Annotations hold everything else: descriptions, links and tool settings.
- **Values match the names in the repo:** a pool's key, a VM's name, a host's `name`.

## Nodes

On every node. The module `tofu/modules/topology` derives the last three from the [topology](../docs/project/topology.md):

| Label                           | Value                                        |
| ------------------------------- | -------------------------------------------- |
| `kubernetes.io/hostname`        | The VM's name.                               |
| `topology.kubernetes.io/zone`   | The host's `name`.                           |
| `topology.kubernetes.io/region` | The host's `region`, such as `fsn1.hetzner`. |
| `autark8s.org/pool`             | The node pool's name.                        |

A pool can add its own labels in the topology.

## Apps

A convention for the workloads you write; nothing checks it. [Adding an app](../docs/runbooks/add-an-app.md) uses it.

| Label                         | Value                                                                               |
| ----------------------------- | ----------------------------------------------------------------------------------- |
| `app.kubernetes.io/name`      | The workload's own name: `backend`, `worker`. Services and policies select on it.   |
| `app.kubernetes.io/component` | Its role, when one workload has several: `api`, `scheduler`.                        |
| `app.kubernetes.io/part-of`   | The app's name. It tells apps apart in metrics and dashboards that span namespaces. |

- **One app, one namespace, named after the app.** The namespace is what groups an app.
- **Not on what a chart or an operator creates,** such as a database's pods: charts use the same keys with meanings of their own. Select those pods by the labels their chart or operator sets.

## Our keys

Every `autark8s.org/` key, and what selects on it. A new key gets its row here in the same change.

| Key                                 | On                                                                      | Value                                                                                   | Selected by                                                                                                                                     |
| ----------------------------------- | ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `autark8s.org/adi-live`             | A temporary Hetzner DNS zone                                            | `hetzner`                                                                               | The Hetzner live test checks this label before deleting the zone                                                                                |
| `autark8s.org/pool`                 | Nodes, as a label; a pool may also use it as a taint key                | The node pool's name                                                                    | Scheduling: node selectors, affinity and tolerations                                                                                            |
| `autark8s.org/resourceset`          | The `ResourceSetInputProvider`s in `kubernetes/<cluster>/lb-pools.yaml` | The name of the ResourceSet that reads them: `lb-pools`                                 | That ResourceSet's `inputsFrom` selector                                                                                                        |
| `autark8s.org/helm-strategy`        | A `HelmRelease`                                                         | `own`: it sets its own install and upgrade strategy                                     | `kubernetes/cluster/helm-defaults`, which patches every HelmRelease without it                                                                  |
| `autark8s.org/helm-drift-detection` | A `HelmRelease`                                                         | `own`: it sets its own drift detection                                                  | `kubernetes/cluster/helm-defaults`, which patches every HelmRelease without it                                                                  |
| `autark8s.org/api-server-access`    | A `Namespace`                                                           | `"true"`: the pods in it may reach the API server                                       | The cluster-wide policy `api-server-labelled-namespaces` in `kubernetes/configs/security`                                                       |
| `autark8s.org/world-ingress`        | A pod                                                                   | `"true"`: it may receive traffic from outside the cluster                               | The cluster-wide policy `deny-world-ingress` in `kubernetes/configs/security`, which denies it to every pod without this label                  |
| `autark8s.org/public-address`       | The `Service` of the Envoy proxies, set by the `EnvoyProxy` `default`   | `"true"`: the Service takes a public address from the load-balancer pools               | The `CiliumLoadBalancerIPPool`s that the `lb-pools` ResourceSet renders, in their `serviceSelector`                                             |
| `autark8s.org/gateway-attach`       | A `Namespace`                                                           | `"true"`: its `ListenerSet`s may attach to the Gateway                                  | The Gateway `public` in `kubernetes/configs/gateway`, in `allowedListeners`                                                                     |
| `autark8s.org/gateway-backend`      | A pod                                                                   | `"true"`: Envoy's proxies may send traffic to it                                        | The cluster-wide policy `envoy-proxy-egress` in `kubernetes/configs/gateway/policies`; the pod's own policy must allow the proxies on its ports |
| `autark8s.org/alloy-config`         | A `ConfigMap` Alloy reads                                               | `"true"`: its files are an Alloy config                                                 | The `alloy-syntax` check, which validates every ConfigMap that has it                                                                           |
| `autark8s.org/alertmanager-config`  | A `ConfigMap`                                                           | `"true"`: each key is one tenant's Alertmanager config                                  | The `alertmanager-config` check, which runs `amtool check-config` on every key                                                                  |
| `autark8s.org/trust-roots`          | A Postgres `ObjectStore`                                                | `"true"`: while the project names a root, its `endpointCA` is the trusted roots' bundle | The patch in `kubernetes/controllers/trust-roots/callers/postgres-backup`, listed by a cluster's `apps` and `controllers` layers                |
| `autark8s.org/tenant`               | A `PrometheusRule`                                                      | `hosts`: a rule about the hosts, not the cluster                                        | The observability cluster's Alloy, which syncs such a rule to the ruler tenant of that name; a rule without it goes to the cluster's own tenant |
| `autark8s.org/ruler`                | A `PrometheusRule`                                                      | `loki`: a rule written in LogQL                                                         | Alloy's rule sync: it sends such a rule to Loki's ruler, and every other one to Mimir's                                                         |
| `autark8s.org/storage-drive`        | StorageClasses                                                          | `nvme`, `ssd` or `hdd`; `mixed` on `any-disk` when its disks differ                     | Nothing selects on it yet                                                                                                                       |
| `autark8s.org/storage-raid`         | StorageClasses                                                          | The RAID level, such as `"1"`, or `"none"`; `mixed` as above                            | Nothing selects on it yet                                                                                                                       |
| `autark8s.org/storage-encrypted`    | StorageClasses                                                          | `"true"` or `"false"`; `mixed` as above                                                 | Nothing selects on it yet                                                                                                                       |

The three storage keys are an exception to "only when something selects on them": a StorageClass's parameters can't be changed on an existing class, so its type is written on it from the start. `autark8s cluster sync` sets them, and every value is a string.

## Setting and changing a label

- **An opt-in label's value is `"true"`, quoted.** Unquoted, YAML reads a boolean, and the API refuses it as a label value.
- **Where a label is set:**

  | On                    | Where                                                                                             |
  | --------------------- | ------------------------------------------------------------------------------------------------- |
  | A node                | The pool's `labels` in the cluster's topology file                                                |
  | A namespace           | The app's `namespace.yaml`. `kube-system` is Talos's: select it by name                           |
  | A pod you write       | The pod template's `metadata.labels`                                                              |
  | A pod from a chart    | The chart's value for pod labels. Without one, a post-renderer patch in the `HelmRelease`         |
  | A generated ConfigMap | `options.labels` on the generator, or `generatorOptions.labels` for every generator in the folder |

- **For a whole folder, Kustomize's `labels` with `includeSelectors: false`.** `commonLabels` writes into selectors too, which breaks the next point.
- **A workload's selector can't be changed** on a Deployment, StatefulSet, DaemonSet or Job. A new label goes on the pod template only; changing the selector means deleting and recreating the workload. A Service's selector can change.
- **`app.kubernetes.io/version` stays out of every selector:** it changes with each release.
- **A policy sees labels, never annotations:** a pod's own, and its namespace's. A Cilium policy reads a namespace's label as `k8s:io.cilium.k8s.namespace.labels.<key>`.
- **A label a policy selects on grants access.** Of our keys: `api-server-access`, `world-ingress`, `gateway-attach`, `gateway-backend` and `public-address`. Adding one to a pod or a namespace is a security change: check what receives it, and that the repo's files set it, not a chart's default.
- **Before renaming or removing a key,** search `kubernetes/` for what selects on it. A policy that stops matching either cuts traffic or stops guarding it.
- **Moving a selected object onto a new key takes three pushes,** because the selector and what it selects are applied by different layers, minutes apart: the selectors sit in `configs`, most of what they select in `apps`.
  1. Add the new key beside the old one on everything selected, and let it apply.
  2. Change the selector.
  3. Remove the old key.

  This is the order for a cluster that used other keys and is moving onto the platform's. What each selector waits on:

  | Key                 | Add it first to                                                         | Or else                                          |
  | ------------------- | ----------------------------------------------------------------------- | ------------------------------------------------ |
  | `gateway-attach`    | The namespaces with a `ListenerSet`                                     | Their routes detach from the Gateway             |
  | `gateway-backend`   | The pods behind a route                                                 | Envoy's proxies can't reach them                 |
  | `world-ingress`     | The pods that take traffic from outside, Envoy's proxies among them     | That traffic is dropped                          |
  | `public-address`    | The Service of the Envoy proxies                                        | It loses its public address                      |
  | `api-server-access` | The namespaces whose pods call the API server, `flux-system` among them | Those pods can't reach the API server            |
  | `resourceset`       | The `ResourceSetInputProvider`s in `kubernetes/<cluster>/lb-pools.yaml` | The load-balancer pools are built from no inputs |
