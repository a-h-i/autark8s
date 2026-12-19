# A host's drives are saturated, or the VMs on them write slowly

`DriveSaturated` fired, or CI jobs, a control plane or another VM on one host are slow, and the host's drives are the suspect. A drive is saturated when requests queue on it faster than it answers them. Every VM on the drive then waits, not only the one that writes.

Open the **Host disk IO** dashboard (`dashboards/hosts/disk-io.json`) on the alert's host, over the time the alert or the slowness covers. Run the commands on this page as root on that host; they only read.

## Healthy

On the dashboard:

- **Drive queue** stays under the red line, 8: the average number of requests waiting on a drive. A quiet drive sits near 0. The alert fires when a drive stays over the line for 10 minutes.
- **Drive busy share** can sit near 100% on an NVMe drive with a short queue: an NVMe drive serves many requests at once, so the share says little there. On an HDD, a share near 100% means the drive is saturated.
- **VMs by bytes written** has no VM far above the others, or the one on top is one you expect to write.
- **Write time** and **Flush time** of the VM disks stay in the low milliseconds on NVMe, and tens of milliseconds on HDDs.

On the host:

```sh
iostat -dx 5 3
```

- Read the second and third report, not the first, which averages since boot. On each drive (`nvme*`, `sd*`) `aqu-sz` is under about 2 and `f_await` is small. The `md*` and `dm-*` lines are the layers above the drives, and report no flushes: judge the drives.

## Which VM

The dashboard's **VMs by bytes written** names it, and **Flushes** says whether it also syncs after its writes: each flush waits for both drives of a mirror. On the host:

```sh
virsh domblklist <vm>
virsh domblkstat <vm> <disk>
```

`domblkstat` counts since the VM started: run it twice, a few seconds apart, and compare `wr_bytes` and `flush_operations`.

## Causes seen

- **A VM writing flat out.** One VM wrote 4 KiB blocks at depth 64 with a flush every 64 writes, on a disk of the host's LUKS mirror. Both drives of the mirror showed a queue of about 17 and a busy share of 97%. The VM topped the ranking, and every VM on the mirror saw slower writes and flushes. The way out is the VM's own writer: stop or slow it, or move the VM.
- **A mirror's check, resync or rebuild.** The drives of the array are busy for hours, and the queue rises with nothing wrong. `DriveSaturated` stays silent for the whole host while an array is in one. Look at the array:

  ```sh
  cat /proc/mdstat
  cat /sys/block/md*/md/sync_action
  ```

  `sync_action` is `idle` when no check or rebuild runs. The array's own page is [host-storage.md](host-storage.md), including a drive that was replaced.

## Likely causes

None of these has been confirmed yet; move one up to "Causes seen" when it is.

- **Random writes with a flush each, on HDDs.** A mirror of HDDs carried 25 MB/s of writes with 30 flushes a second and queued 8 to 9 requests per drive in the report that led to this page. Each flush drains the whole stack, LUKS and the mirror included, to both drives.
- **SMR drives.** A drive that rewrites shingled zones slows down under sustained random writes. The platform doesn't read which drives are SMR.

## Ways out

- **Stop or throttle the writer** in the VM: a build, a database restore or a backup.
- **Move the VM to other drives.** A VM's `storage_pool` in its cluster file decides which of the host's volume groups it lives on ([topology.md](../project/topology.md#node_poolspoolnodesname)). Keep a control plane on drives that no heavy writer shares.
- **Give CI runners memory instead of the drive.** A runner's `runner-data` volume comes from the node's data disk, so a runner's writes reach the host's drives. Replacing that volume with an `emptyDir` of `medium: Memory` in the scale set's patch keeps them off the drives, and the pod's memory limit must then hold the workspace.
- **Use faster drives:** NVMe or SSD hosts for the heavy writers.

The platform sets no limit on a VM's disk IO: no cap and no weight.

## Related

- [ci-jobs-slow-or-queued.md](ci-jobs-slow-or-queued.md): a saturated drive is one cause of a slow job.
- [host-storage.md](host-storage.md): arrays and their rebuilds.
