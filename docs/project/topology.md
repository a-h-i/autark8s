# Topology

A project's `topology/` folder declares what each physical host offers (`hosts/`), which clusters and VMs run on those hosts (`clusters/`), and which clusters share a private layer-2 network (`vswitches/`). Project-wide settings live in [`autark8s.yaml`](settings.md).

- **How changes take effect:** edit the files under `topology/`, then run `autark8s check` to validate schema and capacity rules, `autark8s host configure <host>` for host-side bridges and storage, and `autark8s cluster sync <cluster>` to regenerate derived Kubernetes files (cluster settings, load-balancer pools, TopoLVM storage classes) and apply OpenTofu VM changes.
- **Every field is required** unless its table says optional.
- **The name of a host, a cluster or a vSwitch** is lower-case letters, digits and dashes, starting with a letter. A file's `name` must match its filename; a command refuses a file with another name, or with a `name` that is not its filename.
- **Folder-wide impact:** one file with an invalid or mismatched name stops commands that scan the folder even when they do not name it—for example `autark8s host configure` (building the inventory from every topology file), `autark8s cluster add` (scanning clusters and vSwitches), `autark8s host remove` (scanning clusters), and `autark8s cluster sync` (scanning other clusters and vSwitches).
- **Commands that do not refuse a bad name:** `autark8s host capacity` reads the files directly; `autark8s cluster signal list` (with no arguments) and `autark8s hetzner host list` print a `broken` row and exit `0`; `autark8s tofu clusters/<name>` does not check the topology name rule.
- **No in-place rename:** a cluster running under a refused name cannot be renamed in place (the name is in its folders, secrets, VMs and state), and `autark8s update` renames nothing. A host that runs VMs can't either: OpenTofu knows them by the host's name, so after a rename `autark8s cluster sync` would delete them and their volumes to make them anew.
- **Reserved names.** No host, cluster or vSwitch is named `all`, `ungrouped`, `localhost`, `host`, `hosts`, `cluster`, `clusters`, `vswitch` or `vswitches`: autark8s and Ansible use these words for every one of them, or for the workstation. A file that has one is refused like any other bad name. VMs may use these names.
- **More names no new cluster gets.** `autark8s cluster add` also refuses `autark8s`, the folder of the platform's files; and `true`, `false`, `null`, `yes`, `no`, `on`, `off`, `y` and `n`, which the platform's files can't hold.
- **Examples:** [examples/reference/topology/](../../examples/reference/topology/) shows four hosts, two vSwitches (one for `ci` alone), and three clusters (`observability`, `ci`, and `production`) using documentation IP addresses—replace them with your own.

## `hosts/<name>.yaml`: one per host

| Field                | Meaning                                                                                                                                                                                                                                                                                                                                                                                          |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `name`               | The host's name. VMs refer to it.                                                                                                                                                                                                                                                                                                                                                                |
| `provider_id`        | Optional. The host's ID at its provider. For `.hetzner` regions, if set, `provider_id` must be a positive decimal server number matching `address`; a malformed ID or conflicting match makes `hetzner host list` mark the host `broken` (exiting `0`) and makes `status`, `name`, `rescue`, `reset` and `vswitch sync` refuse it. `vswitch sync` requires `provider_id` on participating hosts. |
| `region`             | The host's region, such as `fsn1.hetzner`.                                                                                                                                                                                                                                                                                                                                                       |
| `address`            | The host's main IP.                                                                                                                                                                                                                                                                                                                                                                              |
| `libvirt_uri`        | How autark8s and OpenTofu reach libvirt. Use `qemu:///system` on a workstation or `qemu+ssh://…/system` on a remote host. No two hosts have the same one, compared as written.                                                                                                                                                                                                                   |
| `reserve_mib`        | Memory kept for the host itself, and for each VM's QEMU process beyond the guest's memory: about 1 to 2 GiB per VM, more for a larger one.                                                                                                                                                                                                                                                       |
| `preallocate_memory` | Optional, `true` when left out: whether VMs on this host take all their memory when they start. Turn it off on a workstation.                                                                                                                                                                                                                                                                    |
| `cpus.exclusive`     | Cores for pinned VMs. Each exclusive vCPU gets one core of its own.                                                                                                                                                                                                                                                                                                                              |
| `cpus.shared`        | Cores that shared VMs float over. Every VM's emulator and I/O threads also run here.                                                                                                                                                                                                                                                                                                             |
| `dns`                | Optional. The resolvers this host asks: `primary` and `secondary`, both IPv4 or IPv6 addresses. Without it, `dns.default.host` of [`autark8s.yaml`](settings.md) applies.                                                                                                                                                                                                                        |
| Pools                | Not written: derived from `storage`. `images` is a `dir` pool, a folder on the root (qcow2 disks, and the ISOs), and every host has it. Each `storage.volume_groups` key is a `logical` pool of its name (raw volumes).                                                                                                                                                                          |

To list a host's VMs from your workstation, run `virsh` on the host over SSH. Use the host's address for `<host>`.

```sh
ssh root@<host> virsh list --all
```

Leave `libvirt_uri` as written. Adding a `proxy` option to it makes the OpenTofu plan fail for clusters that run VMs on that host.

### `hardware`: what the host is made of

Required. These are facts read from the host; the rest of the file holds what you want from them.

| Field                     | Meaning                                                                                                                                                            |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `memory_mib`              | The host's memory, in MiB: what the VMs and `reserve_mib` share.                                                                                                   |
| `uplink.mac`              | Optional. The permanent MAC of the NIC that carries the default route. The NIC's name isn't recorded: it can differ between a rescue system and the installed one. |
| `uplink.prefix`           | Optional. The prefix length the NIC holds the host's `address` with, such as `26` or `32`. `host pull` leaves it out when the NIC doesn't hold that address.       |
| `uplink.gateway`          | Optional. The default route's IPv4 gateway. Nothing uses it or the prefix yet: `host install` still reads both from the server.                                    |
| `drives[]`                | Optional. Every drive, sorted by `id`.                                                                                                                             |
| `drives[].id`             | The drive's name under `/dev/disk/by-id`.                                                                                                                          |
| `drives[].capacity_gib`   | Its size in GiB, rounded down.                                                                                                                                     |
| `drives[].type`, `.model` | `nvme`, `ssd` or `hdd`, and the model the drive reports.                                                                                                           |

### `storage`: the disk layout

Optional. The host's storage pools derive from it.

| Field                                  | Meaning                                                                                                                                                                                                           |
| -------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `arrays.<name>`                        | Optional. A mirror of drives: `raid`, which is `1`, and `drives`, two or more of `hardware.drives` by their `id`. An array is used whole, with one volume group and no `size_gib`, unless it is the system array. |
| `system.on`, `.boot_gib`               | What the system sits on, as a volume group's `on` does: a drive's `id`, or an array's name. And the size of `/boot` on it. `/boot` is outside every volume group.                                                 |
| `system.root_gib`, `.encrypted`, `.fs` | The root: the size of the volume group `system` that holds it, on `system.on`, whether it is inside LUKS, and its file system, `xfs` or `ext4`.                                                                   |
| `volume_groups.<name>`                 | A volume group for VMs. No name may be `system` (the root's volume group) or `images` (the dir pool).                                                                                                             |
| `volume_groups.<name>.on`              | What the volume group sits on, exactly one of: an array's name, or a drive's `id`.                                                                                                                                |
| `volume_groups.<name>.size_gib`        | Optional. The slice of the drive it takes. Without it, the volume group takes the whole drive or array; on the system drive or the system array, the rest of it after `/boot`, the root and the slices.           |
| `volume_groups.<name>.encrypted`       | Whether the volume group is inside LUKS. Always said.                                                                                                                                                             |

**The system array** is the array `system.on` names. It is partitioned, not used whole:

- Every drive of it gets the same partitions, and each set is a mirror of its own: one for `/boot`, one for the root, one per volume group on it.
- A volume group on it follows the rules of one on a system drive: a `size_gib` slice, or, for one volume group at most, the rest.
- It needs no volume group of its own. Every other array still needs one.
- Its size is its smallest drive. The storage classes of its volume groups, and of the `images` pool, have its drive type and RAID level, such as `hdd-raid1-encrypted`.

## `clusters/<name>.yaml`: one per cluster

| Field                         | Meaning                                                                                                                                                                                                                            |
| ----------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `name`                        | The cluster's name.                                                                                                                                                                                                                |
| `id`                          | The cluster's number, 1 to 127, unique across clusters: Cilium's cluster ID. Its pods get `10.(128+id).0.0/16`, which is why it stops at 127, and its node network comes from it too, below. Never change it on a running cluster. |
| `requirements`                | What the cluster needs from what runs it, one class per dimension.                                                                                                                                                                 |
| `requirements.data`           | `customer` or `internal`: whose data the cluster holds.                                                                                                                                                                            |
| `talos_version`               | Talos version, such as `v1.15.0`. Its first two parts (`v1.15`) are the config contract.                                                                                                                                           |
| `kubernetes_version`          | Kubernetes version, pinned to a patch; [upgrading Kubernetes](../procedures/upgrade-kubernetes.md) changes a running cluster's.                                                                                                    |
| `extensions`                  | Official Talos extensions for the Image Factory schematic.                                                                                                                                                                         |
| `api_hostname`                | DNS name of the Kubernetes and Talos APIs: below `<cluster>.<dns.infra.zone>`, as `k8s.ci.infra.example.com`; `cluster sync` refuses another.                                                                                      |
| `hosts`                       | Every host the cluster may run VMs on. Keep a host listed until its last VM has moved off. One that is gone for good leaves with [`autark8s host remove`](../runbooks/remove-a-host-that-is-gone-for-good.md).                     |
| `dns.resolvers`               | Optional. The resolvers of every node: `primary` and `secondary`, both IPv4 or IPv6 addresses. Without it, `dns.default.cluster` of [`autark8s.yaml`](settings.md) applies.                                                        |
| `dns.app_zones`               | Optional. The app zones of `dns.zones` in `autark8s.yaml` the cluster writes to: [DNS](dns.md).                                                                                                                                    |
| `dns.writers`                 | Optional. The writer identity, by provider, that `cluster sync` grants the cluster's zones to: [DNS](dns.md).                                                                                                                      |
| `telemetry.signals`           | Optional. What the cluster sends to the ingest, [described below](#telemetrysignals-what-a-cluster-sends).                                                                                                                         |
| `telemetry.retention`         | Optional. How long the cluster's signals are kept, [described below](#telemetryretention-how-long-a-clusters-signals-are-kept).                                                                                                    |
| `certificates.issuers`        | Optional. Which `ClusterIssuer`s the cluster runs, [described below](#certificatesissuers-which-issuers-a-cluster-runs).                                                                                                           |
| `certificates.default_issuer` | Optional. The `ClusterIssuer` for apps that use `${CLUSTER_ISSUER}`; defaults to the sole entry of `certificates.issuers`, [described below](#certificatesissuers-which-issuers-a-cluster-runs).                                   |
| `etcd.backups`                | Optional. A schedule of etcd snapshots and the bucket they go to, [described below](#etcdbackups-etcd-snapshots-on-a-schedule).                                                                                                    |
| `max_pods`                    | Optional. The kubelet's `maxPods` for every node; a pool's `max_pods` overrides it. Without either, the kubelet's default (110) applies.                                                                                           |
| `node_pools.<pool>`           | One entry per node pool, described below.                                                                                                                                                                                          |

### `telemetry.signals`: what a cluster sends

A list of the signals the cluster's Alloy sends to the project's [ingest](settings.md#observabilityingest):

```yaml
telemetry:
  signals: [metrics, logs, audit, traces]
```

| Signal    | What it sends                                                 |
| --------- | ------------------------------------------------------------- |
| `metrics` | The metrics of the nodes, the platform and your apps          |
| `logs`    | The logs of every pod                                         |
| `audit`   | The Kubernetes audit log                                      |
| `traces`  | The OpenTelemetry traces your apps send to their node's Alloy |

Change it by command, which shows the change of the list, asks, and writes this file alone:

```sh
autark8s cluster signal add <cluster> traces
autark8s cluster signal remove <cluster> audit
```

Then write the cluster's files that follow, and commit and push them together with the topology file:

```sh
autark8s cluster sync <cluster> --files-only
```

See what each cluster's list states, or why a cluster sends nothing:

```sh
autark8s cluster signal list
```

- **Until the sync** the cluster sends what it sent before, also when you push the topology file alone. `autark8s check` fails then and names the sync. `cluster signal list` shows what is stated already.
- **`autark8s cluster add`** writes `[metrics, logs, audit]`.
- **Without the key** a cluster sends nothing and runs no Alloy. In a project with an ingest, `autark8s cluster sync` and `autark8s observability set` name such a cluster.
- **`signals: []`** does the same, and says that you mean it: no command names the cluster as one that states none. It is what is left when you remove the last signal.
- **In a project with no ingest** the list changes nothing.
- **An edit by hand** is the same: run the sync after it.
- **The command writes the topology file anew:** its settings stay as they are, and its comments and layout may change.

### `telemetry.retention`: how long a cluster's signals are kept

The periods of the cluster that differ from the project's, for any of the four signals:

```yaml
telemetry:
  signals: [metrics, logs, audit, traces]
  retention: { logs: 14d, traces: 3d }
```

- **A signal without a period** has that of [`observability.retention.clusters`](settings.md#observabilityretention) in `autark8s.yaml`, or else the platform's. That section says what a period may be, and how a change reaches the stores.
- **`autark8s observability retention set <cluster> logs=14d`** states a period, and `unset <cluster> logs` takes it out. Each writes the topology file anew: its comments and layout may change.
- **It does not depend on `signals`:** the period holds for what is stored, also once the cluster stops sending. `telemetry` may hold `retention` alone.

### `certificates.issuers`: which issuers a cluster runs

A list of the `ClusterIssuer`s rendered in `kubernetes/<cluster>/configs/generated/clusterissuers.yaml`:

```yaml
certificates:
  issuers: [letsencrypt-dns01, selfsigned]
  default_issuer: letsencrypt-dns01
```

- Each entry is either `selfsigned` (predefined, requiring no DNS writer credentials or `adi-bridge`) or an issuer key declared under [`certificates.issuers`](settings.md#certificatesissuers) in `autark8s.yaml`.

Change it by command, which shows the change, asks, and writes this file alone:

```sh
autark8s cluster issuer add <cluster> selfsigned
autark8s cluster issuer default <cluster> selfsigned
autark8s cluster issuer remove <cluster> letsencrypt-dns01
```

Then write the cluster's files that follow, and commit and push them together with the topology file:

```sh
autark8s cluster sync <cluster> --files-only
```

See what each cluster lists, its default, and why an issuer waits:

```sh
autark8s cluster issuer list
```

- **Until the sync** the cluster runs the issuers it ran before, also when you push the topology file alone.
- **The default stays until you change it:** `add` states the only issuer as `default_issuer` when another joins it. `remove` takes `default_issuer` out with the issuer it names, and refuses while several others are left: choose another with `default` first.
- **To move a cluster to another issuer,** add the new one and remove the old one, then sync once. Beside further issuers, choose the new one with `default` before you remove the old one.
- **`selfsigned` as the default of the cluster that receives the telemetry:** hosts and clusters that don't trust its certificate deliver nothing. The command and the sync warn when it becomes the default. You can patch that certificate to another issuer, `observability-tls` in `kubernetes/apps/lgtm`.
- **An edit by hand** is the same: run the sync after it. The commands write the topology file anew: its settings stay as they are, and its comments and layout may change.
- **`autark8s cluster add`** writes the sorted ACME issuer names declared in `autark8s.yaml`, and omits `certificates` when `autark8s.yaml` declares none.
- **Without `certificates`, or with `issuers: []`,** the cluster renders zero `ClusterIssuer`s (while keeping `external-dns` if it has a DNS writer file, and keeping `controllers/cert-manager` for namespace-scoped `Issuer`s).
- **Selected ACME issuers** wait without failing until the cluster has at least one DNS writer file (`controllers/dns-<provider>.sops.yaml`). `selfsigned` renders immediately.
- **Order does not matter:** `cluster sync` sorts `ClusterIssuer` manifests by `metadata.name`. Duplicate entries, non-DNS-1123 names, and unknown issuer names are refused by `autark8s check` and `autark8s cluster sync`.
- **Forgejo, LGTM and Radar** use the sole listed issuer automatically. To choose among several, run `autark8s cluster issuer default <cluster> <issuer>`, which sets `certificates.default_issuer`, a lower-case DNS-1123 label (1–63 characters). An explicit choice takes precedence even with one listed issuer.
- To use a `ClusterIssuer` you manage yourself, make it the default with `autark8s cluster issuer default <cluster> <name>` and include its manifest in the cluster's Kustomize build. Keep `issuers: []` if you generate none.
- `autark8s check` names a certificate that asks for an issuer the cluster does not run. A cluster needs no default until a certificate uses `${CLUSTER_ISSUER}`. You can still patch one certificate's `spec.issuerRef.name` to another available issuer.

### `etcd.backups`: etcd snapshots on a schedule

While it is there, a job in the cluster takes an etcd snapshot, encrypts it and uploads it. [The procedure](../procedures/schedule-etcd-snapshots.md) turns it on and off, with the bucket's key.

```yaml
etcd:
  backups:
    schedule: "17 2 * * *"
    s3:
      bucket: production-etcd-snapshots
      endpoint: https://s3.region-1.example.com
      region: region-1
```

| Field        | Meaning                                                                                                                  |
| ------------ | ------------------------------------------------------------------------------------------------------------------------ |
| `schedule`   | When, in the five fields of cron, in UTC. A short form such as `@daily` is refused.                                      |
| `s3`         | The store: `bucket`, `endpoint`, an `https` URL, and `region`.                                                           |
| `recipients` | Optional. The age keys that open a snapshot, all classic or all post-quantum. Without it, those of the project's admins. |

### The node network

A cluster file has no network settings: they come from the cluster's `id`, its `hosts` and the vSwitch file that lists it.

| Setting         | Value                                                                                                                                                                                                                     |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Node network    | `10.32.<id>.0/24`. Every VM's address is in it, from its `ip_last_octet`.                                                                                                                                                 |
| Way-out network | `10.33.<id>.0/24`, on the bridge `br-out-<id>` on each host. The host is `.1` and a VM is `.<ip_last_octet>`. Each VM's second NIC is on it and carries the default route; its MAC is `52:54:00:21:<id hex>:<octet hex>`. |
| Nameservers     | The cluster's `dns.resolvers`, else `dns.default.cluster` of `autark8s.yaml`, else Quad9's `9.9.9.9` and `149.112.112.112`. Every node of the cluster has the same two.                                                   |
| Node bridge     | `br-vlan<vlan>` for a cluster on a vSwitch, from the vSwitch file's `vlan`. Otherwise `br-local-<id>`, which doesn't reach across hosts, so such a cluster has its VMs on one host.                                       |
| MTU             | 1400, in every cluster.                                                                                                                                                                                                   |

### `node_pools.<pool>`

A pool holds what its nodes share. Each node also gets three labels: `autark8s.org/pool`, the pool's name; `topology.kubernetes.io/zone`, its host's name; and `topology.kubernetes.io/region`, its host's region ([labelling convention](../../design/labelling-convention.md)).

| Field             | Meaning                                                                                                                                                                         |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `role`            | `controlplane` or `worker`, for every node in the pool.                                                                                                                         |
| `labels`          | Optional. Kubernetes labels for every node in the pool.                                                                                                                         |
| `taints`          | Optional. A list of `{key, value, effect}`, where `effect` is `NoSchedule`, `PreferNoSchedule` or `NoExecute`.                                                                  |
| `max_pods`        | Optional. Overrides the cluster's `max_pods` for this pool.                                                                                                                     |
| `user_namespaces` | Optional, `true` or `false` (`true` is for worker pools only). `true` prepares its nodes for pods that run in a user namespace, as the CI runners do (below).                   |
| `nodes.<name>`    | One entry per VM, described below. The topology-schema check and generated inventory reject repeated VM names across pools in one cluster. Different clusters can reuse a name. |

**How many control planes:** run three, each on its own host, for a cluster whose API must survive the loss of a host. A move, or a lost member, then never costs etcd its quorum: a lost member is replaced, with no restore. With one, losing it stops the cluster's API, and its state is only as good as the last snapshot ([a control plane has failed](../troubleshooting/control-plane-failed.md)). Two is worse than one: losing either stops etcd.

A change to `taints` does not reach a node that is already running: Kubernetes lets a node set its taints only when it registers. After the apply, set the new taint on each node with `kubectl taint node <node> <key>=<value>:<effect>` and remove the old one with `kubectl taint node <node> <old key>-`. A node that is rebuilt registers with the new taints.

**`user_namespaces`:** in a pod with a user namespace, root is an ordinary user on the node. Talos allows none by default. The platform's [CI runners and BuildKit](../capabilities/ci-runners.md#user-namespaces) run in one, so a CI cluster sets the field on the pool of its runners:

```yaml
node_pools:
  runners:
    role: worker
    taints: [{ key: autark8s.org/pool, value: runners, effect: NoSchedule }]
    user_namespaces: true
    nodes:
      ci-runners:
        # ...
```

- **The pool's nodes** get the containerd handler of the RuntimeClass `user-namespaces`, which the runner pods use.
- **Every worker of the cluster** gets the kernel setting `user.max_user_namespaces`, which is all that BuildKit needs, on any of them.
- **Control planes** get neither, and `autark8s check` refuses `true` on their pool.
- **A change** reaches the running nodes at the next `autark8s cluster sync <cluster>`, with no reboot.

### `node_pools.<pool>.nodes.<name>`

| Field               | Meaning                                                                                                                                                                                                                                                                  |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `host`              | Which host it runs on: one of `hosts`.                                                                                                                                                                                                                                   |
| `vcpu`              | Number of vCPUs.                                                                                                                                                                                                                                                         |
| `cpu_pool`          | `exclusive`: pinned to the host's next free exclusive cores, in VM-name order. `shared`: floats over the shared cores.                                                                                                                                                   |
| `cpu_shares`        | CPU weight against other VMs on the shared cores.                                                                                                                                                                                                                        |
| `memory_mib`        | Memory, in MiB.                                                                                                                                                                                                                                                          |
| `storage_pool`      | Pool for the system disk, and the default for data disks. Keep a control plane on a pool that no heavy writer shares: [a host's drives are saturated](../troubleshooting/host-drives-slow.md).                                                                           |
| `system_disk_gib`   | System disk size, in GiB.                                                                                                                                                                                                                                                |
| `data_disks.<name>` | Optional. `gib` and an optional `storage_pool`. A node may have several, on different types of storage. The name is the disk's virtio serial, and the name of its LVM volume group and TopoLVM device class, so it matches `^[a-z][a-z0-9-]*$` and isn't `system`.       |
| `ip_last_octet`     | The last number of the VM's address, 10 to 254, unique in the cluster: its address is `10.32.<id>.<ip_last_octet>`. Its MAC is `52:54:00` plus the address's last three numbers in hex, such as `52:54:00:20:02:0a` for `10.32.2.10`. Never change it on a running node. |

**`data_disks`:** 10 GiB of each disk stay free, so a disk of `gib: 16` holds volumes of 6 GiB in all, a little less after LVM's own bookkeeping. `autark8s check` doesn't compare a disk with the volumes your apps ask for. When a disk is too small, the pod and its claim stay `Pending`, and the pod's events say `did not have enough free storage`. Flux can report the `apps` layer as Ready all the same.

## `vswitches/<name>.yaml`: one per vSwitch

A vSwitch is a provider's private layer-2 network between servers, reached on a VLAN of each server's uplink. Hetzner calls it a vSwitch. See the [Hetzner vSwitch guide](../procedures/hetzner-vswitch.md) for binding, membership and routing table changes.

| Field                       | Meaning                                                                                                                                                                                                   |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `name`                      | The vSwitch's name.                                                                                                                                                                                       |
| `provider_id`               | Optional. The provider's ID for the vSwitch.                                                                                                                                                              |
| `vlan`                      | Optional. Its VLAN ID, 4000 to 4091.                                                                                                                                                                      |
| `subnets`                   | Optional. The subnets the provider routes to it, each `{ip, mask, gateway}`. Keep their order.                                                                                                            |
| `clusters.<name>`           | A cluster on it: every node of that cluster is on this vSwitch. `clusters` may be empty. A cluster in no vSwitch file keeps a bridge on its host.                                                         |
| `clusters.<name>.addresses` | The public addresses the cluster may hand out, each a block `{ip, prefix}` inside one of `subnets`: `prefix: 32` is one address. It may be empty: the cluster is on the vSwitch without a public address. |

## Rules the module checks

Each broken rule fails the plan, with a message naming the VM, host or cluster at fault:

- no other cluster has the same `id`;
- the cluster is in at most one vSwitch file, and that vSwitch has a `vlan`;
- no two vSwitch files have the same `vlan`: their clusters would share one host bridge;
- every VM's host is in `hosts`, and every host in `hosts` has a file in `hosts/`;
- `hosts` lists at most 9 hosts, none twice;
- a cluster in no vSwitch file has its VMs on one host: `br-local-<id>` doesn't reach across hosts;
- the cluster has at least one control-plane VM;
- on each host, the VMs' memory plus `reserve_mib` fits in `hardware.memory_mib`;
- on each host, exclusive vCPUs don't outnumber exclusive cores, and exclusive and shared cores don't overlap;
- no two VMs share an `ip_last_octet`;
- every storage pool a VM uses is one its host offers;
- data disk names are valid serials, and none is `system`;
- the vSwitch file's address blocks (a block is a real IPv4 address and prefix):
  - A1 a block is a real IPv4 block, A2 aligned to its prefix, A3 inside one of the vSwitch's IPv4 subnets;
  - A4 it holds none of its subnet's network, gateway or broadcast address;
  - A5 no two blocks in the file overlap, whichever cluster they belong to;
  - A6 a cluster's blocks hold at most 31 addresses in all (Hetzner allows 32 IPs per MAC, and the node's own address uses one);
  - A7 every IPv4 subnet has a mask of 24 to 30, is aligned to it, and holds its gateway, which is neither its network nor its broadcast address;
  - A8 the vSwitch has at most 43 IPv4 subnets, so the Talos routing table `210 + index` stays within 1 to 252. `index` is the subnet's position among the file's IPv4 subnets, so keep their order and add a new subnet at the end. Removing one that isn't last renumbers every later subnet, and their clusters' nodes need a new config applied;
  - A9 Hetzner's per-port limit: a host's vSwitch port carries at most 32 MACs (the uplink, the bridge and one per VM of the file's clusters). The way-out NICs are not on the vSwitch.

The rules count one cluster at a time: the module doesn't check what clusters sharing a host take together. The `host-capacity` check counts the VMs of every cluster for memory and storage pools, and `topology-schema` refuses [exclusive VMs of two clusters on one host](#rules-on-where-the-vms-are).

## Rules the checks enforce

The `autark8s` command holds rules A1 to A8 too. `vswitch add`, `vswitch address add`, `cluster sync` and `hetzner vswitch sync` refuse a breach before they write. `vswitch address remove` and `vswitch cluster remove` do not judge what they take out, so they repair a file. A vSwitch needs no subnet.

Three checks in `autark8s check` read these files without OpenTofu, and name the file at fault:

- **`topology-schema`:** validates `hosts/*.yaml`, `clusters/*.yaml`, `vswitches/*.yaml` and `autark8s.yaml` against their JSON Schemas, refuses a file with more than one YAML document, checks that each file's `name` matches its filename, rejects repeated VM names across pools in one cluster, two VMs of a cluster with one `ip_last_octet`, and breaches of rules A1 to A8 in a vSwitch file. Between the files it rejects an `id` that two clusters have, a host in `hosts` with no host file, a VM on a host its cluster does not list, a cluster on two vSwitches, a `vlan` that two vSwitches have, two hosts with one `address`, and the faults in [where the VMs are](#rules-on-where-the-vms-are). A file that fails schema validation, YAML parsing, plain-tag checks, the single-document check, the filename check, repeated VM names, retention rules, or etcd backup rules is not compared with the others, except that a broken host file still counts as present by filename; a cluster failing repeated `ip_last_octet` and a vSwitch failing address rules A1 to A8 are still compared across files (though any vSwitch fault skips the multi-host cluster no-vSwitch check).
  - The host commands that run a playbook refuse a repeated `address` when they act on a host that has it, and a repeated `ip_last_octet` when they act on a host of that cluster. `host configure` also refuses a repeated `address` of an API peer of a host it acts on: another host with a control plane of a cluster that has one on the named host. `host unlock`, `pull` and `prove mirror` refuse the named host's repeated `address` before they connect. A repeat elsewhere gives one warning line.
  - Commands that use one of these files refuse a fault in what they use, and a wrong name always; the exceptions are at the top of this page. When a file's name is wrong, `autark8s check` reports that first and then the file's other faults; other commands report the name alone.
- **`host-capacity`:**
  - on each host, the VMs' memory plus `reserve_mib` fits in `hardware.memory_mib`, and the VMs' disks fit in each pool whose size the `storage` block gives: a volume group's, or `images`;
  - the `storage` block describes a layout that can be built: every drive and array it names is in `hardware.drives`, none is used twice, every array carries a volume group (the system array needs none), and `/boot`, the root and the slices fit on their drive, or on the smallest drive of the system array.
  - `autark8s host capacity` prints the same figures for every host, with the share of each taken.
- **`requirement-data`:** a host with an encrypted volume group has an encrypted system, which holds the volume groups' keyfiles; and every host of a cluster with `requirements.data: customer` has a `storage` block, an encrypted system and no volume group with `encrypted: false`. The whole host is judged, because customer data lands where nobody picks a volume: pod logs and etcd on the nodes' system disks, and the VMs' Talos config ISOs on the host's root.

### Rules on where the VMs are

`topology-schema` refuses each of these faults. A command that uses the faulty part refuses it before it changes anything, and another command gives the one warning line.

| Fault                                                          | `cluster sync` and `cluster add` refuse it when | A host command that runs a playbook refuses it when it acts on |
| -------------------------------------------------------------- | ----------------------------------------------- | -------------------------------------------------------------- |
| A cluster's exclusive vCPUs outnumber a host's exclusive cores | it is this cluster                              | that host                                                      |
| A host's core is exclusive and shared                          | this cluster has a VM there                     | that host                                                      |
| A VM's disk is in a storage pool its host does not have        | it is this cluster's VM                         | that host                                                      |
| A cluster has VMs on two hosts and is on no vSwitch            | it is this cluster                              | one of those hosts                                             |
| Two hosts have one `libvirt_uri`                               | this cluster has VMs and lists one of them      | one of them                                                    |
| Two clusters have exclusive VMs on one host                    | this cluster is one of them                     | that host                                                      |

The commands that only edit a cluster, such as `cluster signal add`, `cluster issuer add` and `observability set`, give the warning line. `host unlock`, `pull` and `prove mirror` run no playbook, so `pull` can still repair a host file.
