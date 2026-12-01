# Storage classes

The storage classes a cluster offers its pods. This page describes the ones backed by TopoLVM, which the repo generates, and the convention they follow. A class from any other storage driver should follow the same convention: a name that says what the class promises, and the labels that say it again for tools.

[topolvm.md](topolvm.md) says why volumes are local here, and what that costs.

## 1. The rules

| Rule | Enforced by |
|---|---|
| A cluster's classes match its topology | The `storage-classes` check, which fails while the files `scripts/render-storage <cluster>` writes are missing or out of date |
| In a cluster, a data disk's name means one type of storage, and a type has one name | `scripts/render-storage`, which refuses and names the disks |
| A volume group sits on drives of one type | `scripts/render-storage` |

A reminder: Kubernetes doesn't let a StorageClass's parameters, reclaim policy or binding mode change once the class exists. Flux can't apply such a change to a running cluster: its sync fails until the class is deleted, and Flux then creates it anew. Volumes made from the old class are untouched. Settle a class before the cluster's first sync where you can.

## 2. A class per type

- **One class for each type of storage the cluster has,** named after what it promises: the drive type, the RAID level and encryption. `nvme-encrypted` is a single encrypted NVMe drive; `hdd-raid1-encrypted` is an encrypted mirror of HDDs.
- **Labelled by the same three:** drive type, RAID level and encryption ([labels](../labelling-convention.md#our-keys)).
- **A claim for it gets exactly that.** A workload that needs fast disk, or a mirror under its data, names the class that says so.
  - The cost: its pod can run only on nodes that have that type. On a cluster with one NVMe node, an `nvme-encrypted` claim pins the workload to it.
- **Why the name is the promise.** A claim then says what it needs in words anyone can read, and a class can't quietly mean something else on another cluster.
- **A class from another storage driver** is written by hand, beside the driver, and follows the same naming and labels where they apply. A property the three labels don't cover, such as replication across servers, goes in the name.

## 3. `any-disk`

- **One class that names no type.** A claim for it gets a volume on the best data disk of whichever node its pod lands on.
- **Why it exists:** a cluster's nodes often have different drives ([topolvm.md](topolvm.md#2-why-storage-on-dedicated-servers-is-mixed)), and a workload that doesn't care which should run on any of them.
- **Every cluster with a data disk has it.** Nothing in the topology asks for it.
- **The best disk is the first by drive type:** NVMe, then SSD, then HDD. Among disks of one type, the first by name.
  - **Why a fixed order, and not a mark in the topology:** it needs nothing from the operator, and the fastest disk is the right default for a workload that states no need. A workload that wants bulk storage on the slow disk names that type's class.
  - **Why not the order of the file:** which disk backs new volumes is a core fact of a running cluster. Reordering or reformatting a file must not change it.
- **It carries the same three labels.** Each holds the value the nodes' best disks share, or `mixed` when they differ.
- **What it gives up:** any promise about the drive type, the RAID level or encryption. Two replicas of one workload can sit on different kinds of disk.
- **What it doesn't change:** a volume, once made, stays on its node like any other ([topolvm.md](topolvm.md#1-why-local-volumes-and-what-they-cost)). The class widens where a new volume may land.

## 4. The cluster's default class

- **The script marks no class as the default.** Which one is the operator's choice, and nothing requires one.
- **To make a class the default,** add a patch in `kubernetes/infrastructure/controllers/<cluster>/topolvm/`, listed in that folder's `kustomization.yaml`:

  ```yaml
  apiVersion: storage.k8s.io/v1
  kind: StorageClass
  metadata:
    name: <class>
    annotations:
      storageclass.kubernetes.io/is-default-class: "true"
  ```

- **A claim that names no class** takes the default. Without one it stays pending.

## 5. Retention

- **Every class is generated with the reclaim policy `Delete`:** deleting a claim deletes its volume and the data on it.
- **A cluster changes it per class** with a patch in the same folder, setting `reclaimPolicy: Retain`. On a cluster that already runs, see the reminder in [§1](#1-the-rules).
- **A volume keeps the policy of its class at the time it was made.**

## 6. Samples

What the example clusters have. Yours follow from your topology.

| Cluster | Its workers' data disks | Classes | Default |
|---|---|---|---|
| `ci` | NVMe on one server | `nvme-encrypted`, `any-disk` | `nvme-encrypted` |
| `observability` | NVMe on two servers | `nvme-encrypted`, `any-disk` | `nvme-encrypted` |
| `example-forgejo` | An SSD on one server, an NVMe on the other | `nvme-encrypted`, `ssd-encrypted`, `any-disk` | `any-disk` |

- **`example-forgejo` shows the mixed case.** Its data disks are named `ssd` and `nvme`, since a name means one type. Forgejo's repositories and its database claim `any-disk`, so they run on either worker.
