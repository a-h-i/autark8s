# TopoLVM

Pods get their disk from the node they run on: [TopoLVM](https://github.com/topolvm/topolvm), a storage driver for Kubernetes built on LVM, carves one logical volume per claim out of a volume group on that node. This page says why, what that gives and what it costs. [storage-classes.md](storage-classes.md) covers the classes built on it.

## 1. Why local volumes, and what they cost

- **Much of what a cluster stores doesn't need the storage to keep it safe.**
  - **Data that is thrown away:** caches, build work space, queues that can be refilled.
  - **Data the app already replicates and backs up:** a Postgres cluster with replicas and backups to an object store, or the observability stack, whose lasting copy is in object storage and whose local disk holds only what hasn't been shipped yet.
- **For that data, a local volume is the cheap and quick answer.** An operator can offer volumes on the first day, from the drives the hosts already have, with no distributed storage system to design, run and recover.
- **Disk speed stays close to the drive's own.** Nothing sits between a pod and its drive but thin layers on one machine:
  - The node's data disk is a logical volume in the host's volume group, handed to the VM as a raw block device. There is no image file and no file system on the host in between.
  - The VM reaches it through virtio, with its own I/O thread, native asynchronous I/O and no caching on the host, so a write the pod was told is on disk is on the drive.
  - Discards pass through to the volume group. An encrypted one ends them there: its LUKS device is opened without `discard`.
  - No network is in the path. A replicated store pays a network round trip on every write.

**What it costs:**

- **A volume never moves.** It is on one node's disk, so its pod always runs on that node. A pod whose node is unavailable can't be started on another without first deleting its claim by hand, and copying the data over if it is needed.
- **A lost node is lost data.** Nothing copies a volume to another node. A drive failure under a mirror is survived on the host, below the cluster; the loss of the host isn't. This is why the data on it should be throwaway, or have a copy the app keeps.
- **No snapshots,** and so no clones or snapshot-based backups.
- **Free space is per node and per volume group, not one pool for the cluster.** A volume fits only where one volume group on one node has room for all of it. A cluster can have plenty free in total and still be unable to place a volume.

## 2. Why storage on dedicated servers is mixed

- **Servers differ.** Ones bought at different times, or at auction, come with what they have: NVMe, SATA SSD or HDD, one drive or several, small or large.
- **What you make of the drives differs too.** Whether drives are mirrored, and whether they are encrypted, is the operator's choice for each host, in its host file.
- **A cluster can span them.** Its nodes on different hosts can then have different storage, and so can two data disks of one node.
- **Such clusters have heterogeneous storage devices.** A cluster can still have one type throughout. The [storage classes](storage-classes.md) are built for both: one class per type, and `any-disk`, which works on every node.

## 3. From a drive to a claim

| Step                                 | What happens                                                                  | Set in                                             |
| ------------------------------------ | ----------------------------------------------------------------------------- | -------------------------------------------------- |
| A host's drives become volume groups | Mirrored or not, encrypted or not                                             | `topology/hosts/<host>.yaml`                       |
| A VM gets a data disk                | A slice of one of its host's volume groups, as a virtual disk                 | `data_disks` in `topology/clusters/<cluster>.yaml` |
| The node makes a volume group of it  | Talos turns the whole data disk into an LVM volume group named after it       | Talos's machine config, from the topology          |
| TopoLVM offers it                    | lvmd, on the node, serves the volume group as a device class of the same name | `topolvm-nodes-patch.yaml`, rendered               |
| A class points at it                 | A StorageClass names a device class, or none                                  | `storage-classes.yaml`, rendered                   |
| A pod claims a volume                | One logical volume in that volume group, formatted and mounted                | The app                                            |

- **A data disk's name is used three times:** it is the disk's serial in the VM, the volume group's name and the device class's name.
- **Encryption and mirroring happen on the host,** below the VM. The node sees a plain disk.

## 4. The choices

- **Thick volumes, no thin pools.** A volume's size is taken from the volume group when it is made, so a volume group can't be promised twice.
  - The cost: no snapshots, which TopoLVM offers only on thin pools.
- **One lvmd per group of nodes with the same data disks,** pinned to them by name. Each group gets a config that lists only what its nodes have. lvmd exits at start when a volume group it was told about is missing, and that node then offers no storage at all (checked for TopoLVM 0.43.0).
- **LVM runs with the node's own settings.** Talos's `/etc/lvm/lvm.conf` turns LVM's metadata backup and archive off, and LVM needs nothing writable in that folder. So lvmd sets no `LVM_SYSTEM_DIR`, although TopoLVM's documentation advises one for a read-only `/etc/lvm`: with `/tmp`, LVM misses Talos's file and archives to the node's 64 MiB `/tmp` at every volume made or removed, until it is full and no volume can be made ([research](../research/topolvm.md#lvms-system-directory-on-talos)).
- **`topolvm-node` writes only what is its node's.** The chart's RBAC lets the service account `topolvm-node` write every Node and every LogicalVolume, and RBAC can't name "its own". Two admission policies in `kubernetes/controllers/topolvm/own-node-policy.yaml` add that, by the node the API server reads from the pod's token.
  - On its own Node, TopoLVM writes a finalizer and the annotations with the free space. The policy also refuses it the Node's spec, which holds the taints, and its owner references, which can get it deleted.
  - Labels stay open, so a TopoLVM that writes one keeps working. The cost: the service account can set any label on its own Node.
  - TopoLVM's controller keeps its write on every Node and LogicalVolume: it makes and removes the volumes of all nodes, and cleans up after a deleted one.
  - The policies name the service account, so a changed `releaseName` or namespace must update `matchConditions` in the policies too, or they stop matching.
  - **Limits:** a node can still copy another volume's ID into its own `LogicalVolume` status, which can block growing or deleting that volume without granting data access. Reading `authentication.kubernetes.io/node-name` relies on pod-bound tokens (`ServiceAccountTokenPodNodeInfo`: default on in Kubernetes 1.30+, always on in 1.32+).
- **TopoLVM's own storage classes are off.** Every class comes from `autark8s cluster sync`.
- **A cluster runs TopoLVM exactly while a node has a data disk.** `autark8s cluster sync` lists it in the cluster's generated kustomization, `kubernetes/<cluster>/controllers/generated/`, and takes it out with the last disk.
  - Removing the last data disk from the topology says TopoLVM goes, so the command names the removal and makes it. When it can read the cluster, it lists the TopoLVM volumes still there, with a warning.
  - The data itself is lost with the disk: OpenTofu overwrites the disk's volume with zeros and deletes it in the same run ([how](../../tofu/modules/talos-vm/README.md#a-volume-is-overwritten-before-it-is-deleted)). The dry run lists each volume it would delete.

## 5. Facts

Checked for the pinned chart, 17.4.0, which ships TopoLVM 0.43.0.

- **A volume is made when its pod is scheduled,** not when it is claimed. The classes use `WaitForFirstConsumer`, so the pod's needs choose the node and the volume follows.
- **The scheduler knows each node's free space.** TopoLVM publishes the free bytes of every device class per node, and Kubernetes leaves out a node that can't fit the volume. A node without the device class counts as having none.
- **A class that names no device class takes each node's default.** lvmd answers such a request with the device class marked as its default. A node with no default has no space for that class.
  - lvmd accepts one default or none, never two.
- **10 GiB of every volume group stay free.** lvmd doesn't hand them out (`spare-gb`).
- **A volume can grow while its pod runs.** It can't shrink.
- **Volumes are formatted as XFS.**
- **Each volume group's size and free space are metrics,** which the capacity dashboard shows and the `VolumeFillingUp` alert covers per volume.
- **A class can't change once it exists.** Kubernetes forbids it ([storage-classes.md](storage-classes.md#1-the-rules)).
- **A new group of nodes can restart lvmd elsewhere.** The chart numbers its lvmd DaemonSets in list order, so a group that sorts before existing ones renumbers them and their pods are replaced. Volumes stay mounted; new volumes wait for the restart.

## 6. When a worker leaves

[The procedure](../../docs/procedures/remove-a-worker.md) has one order: the files, cordon, the lists and the decision, drain, the claims, `cluster sync`, the Node object, push.

- **Cordon, then list.** No new claim chooses a cordoned worker, so the lists stay true while the operator moves data.
- **Decide before the drain.** A pod with a volume on the worker can't move: a drain only leaves it waiting. Data to keep is moved while its app still runs.
- **Claims after the drain.** A claim goes at once while its pod waits for a node, and hangs while its pod runs.
- **The Node object before the push.** TopoLVM cleans up when that object is deleted, and [finds the claims by their StorageClass](../research/topolvm.md#a-node-that-is-deleted). A push first can take that class away, and with the cluster's last data disk the controller, without which the deletion would hang.
  - The cost: the VM is gone before the change is on `main`.
- **The page has lists of its own.** `cluster sync` names the disks it deletes, not the claims on them, and its warning about TopoLVM's volumes comes only in the sync that takes TopoLVM out of the files.

**Not shown by a run:**

- the cluster's last data disk leaving, which the order is meant to be safe for;
- a disruption budget that blocks the drain: when the worker holds two replicas of an app that may miss only one, the first would wait for its claim and the second never be evicted.
