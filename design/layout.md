# Repo layout

How this repo is organised so that it can run several clusters on several servers. It applies to every cluster. Examples use `observability`, `ci` and `<cluster>` for any cluster.

**The trees below are examples.** They show the conventions with sample entries. They aren't a listing of every cluster, controller or app, so adding one doesn't change them. Change them only when a convention changes.

## 1. Principles

- **A shared base and a per-cluster overlay, everywhere.** Each component has one base. Each cluster lists the components it runs and customises them in its own folder. Adding a cluster means adding folders, never editing another cluster's.
- **Three Flux layers per cluster, applied in order:**
  1. controllers: CRDs and operators;
  2. configs: custom resources that need those CRDs;
  3. apps: workloads.
- **Secrets live only in cluster folders**, never in a base. Each cluster's secrets are encrypted to that cluster's key.
- **Servers and clusters are described separately**, so one server can carry VMs from several clusters.
- **No application code.** A change to an app is built into an image in a repo of its own, and this repo deploys that image.

## 2. Top level

```
.
├── .sops.yaml                      who can decrypt what, by path (§6)
├── .gitleaks.toml                  secret-scan rules for scripts/check
├── .editorconfig                   UTF-8, LF, final newline, no trailing whitespace, 2-space indents
├── .github/workflows/              CI: scripts/check and the script tests, and the same on a BSD userland
├── mise.toml                       pinned tool versions
├── mise.lock                       their download URLs and checksums, written by `mise lock`
├── renovate.json                   where Renovate finds the pinned versions; scripts/outdated runs it
├── AGENTS.md                       instructions for coding agents; CLAUDE.md imports it
├── dashboards/                     Grafana's dashboards as JSON, one subfolder per Grafana folder, synced by Git Sync
├── design/                         how the repo is designed: this file, secrets, the labelling convention
├── docs/getting-started.md         how to turn a copy of this repo into your own
├── docs/runbook-writing-guide.md   what a runbook, a procedure and a troubleshooting page are
├── docs/runbooks/                  one per goal: the path to it
├── docs/procedures/                steps that several runbooks share, each written once
├── docs/troubleshooting/           what healthy looks like, how to check it, and the causes seen
├── docs/observability/             what metrics mean on the hosts and clusters
├── scripts/                        doctor, check, credentials on tmpfs, the OpenTofu wrapper (tofu),
│                                   cluster-bootstrap, the Hetzner auction watcher, robot,
│                                   host-capacity, outdated, talosconfig, kubeconfig, example-keys, host-luks-init,
│                                   cluster-key-init, deploy-key-init, talos-secrets-init, tofu-state-init, kubernetes-ca,
│                                   ramdisk, render-cluster-vars, prove-public-reply, secret-skeleton,
│                                   pre-push (the git hook); known_hosts.github holds GitHub's SSH host keys
├── images/                         container images built from this repo, one folder each;
│                                   bsd-userland/ runs the checks and tests on BSD tools
├── tests/                          tests for the scripts and the Talos configs
├── topology/
│   ├── schemas/                    a JSON Schema per kind of file below (the topology-schema check)
│   ├── hosts/
│   │   └── <server>.yaml           per server: libvirt URI, memory and reserve, CPU pools
│   │                               (exclusive and shared), disk layout; its pools derive from it
│   ├── clusters/
│   │   └── <cluster>.yaml          per cluster: its node pools, and in each its VMs, placed
│   │                               on a host and drawing on that host's pools, with sizes and IPs
│   └── vswitches/
│       └── <vswitch>.yaml          per Hetzner vSwitch: the clusters whose nodes are on it
├── accounts/
│   └── <service>.sops.yaml         an outside account's credentials, such as hetzner-robot
├── ansible/                        run from here; ansible.cfg, requirements.yml (pinned collections)
│   ├── installimage/               post-install.sh; each server's installimage config is printed
│   │                               by `scripts/robot host installimage`
│   ├── inventory/
│   │   ├── topology.sh             the inventory: every host file, with its clusters
│   │   └── host_vars/              per host with something encrypted: the LUKS passphrase
│   ├── roles/                      base, resolvers, ssh, storage, libvirt, network, nftables, diagnostics,
│   │                               libvirt_exporter, smartctl_exporter, alloy; install
│   ├── playbooks/                  install.yml installs a server from rescue; host.yml sets up a
│   │                               host; storage.yml its drives only (--check: the plan);
│   │                               update.yml updates its packages; reboot.yml reboots it and
│   │                               unlocks its root
│   └── files/admins.pub            the admins' SSH keys for root
├── tofu/
│   ├── modules/topology/           reads and validates topology/
│   ├── modules/talos-config/       renders machine configs without touching a cluster
│   ├── modules/talos-vm/           VM, disks and config ISO on one libvirt host
│   ├── modules/talos-cluster/      applies the configs, bootstrap
│   ├── modules/cluster/            one cluster's Talos image, configs, bootstrap and the DNS records a root must create
│   ├── modules/cluster-host/       one cluster's factory ISO, way-out network and VMs on one host
│   └── clusters/<cluster>/         thin root: S3 backend, a libvirt provider per host, the cluster's name,
│                                   dns.tf (AWS Route 53 and its records), state.sops.yaml and backend.sops.yaml
├── talos/
│   ├── oidc.yaml                   the OpenID Connect provider every API server trusts, if any
│   ├── schemas/                    the JSON Schema of oidc.yaml (the oidc-schema check)
│   └── <cluster>/                  machine-config patches (all, per role, pool and node),
│                                   bootstrap.sops.yaml (the cluster's age key), secrets.sops.yaml,
│                                   kubernetes-ca.crt (public)
└── kubernetes/                     everything Flux applies (§3)
```

- **Hosts and clusters sit under `topology/`, not at the top level.** A top-level `clusters/` next to `kubernetes/clusters/` would use one name for two different things.
- Ansible and OpenTofu both read hosts and clusters. Ansible reads them through `ansible/inventory/topology.sh`. The topology module checks that a host's VMs fit: exclusive cores, memory and IPs. The `host-capacity` check also checks each storage pool's disks and that the host's disk layout can be built, and `scripts/host-capacity` shows how full each host is. The `requirement-data` check holds a cluster's `requirements.data` against its hosts' disk encryption.
- **A cluster file lists the hosts it may use** (`hosts`), and every VM's host is one of them. OpenTofu keeps a libvirt provider for each listed host, but creates per-host resources only where VMs run.
- **Each file's shape** is checked against a JSON Schema in `topology/schemas/`, with `jv`. The rules across fields and files stay in the topology module. [topology/README.md](../topology/README.md) explains every field and rule.

## 3. `kubernetes/`

```
kubernetes/
├── clusters/                           Flux entry points; hold no secrets (kubernetes/clusters/README.md)
│   ├── base/                           a Kustomize component: what every cluster shares
│   │   ├── kustomization.yaml          lists the files below and the helm-defaults; copies the
│   │   │                               cluster's name into the paths that hold CLUSTER
│   │   ├── infrastructure.yaml         Flux Kustomizations infra-controllers and infra-configs
│   │   ├── apps.yaml                   Flux Kustomization apps
│   │   ├── dns-vars.yaml               ConfigMap of the DNS settings every cluster shares (§3.4)
│   │   ├── object-storage-vars.yaml    ConfigMap: the S3 store's endpoint, region and the buckets of Mimir, Loki and Tempo
│   │   ├── oidc-vars.yaml              ConfigMap: the provider Grafana and Radar sign people in with
│   │   ├── alerting-vars.yaml          ConfigMap: the host of the dead man's switch
│   │   ├── ci-vars.yaml                ConfigMap: the GitHub organisation the CI runners serve
│   │   ├── flux-system/
│   │   │   ├── flux-instance.yaml      FluxInstance: Flux version, controllers, sync
│   │   │   └── flux-operator.yaml      ResourceSet that keeps the operator itself up to date
│   │   └── helm-defaults/              the HelmReleases' defaults, as patches on the layers
│   └── <cluster>/                      the same three files in every cluster
│       ├── kustomization.yaml          the two files below, and the base as a component
│       ├── cluster-vars.yaml           ConfigMap of facts about this cluster (§4.2), from scripts/render-cluster-vars
│       └── lb-pools.yaml               one input per public address block of the cluster, same script
├── infrastructure/
│   ├── controllers/
│   │   ├── base/                       one folder per controller: namespace, chart source, HelmRelease
│   │   │   ├── gateway-api-crds/       the Gateway API's standard CRDs, vendored
│   │   │   ├── cilium/
│   │   │   ├── cert-manager/
│   │   │   ├── envoy-gateway/          Envoy Gateway, with its own CRDs vendored
│   │   │   ├── external-dns/           records for the Gateway's routes in Route 53
│   │   │   ├── prometheus-operator-crds/
│   │   │   ├── kubelet-csr-approver/
│   │   │   ├── kube-state-metrics/
│   │   │   ├── metrics-server/
│   │   │   ├── alloy/                  Alloy on every node and one for rule sync; signals/ and write/ are components
│   │   │   ├── topolvm/                the chart and its defaults; no storage classes
│   │   │   └── <controller>/
│   │   └── <cluster>/
│   │       ├── kustomization.yaml      the controllers this cluster runs, and the Alloy signals and writer it opts into
│   │       ├── cilium/                 this cluster's Cilium values
│   │       ├── alloy/                  a cluster that writes to the ingest: its credential, alloy-ingest.sops.yaml
│   │       └── topolvm/                storage-classes.yaml and topolvm-nodes-patch.yaml,
│   │                                   rendered by scripts/render-storage (§3.3); the
│   │                                   default class and replica count are patches here
│   └── configs/
│       ├── base/                       one folder per config, such as issuers, the Gateway, IP pools
│       │   ├── security/               cluster-wide Cilium policies, applied by the bootstrap before Flux
│       │   ├── selfsigned-issuer/      the cert-manager ClusterIssuer `selfsigned`
│       │   ├── letsencrypt-dns01/      the ClusterIssuer `letsencrypt-dns01`: Let's Encrypt through DNS-01 in Route 53
│       │   ├── lb-ipam/                the load-balancer address pools and the policy that announces them
│       │   ├── gateway/                the GatewayClass, the Gateway `public`, and its policies
│       │   ├── platform-monitoring/    the alerts every cluster gets: Alloy, the cluster, Flux, pods, volumes
│       │   └── oidc-rbac/              role bindings for people who sign in through OpenID Connect
│       └── <cluster>/
│           ├── kustomization.yaml      the configs this cluster runs
│           └── platform-monitoring/    the base's alerts, changed or extended for this cluster
└── apps/
    ├── base/
    │   └── <app>/                      one folder per app: manifests or HelmRelease, alerts
    └── <cluster>/
        ├── kustomization.yaml          the apps this cluster runs
        └── <app>/                      this cluster's hostname, sizes and secrets for the app
                                        (ci: zot, buildkit and arc-runners, sized for its two nodes)
```

### 3.1 The layers

| Layer (Flux Kustomization) | Path | Depends on | Holds |
|---|---|---|---|
| `flux-system`, created by the FluxInstance | `kubernetes/clusters/<cluster>` | — | Flux itself, `cluster-vars`, the load-balancer pool inputs, the layer Kustomizations. No secrets, so it needs no decryption. |
| `infra-controllers` | `kubernetes/infrastructure/controllers/<cluster>` | — | CRDs, operators and controllers. `wait: true`, so CRDs and webhooks are up before the next layer starts. |
| `infra-configs` | `kubernetes/infrastructure/configs/<cluster>` | `infra-controllers` | Cluster-wide custom resources: issuers, the Gateway, the IP pool, platform alerts, RBAC. |
| `apps` | `kubernetes/apps/<cluster>` | `infra-configs` | Workloads, including observability, and the custom resources each app owns. `wait: false`: an app that is slow to become ready doesn't hold the layer back. |

All layers except `flux-system` set `prune: true`, `decryption` with the provider `sops` and the key in the Secret `sops-age`, and `postBuild.substituteFrom` the `cluster-vars` ConfigMap. The two infrastructure layers also substitute from `dns-vars` (§3.4), `infra-configs` from `object-storage-vars` and `apps` from every settings ConfigMap beside them. They are written once, in `kubernetes/clusters/base/`; each cluster's name fills in the path.

**What goes where:**
- **An operator and the things it manages are split.** The operator is a controller. Each instance it manages goes with whoever uses it.
  - For example, the CloudNativePG operator goes in `controllers`, and an app's Postgres `Cluster` goes with the app, in `apps/base/<app>/`.
- **A data service only one app uses is a part of that app:** its own folder under the app's, such as `apps/base/<app>/cache-valkey/`, not a base of its own.
- **Alerts live next to what they watch.** Dashboards live in `dashboards/`, outside the layers.
  - Platform ones go in `configs/base/platform-monitoring/`.
  - The hosts' alerts and `Watchdog` go in the observability cluster's overlay of it, `configs/observability/platform-monitoring/`.
  - An app's own alerts go with the app, in `apps/base/<app>/`.
- **Observability is an app.** That works only if the Prometheus Operator's CRDs come first: the controllers' charts create ServiceMonitors, and `configs` holds PrometheusRules.
  - So `prometheus-operator-crds` is a controller. It installs the CRDs only: no Prometheus or kube-prometheus-stack runs.

### 3.2 Installed before Flux

`scripts/cluster-bootstrap` installs Cilium, because nothing can schedule without a CNI. Flux then adopts it from `infra-controllers`.

The script reads Cilium's chart version and values from the Flux manifests (`controllers/base/cilium/` and `controllers/<cluster>/cilium/`), so the handover changes nothing. It installs the chart with `helm`, waits for the Cilium agents and for every node of the topology to be Ready, and records the DaemonSet's generation.

It then applies the cluster's security policies, before the Flux Operator. Under default deny, no pod reaches DNS or the API server without them, Flux included.
- **What:** `configs/<cluster>/security`, or `configs/base/security` for a cluster without its own. Never the whole `configs` overlay, whose other objects need CRDs that only `infra-controllers` installs.
- **How:** rendered with `kustomize build`, with only `cluster-vars` and the settings of `kubernetes/clusters/base/*-vars.yaml` substituted (`flux envsubst --strict`, as `infra-configs`' `postBuild` does), and server-side applied once Cilium's policy CRDs are established.
- **Under Flux's field manager,** `kustomize-controller`. Flux keeps other managers' fields when it adopts an object, so a field later removed from git would stay under the bootstrap's manager.
- **Once `infra-configs` exists, the bootstrap leaves the policies alone.** Flux adopts them like the FluxInstance, and a re-run from another checkout would overwrite what Flux applied.
- **`--force` applies them anyway:** the recovery for a running cluster that has lost DNS or the API server, where Flux can't fetch the fix. Run it from a checkout of what Flux follows.

Last comes Flux (§5). Each phase can be run alone (`--only cni|security|flux`) and re-run: a phase whose objects Flux already manages leaves them alone.

### 3.3 Storage

Pods get disks from TopoLVM: one logical volume per claim, in the LVM volume group that Talos creates on each VM's data disk (`LVMVolumeGroupConfig`, one per entry of the VM's `data_disks`, named after it).

- **`scripts/render-storage <cluster>`** reads the cluster's `data_disks` (`topology/clusters/<cluster>.yaml`) and the host volume group each one sits on (`topology/hosts/`). It writes two files in `controllers/<cluster>/topolvm/`:
  - `storage-classes.yaml`: one StorageClass per type of storage, named after it (`nvme-encrypted`, `ssd-raid1`), plus `scratch` when a data disk has `scratch: true`.
  - `topolvm-nodes-patch.yaml`: a patch of the HelmRelease with one lvmd per set of nodes that share the same data disk names, and the node plugin, each pinned to its nodes by name.
- **A data disk's name is its volume group, its device class and its virtio serial.** A name means one type of storage, and a type of storage has one name.
- **The cluster's folder adds what the script leaves out:** the default StorageClass and the controller's replica count, as patches, and a `kustomization.yaml` that lists the rendered files.
- **The `storage-classes` check** fails while the rendered files are out of date, or the `kustomization.yaml` doesn't list them. Run the script again after you change a cluster's VMs or a host's storage, and commit the result.

### 3.4 Ingress, DNS and certificates

A cluster that serves HTTPS runs Envoy Gateway (`controllers/base/envoy-gateway`, with its own CRDs vendored in `crds.yaml` and the Gateway API's standard ones from `gateway-api-crds`), external-dns, and in `infra-configs` the load-balancer pools, the Gateway and a Let's Encrypt issuer. Only `observability` has them.

- **The address:** `configs/base/lb-ipam` renders one `CiliumLoadBalancerIPPool` for each address block of the cluster's vSwitch (the `lb-pools` ResourceSet reads the inputs in `kubernetes/clusters/<cluster>/lb-pools.yaml`), and a `CiliumL2AnnouncementPolicy` makes the worker nodes answer ARP for them. A pool serves the Services labelled `autark8s.org/public-address`, which the `EnvoyProxy` puts on the proxies' Service. The `lb-pools` check follows that chain, from the topology to the rendered pools and the Service's label.
- **The Gateway:** `configs/base/gateway` holds the GatewayClass, the `EnvoyProxy`, the Gateway `public` with a plain-HTTP listener that redirects to HTTPS, and the policies that open the proxies to the world on their listener ports and to the controller and labelled backends. It has no hostnames or certificate of its own: an app brings its HTTPS listeners as a `ListenerSet` in its namespace, with its certificate and routes.
- **The records and the certificate:** external-dns writes the records of the Gateway's HTTPRoutes into the Route 53 zone, below `<cluster>.<DNS_DOMAIN>`, and cert-manager's ClusterIssuer `letsencrypt-dns01` proves the names through DNS-01 in the same zone. Each controller has an IAM user's keys in a Secret and may reach only the Route 53 API (and, for cert-manager, Let's Encrypt and the zone's name servers on port 53).
- **One place for the settings:** the domain, the zone's ID, the region and the ACME email are in `kubernetes/clusters/base/dns-vars.yaml`, which Flux substitutes into the two infrastructure layers as it does `cluster-vars`. The object store (`object-storage-vars.yaml`), the sign-in (`oidc-vars.yaml`) the dead man's switch (`alerting-vars.yaml`) and the GitHub organisation of the CI runners (`ci-vars.yaml`) are settings the same way: `scripts/cluster-bootstrap`, the `kustomize` check and the `substitution` check read every `kubernetes/clusters/base/*-vars.yaml`. Kustomize `replacements` could not do it here: the issuer is in `infra-configs` and external-dns and Alloy are in `infra-controllers`, two builds that cannot see each other's files. `cluster-vars` is generated from the topology, which holds no DNS domain. The `kustomize` check substitutes the ConfigMaps before it validates, because a field such as a FQDN rule's `matchName` has a pattern a `${...}` does not match.

## 4. Base and cluster overlays

### 4.1 How a cluster picks and customises

A cluster folder lists what it runs. Each entry either:
- points at the base directly, when the cluster changes nothing; or
- is a subfolder of its own that extends the base.

Every patch lives in the subfolder of the component it changes, never in the cluster folder's own `kustomization.yaml`, so a component's subfolder renders exactly what Flux applies for it. The cluster folder's `kustomization.yaml` lists resources, secrets and Kustomize components only. The one exception is `kubernetes/clusters/<cluster>/kustomization.yaml`, where a patch changes that cluster's Flux objects ([kubernetes/clusters/README.md](../kubernetes/clusters/README.md)). A Kustomize component never touches the security policies (`configs/base/security`).

```yaml
# kubernetes/infrastructure/controllers/ci/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../base/gateway-api-crds        # the base, unchanged
  - cilium                          # subfolder: this cluster's values
```

Apps nearly always get a subfolder, because their secrets and hostnames are per cluster. The base holds what every cluster shares, and the overlay adds this cluster's secrets, hostname and sizes:

```yaml
# kubernetes/apps/observability/<app>/kustomization.yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../base/<app>
  - secrets.sops.yaml               # encrypted to admins + the observability key
patches:
  - path: helmrelease-patch.yaml    # hostname, sizes, retention
```

```yaml
# kubernetes/clusters/base/apps.yaml, with CLUSTER replaced by the cluster's name
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata: {name: apps, namespace: flux-system}
spec:
  interval: 10m
  sourceRef: {kind: GitRepository, name: flux-system}
  path: ./kubernetes/apps/CLUSTER
  prune: true
  timeout: 45m
  wait: false
  dependsOn: [{name: infra-configs}]
  decryption: {provider: sops, secretRef: {name: sops-age}}
  postBuild:
    substituteFrom: [{kind: ConfigMap, name: cluster-vars}]
```

### 4.2 Which tool for which difference

| Kind of difference | Tool | Example |
|---|---|---|
| A fact about the cluster that many components share | `cluster-vars`, substituted by Flux | cluster name, domain, bucket names |
| A choice about one component | a Kustomize patch in the component's subfolder of the overlay | an app's sizes, Loki's retention |
| Config files or environment for an app | `configMapGenerator` in the base, with `behavior: merge` in the overlay | an app's settings file |
| An optional part that also changes other parts | a Kustomize **component** that the overlay opts into, never touching the security policies | Tempo, for a cluster that needs tracing: adds Tempo and patches Grafana's data sources and Alloy's pipeline |
| Many near-identical objects from a list | a Flux Operator **ResourceSet** | objects that differ only in name and size |

Optional parts are opted into rather than deleted from a base. Deleting with patches is brittle, and the base stays a true common core.

### 4.3 Gotchas

- **Generated ConfigMaps and HelmReleases.**
  - `configMapGenerator` appends a hash to the ConfigMap's name. Kustomize rewrites references to it in Deployments, but not in a HelmRelease's `valuesFrom`.
  - The fix is a `kustomizeconfig.yaml` with a `nameReference` for `spec/valuesFrom/name` on `HelmRelease`. Without it, the HelmRelease points at a name that doesn't exist.
- **Substitution eats `${…}`.**
  - Flux replaces `${var}` in everything a layer applies, and unknown variables become empty strings. Grafana's provisioning files use `${…}` themselves.
  - Mark such objects with the annotation `kustomize.toolkit.fluxcd.io/substitute: disabled`.
- **A component's ConfigMap merge runs after the overlay's own generators.**
  - So an overlay can't replace a file a component adds by merging in its own `configMapGenerator`: the component's file wins, and the build still passes.
  - Replace it from a second component, listed after the first. Components apply in list order.
- **One bad manifest holds up its whole layer.**
  - Flux validates a layer before applying it, so an invalid object in one app blocks updates to every app in that cluster.
  - If it starts to hurt, a ResourceSet can generate one Flux Kustomization per app from the same folders, without moving anything.

## 5. Installing Flux: the Flux Operator

ResourceSets come from the Flux Operator, so Flux is installed through it instead of `flux bootstrap`.

- **The `FluxInstance` declares:**
  - the Flux version;
  - the controllers: source, kustomize, helm and notification;
  - the sync: this repo, whose URL is in `kubernetes/clusters/base/flux-system/flux-instance.yaml`, path `kubernetes/clusters/<cluster>`, over SSH with a read-only deploy key. The Git host is GitHub: `scripts/deploy-key-init` and `scripts/known_hosts.github` assume it.
- **Bootstrap,** installed by `scripts/cluster-bootstrap`, after Cilium and the security policies (§3.2):
  - Install the operator's Helm chart, at the version the cluster folder's ResourceSet names, then apply the cluster's FluxInstance once. Both come from `kustomize build kubernetes/clusters/<cluster>`; the script names no URL or version of its own.
  - The namespace `flux-system` is created first, with the label `autark8s.org/api-server-access: "true"`: under default deny, that is the operator's only way to the API server until the FluxInstance installs Flux's own network policies.
  - Also create two secrets that never enter git in plain text: `flux-system`, with the deploy key and GitHub's host keys (`scripts/known_hosts.github`), and `sops-age`, with the cluster's age key. Both are decrypted from `talos/<cluster>/bootstrap.sops.yaml` into the cluster's folder on tmpfs, and applied from there.
  - From then on Flux manages itself from that folder. The operator upgrades itself through the ResourceSet in `kubernetes/clusters/base/flux-system/flux-operator.yaml`.
  - Every cluster works this way. The bootstrap applies the FluxInstance as committed, because Flux would undo any change it made.
- **Upgrades:** by hand, like any other version: Flux's version in the FluxInstance, and the operator's in the ResourceSet's input.

## 6. Secrets by path

`.sops.yaml` creation rules, explained in [secrets.md](secrets.md):

| Path | Recipients |
|---|---|
| `kubernetes/infrastructure/*/<cluster>/**`, `kubernetes/apps/<cluster>/**` | admins + that cluster's key |
| `talos/**`, `tofu/**`, `ansible/**`, `accounts/**` | admins only |
| `kubernetes/**/base/**`, `kubernetes/clusters/**` | none: no secrets allowed here |

- A base is shared by clusters with different keys, so it can't hold a secret any one cluster can decrypt.
- The `sops-placement` check in `scripts/check` fails if an encrypted file appears under a `base/` or `kubernetes/clusters/`.
- The private half of each cluster's age key is kept in `talos/<cluster>/`, encrypted to admins only, so the cluster can be rebuilt.
- **Under `kubernetes/`, only `data` and `stringData` are encrypted.** Flux can't decrypt a manifest whose `apiVersion`, `kind` or `metadata` is encrypted. Files elsewhere are encrypted whole.
- The `sops-encrypted` check fails if any value that SOPS should have encrypted is plain text, such as a key added with an editor instead of `sops`. This is why gitleaks can skip `*.sops.yaml`.

## 7. Adding things

- **A cluster `<name>`:**
  1. `topology/clusters/<name>.yaml`;
  2. `tofu/clusters/<name>/`, a copy of another root with the cluster's name and state key changed, and its `state.sops.yaml` from `scripts/tofu-state-init <name>` ([tofu/clusters/README.md](../tofu/clusters/README.md)); and `talos/<name>/`;
  3. `kubernetes/clusters/<name>/` (`scripts/render-cluster-vars <name>`, and a copy of another cluster's `kustomization.yaml`; [kubernetes/clusters/README.md](../kubernetes/clusters/README.md)), `kubernetes/infrastructure/controllers/<name>/` (with `scripts/render-storage <name>` when a VM has a data disk, §3.3), `kubernetes/infrastructure/configs/<name>/` and `kubernetes/apps/<name>/`;
  4. a new age key, and its rules in `.sops.yaml`.
- **A server:** `topology/hosts/<server>.yaml`, whose `storage` block gives its installimage config. The Ansible inventory is built from `topology/`.
- **An app:** `kubernetes/apps/base/<app>/`, then an entry (usually a subfolder) in each cluster that runs it.
- **A controller:** the same, under `kubernetes/infrastructure/controllers/`.
