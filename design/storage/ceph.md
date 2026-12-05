# Ceph, for storage that outlives a host

A suggested shape for replicated storage, for a cluster that needs it, built on [Ceph](https://ceph.io/), an open-source storage system that keeps data in several copies across servers. The repo ships none of it: every volume here is local ([topolvm.md](topolvm.md)). Read this as a starting point, not as something tested.

## 1. When a cluster needs it

Most stateful workloads don't. A data store that replicates itself runs better on local volumes: every write stays on a local disk with no network hop, a failover moves the role to a replica and no volume has to follow, and replicated storage beneath it would copy data that is already copied. Three database replicas on three-copy storage are nine copies of the data.

- **Storage that keeps data available and loses almost none of it is expensive,** whoever runs it. The less data you may lose and the sooner you must be back, the more servers, copies, network and people it takes.
- **So our advice is to meet those targets in the application first.** A data store knows what its data means, and can protect it for less than storage that copies every block. It can also lean on a cloud provider's object storage, which is cheap because of its scale.
  - An example: Postgres with replicas on other hosts, its write-ahead log archived continuously to S3 and base backups shipped there. A lost host costs a failover, and a lost site costs a restore to any point in time.
- **Replicated storage is for what is left** once that is done.
- **Fine on local volumes:** Postgres through CloudNativePG, a message broker with quorum queues, anything whose lasting copy is in object storage.
  - What that needs: each replica on a different host, so the cluster spans at least three, and backups to an object store.
- **Needs replicated storage:** a workload that
  - holds state it can't replicate itself;
  - needs a volume several pods mount at once (`ReadWriteMany`);
  - or needs its volume to follow it to another host.

## 2. The suggested shape

- **Ceph on servers of its own,** outside the hosts that run the clusters' VMs.
- **Each Kubernetes cluster is a client.** It runs Rook in external mode, with Ceph's CSI driver, and holds nothing of Ceph itself.
- **A pool and a client key per cluster.** The key is limited to that pool, so one cluster can't read another's volumes.
- **Block volumes first** (RBD, `ReadWriteOnce`): an app asks for one with one line, the class's name. The shared file system (CephFS, `ReadWriteMany`) is added to the same Ceph cluster when a workload needs it.
- **Object storage from the same cluster** (RGW, an S3-compatible API), for uploads, build artifacts and backups: an object store of your own for the apps that need one.
- **A second site,** where one is wanted: RBD mirroring, asynchronous and based on snapshots, to a Ceph cluster in another location. A local write never waits for the far copy.
- **All Ceph traffic encrypted end to end:** inside the Ceph cluster, from the Kubernetes clusters to it, and between sites.
- **Encrypted at rest as well.** The hosts encrypt their drives, and data that moves to Ceph should not lose that: Ceph can encrypt each OSD's drive. Traffic encryption doesn't cover a drive that leaves the datacentre.
- **How the clusters reach it.** Over the public addresses of the storage servers, through each node's way out. It needs nothing the servers don't already have, which is why it comes first.
  - **Keep the storage servers in the same location as the clusters.** Every write waits for a round trip to them. Within one datacentre that is a fraction of a millisecond; between locations it is the difference between a usable volume and a slow one.
  - **The hosts need the fast uplink too.** A 10 Gbit/s link on the storage side is worth little behind a 1 Gbit/s link on the client side, and storage then shares that link with everything else the clusters send.
  - **Encryption is not optional on this path.**
  - **A firewall on Ceph's side as one more layer:** the storage servers accept Ceph's ports only from a short list of addresses, those of the hosts and of each other. Keys and encryption still do the real work; the list keeps everyone else from trying.

**What a volume on it does that a local one can't.** A pod runs on one host with its volume attached over the network. That host fails: the VM is gone, the data isn't, because Ceph keeps its copies on the storage servers. Kubernetes starts the pod on another host and the driver attaches the same volume, with no restore and no copy. On a local volume the pod waits for its host to come back, or for a restore from backup.

### A small cluster: four storage servers

| Server | Monitor | Manager | Object gateway | Data              |
| ------ | ------- | ------- | -------------- | ----------------- |
| 1      | Yes     | Yes     |                | One OSD per drive |
| 2      | Yes     | Yes     |                | One OSD per drive |
| 3      | Yes     |         | Yes            | One OSD per drive |
| 4      |         |         | Yes            | One OSD per drive |

- **Three monitors** keep the cluster's map. They survive the loss of one, since two of three are a majority.
- **Two managers,** one active and one standing by, for metrics and orchestration.
- **Three copies of every block, on three different servers.**
- **Why four servers and not three:** with three copies on three servers, a lost server leaves nowhere to rebuild the third copy. A fourth gives Ceph room to heal by itself.
- **It survives one lost server, not two at once.**
  - Two of the three monitors gone is no majority, and the whole cluster stops until one is back.
  - Data with two of its three copies gone stops serving until a second copy is rebuilt. Ceph does this on purpose, so that a write never rests on one copy.
  - Between the first loss and the end of recovery, which takes hours ([Sizing](#sizing)), a second loss is the one that hurts. More servers shrink that risk; four don't remove it.

### Sizing

A common assumption is that distributed storage runs fine on old, cheap servers and costs next to nothing. It doesn't: a Ceph server needs memory, processor and network as well as drives. Ceph's [hardware recommendations](https://docs.ceph.com/en/latest/start/hardware-recommendations/) are the page to size a configuration from. What follows is what tends to surprise.

- **Capacity: what you can use is far less than what you buy.** Every block is kept three times, and enough must stay free for a lost server's data to be rebuilt on the others.
  - An example: four servers with two 2 TB drives each are 8 TB raw. That is about 2.6 TB with three copies, and about 1.7 TB to plan on, so that after losing a server the rest stays below the 85% at which Ceph starts to warn.
- **Memory: storage needs it too.** Each OSD keeps its own cache of data and of where every object is, in memory, and doesn't rely on the operating system's. It needs more while it recovers, which is when a shortage hurts most. The monitors and managers need their share on top.
- **Processor: every read and write is work.** An OSD checksums, replicates and, where set, compresses and encrypts what passes through it. With fast drives the processor, not the drive, is what limits operations per second, so choose for how many operations a core can carry. NVMe drives also each need their PCIe lanes, which an older or smaller board may not have.
- **Drives: the kind matters more than the interface.** A database on a block volume makes small writes and waits for each one, and Ceph confirms a write only when every copy is safely on its drive. What limits that is how fast a drive completes a write it must not lose, not how many megabytes a second it moves.
  - Drives with power-loss protection, as sold for datacentres, complete such writes quickly. Consumer drives without it can be slower by orders of magnitude under Ceph, whatever their rated speed.
  - A used or auctioned server can have either. Measure synchronous writes on the actual drives before building on four of them.
- **The network:** one link carries client traffic, replication and recovery together. On a 10 Gbit/s link, two SATA SSDs at about 550 MB/s each nearly fill it for large sequential work.
  - **Don't work out recovery time from the link's speed.** Ceph holds recovery back on purpose, so that clients stay responsive, and recovery shares the link and the drives with them. Re-copying a lost server's data is a matter of hours, not of the minutes the arithmetic gives.
  - What that means for sizing: the cluster runs with fewer copies of some data for that long, which is a reason for the fourth server and for the spare capacity above.

## 3. How to run it

Ceph's daemons should run on the storage servers themselves, not in VMs on them: the drives and the network card are then used directly. Two ways do that.

|                            | Ceph installed on the servers                                                                     | Ceph in a Kubernetes cluster of its own, with Talos on the servers |
| -------------------------- | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| What runs it               | Ceph's own installer and orchestrator                                                             | Rook, as the operator of that cluster                              |
| How it is changed          | A tool of its own: this repo has none, so it means new roles beside the ones that set a server up | The same way as everything else here: a commit that Flux applies   |
| What the repo lacks for it | Those roles, and a way to keep them applied                                                       | Nodes that run on a server directly. Every node here is a VM today |
| What it adds to run        | Nothing beside Ceph                                                                               | One more Kubernetes cluster, whose only job is storage             |

- **The Kubernetes way fits this repo better** once a node can run on a server directly: upgrades, settings and monitoring arrive as they do for every other cluster.
- **The plain way is the smaller system,** and the one most Ceph documentation and experience assume.
- **Either way the clusters that use it are clients,** through Rook in external mode ([§2](#2-the-suggested-shape)).

## 4. Why not on the hosts

- **It would put a storage system beneath every VM,** and every VM's disk would depend on it.
- **It takes most of what a small host can hold:** a host with two drives has little left once data is kept in three copies.
- **It slows workloads that write a lot,** which is most of what a cluster's own data stores do.
- **It opens the hosts' firewall to the guests' networks,** which the hosts otherwise never listen on ([firewalls.md](../networking/firewalls.md)).

## 5. How it fits the rest

- **Storage classes follow the same convention** ([storage-classes.md](storage-classes.md)): written by hand beside the driver, with names that say what they promise, such as the number of copies.
- **Local classes stay.** A cluster with Ceph still has its TopoLVM classes, and each workload names the one it needs.
- **In a cluster that uses Ceph, Rook is an operator like any other:** it lives in `kubernetes/infrastructure/controllers/base/`, and a cluster opts in ([adding an app](../../docs/runbooks/add-an-app.md), step 2).
- **Network policy:** the CSI driver's pods and the nodes reach the Ceph cluster's addresses; nothing else does.
- **Moving an app onto it:** a new claim from the Ceph class, and a copy of the data, or a rebuild for data that can be rebuilt.

## 6. Backups and snapshots

- **Backups kept in Ceph's own object storage share its fate.** How far they must be from what they protect is the operator's call:
  - on one site, they survive a lost server and not the loss of the site or of the Ceph cluster;
  - with a second site, the object storage is replicated too (RGW multisite, a feature separate from RBD mirroring);
  - a replica follows deletions and corruption, so keep object versions, or a copy somewhere that doesn't.
- **Snapshots of volumes,** which local volumes here don't have. Ceph's CSI driver supports Kubernetes' `VolumeSnapshot` for block volumes and for the shared file system, and a new claim can be made from a snapshot. It needs the snapshot controller, its CRDs and a `VolumeSnapshotClass` in the cluster.
  - **What they are good for:** going back to before a bad change, such as a failed upgrade or a deleted table.
  - **What they aren't:** a backup. A snapshot lives in the same Ceph cluster as its volume and is lost with it.
  - **Taking them on a schedule** is not something Kubernetes or the driver does: it takes a tool that creates `VolumeSnapshot` objects and removes old ones. The shared file system has a scheduler with retention in Ceph itself; for block volumes Ceph's documentation describes scheduled snapshots only for mirroring.

## 7. The same limits, at a cloud provider

None of this is special to servers you run yourself. It comes with any storage that sits across a network. AWS's block storage, EBS, is an example: a volume lives on storage servers, and every write crosses a network to reach them.

| The limit                                        | How EBS handles it                                                                                                              |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------- |
| Storage has to be near what uses it              | A volume belongs to one availability zone, and attaches only to machines in that zone                                           |
| Storage competes with other traffic for the link | "EBS-optimized" instances have network capacity set aside for storage                                                           |
| The path between the two                         | A private network inside the zone, built for storage                                                                            |
| Every write pays a round trip                    | Latency is stated per volume type: single-digit milliseconds for the general type, less than a millisecond only for the top one |

- **Volumes that span zones exist, at a price.** An EBS volume keeps its copies inside its one zone. Other providers offer disks copied across zones as they are written, such as Google Cloud's regional disks and Azure's zone-redundant disks, and they cost more and write more slowly than the one-zone kind. The second site suggested here is the looser version of that: a copy that lags, so that local writes don't wait for it.
- **The local alternative exists there too.** "Instance store" volumes are drives in the machine itself: faster, and lost with the machine. That is the trade a local volume makes here ([topolvm.md](topolvm.md#1-why-local-volumes-and-what-they-cost)).
- **What a provider has that this design doesn't** is the private storage network ([§9](#9-open)) and hardware built for the purpose.
- **A provider's block storage is not a way out for a dedicated server.** A volume like this attaches only to the provider's own machines, so reaching it from elsewhere means a machine there that passes it on, through a VPN or a similar tunnel. That is possible and strongly discouraged: every write then crosses the internet to another datacentre, through one machine that is a single point of failure, and the traffic is paid for.

## 8. What it costs

- **Servers.** Four more to buy and run, each with a fast uplink, and the same uplink on the hosts.
- **A second system to run:** installing, upgrading and monitoring it, and a procedure each for a full cluster, a slow drive and a lost server.
- **A network round trip on every write,** and encryption on top of it.
- **Capacity:** every volume takes its size three times over.
- **A second site doubles it:** as many servers again, a second cluster to run and upgrade, and the link between the two. What it buys is a copy that lags by the time between two mirror snapshots, and a move to it that someone has to carry out.

## 9. Open

- **A private network for storage:** a second network between the nodes and the storage servers would keep storage traffic off the uplinks and off the internet. It isn't designed: today a node's only way out is through its server, whose firewall drops private destinations on the uplink.
- **How the encryption is done:** Ceph's own secure mode for its messenger, or a tunnel beneath it.
- **Which workloads move first,** and how their data moves.
- **Backups of volumes on Ceph,** beyond snapshots ([§6](#6-backups-and-snapshots)): which tool, and where the copies go.
