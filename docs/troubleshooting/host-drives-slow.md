# A host's drives are saturated, or the VMs on them write slowly

`DriveSaturated` fired, or CI jobs, a control plane or another VM on one host are slow, and the host's drives are the suspect. A drive is saturated when requests queue on it faster than it answers them. Every VM on the drive then waits, not only the one that writes.

Open the **Host disk IO** dashboard (`dashboards/hosts/disk-io.json`) on the alert's host, over the time the alert or the slowness covers. The commands on this page only read; run them as root on that host unless a section says otherwise.

## Healthy

On the dashboard, for each drive:

- **Time per request** stays under the red line, 20 ms: how long a request spends on the drive, queue included. A few milliseconds or less is normal on NVMe. On an HDD, 5 to 15 ms is normal.
- **Drive queue** is the number of requests waiting on average. The alert needs it over 2 as well, so a slow drive that few requests use doesn't alert. A deep queue with a short time per request is a fast drive at work: normal on NVMe.
- **Drive busy share** says little on its own: an NVMe drive serves many requests at once and sits near 100% far from its limit, and an HDD near 70 to 80% can already be saturated.
- **VMs by bytes written** has no VM far above the others, or the one on top is one you expect to write.
- **Write time** and **Flush time** of the VM disks stay in the low milliseconds on NVMe, and under about 20 ms on HDDs.

Over 20 ms per request with more than 2 queued, for 10 minutes, is the alert. A report from an HDD mirror that was slow for CI jobs showed 26 to 30 ms per write and flush with 8 to 9 requests queued per drive: saturated. A drive with a time per request over 20 ms and a queue under 2 is slow, not loaded: check its health (`smartctl -a`) before the VMs.

On the host:

```sh
iostat -dx 5 3
```

- Read the second and third report, not the first, which averages since boot. On each drive (`nvme*`, `sd*`), `DriveSaturated` averages across reads and writes together (flushes and discards included in the numerator) over 20 ms with an `aqu-sz` over 2, so also check `r_await` besides `w_await` and `f_await`. The alert stays silent while any md array checks, resyncs or rebuilds ([below](#while-an-array-checks-resyncs-or-rebuilds)). The `md*` and `dm-*` lines are the layers above the drives, and report no flushes: judge the drives.

## Which VM

The dashboard's **VMs by bytes written** names it, and **Flushes** says whether it also syncs after its writes: each flush waits for both drives of a mirror. On a host with more than one set of drives, the top writer can sit on other drives than the one that alerted. On the host:

```sh
virsh domblklist <vm>
lsblk -s <source path of the disk>
virsh domblkstat <vm> <disk>
```

The alert's drive must be at the bottom of the `lsblk` tree. `domblkstat` counts since the VM started: run it twice, a few seconds apart, and compare `wr_bytes` and `flush_operations`.

## etcd on a control plane

If `EtcdWalFsyncSlow` fired, or the host runs a control plane, check etcd's latest slow-disk warnings from your workstation, in the project's root (not on the host). `<ip>` is the address of the control plane on this host, `10.32.<id>.<ip_last_octet>` from `topology/clusters/<cluster>.yaml`.

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> logs etcd | grep 'slow fdatasync' | tail -n 5
talosctl -n <ip> logs etcd | grep 'took too long' | tail -n 5
```

- If `talosctl` prints no error and no `slow fdatasync` line shows, no recent log sync took over a second. `EtcdWalFsyncSlow` fires from half a second, so if it fired, the drives are still too slow.
- Warnings during a control-plane join are expected; recent timestamps long after it are the bad sign.
- Only `slow fdatasync` points to the drives: `took too long` alone can also be CPU, network, or a large request.
- If `EtcdWalFsyncSlow` fired or `slow fdatasync` keeps appearing, first stop or throttle the VM that loads the drives ([ways out](#ways-out)). If the drives are still too slow for etcd without it, move the control plane to another host with [move-a-control-plane.md](../runbooks/move-a-control-plane.md).

## Causes seen

- **A VM writing flat out.** One VM wrote 4 KiB blocks at depth 64 with a flush every 64 writes, on a disk of the host's LUKS mirror. Both drives of the mirror showed a queue of about 17 and a busy share of 97%. The VM topped the ranking, and every VM on the mirror saw slower writes and flushes. The way out is the VM's own writer: stop or slow it.

## While an array checks, resyncs or rebuilds

`DriveSaturated` is silent for the whole host, all its drives included, while any of its arrays is in a check, a resync or a rebuild, even when a VM adds to the load. Those keep the drives busy for hours on purpose. A check alone, on the NVMe drives of the run behind this page, left the queue near 0.3, so it was no cause of slowness there; on HDDs it may be.

While one runs, the dashboard still shows the load: **Time per request** and **VMs by bytes written** name a drive that is slow and the VM that loads it. To see what runs:

```sh
cat /proc/mdstat
grep . /sys/block/md*/md/sync_action
```

`sync_action` is `idle` when no check or rebuild runs. The array's own page is [host-storage.md](host-storage.md), including a drive that was replaced.

## Likely causes

None of these has been confirmed yet; move one up to "Causes seen" when it is.

- **Random writes with a flush each, on HDDs.** A mirror of HDDs carried 25 MB/s of writes with 30 flushes a second and queued 8 to 9 requests per drive in the report that led to this page. Each flush drains the whole stack, LUKS and the mirror included, to both drives.
- **SMR drives.** A drive that rewrites shingled zones slows down under sustained random writes. The platform doesn't read which drives are SMR.

## Ways out

- **Stop or throttle the writer** in the VM: a build, a database restore or a backup.
- **Place heavy writers on other drives from the start.** A VM's `storage_pool` in its cluster file decides which of the host's volume groups it lives on ([topology.md](../project/topology.md#node_poolspoolnodesname)); keep a control plane on drives that no heavy writer shares. Changing the pool of a VM that exists has not been tried on a run of this page: its disks are volumes of that pool, so expect them to be created again, empty. Drain the node and check the provider's plan before you try.
- **Give CI runners memory instead of the drive.** A runner's `runner-data` volume comes from the node's data disk, so a runner's writes reach the host's drives. Replacing that volume with an `emptyDir` of `medium: Memory` in the scale set's patch would keep them off the drives, and the pod's memory limit must then hold the workspace. Not tried on a run of this page.
- **Use faster drives:** NVMe or SSD hosts for the heavy writers.

The platform sets no limit on a VM's disk IO: no cap and no weight.

## Where to go next

- [ci-jobs-slow-or-queued.md](ci-jobs-slow-or-queued.md): a saturated drive is one cause of a slow job.
- [host-storage.md](host-storage.md): arrays and their rebuilds.
