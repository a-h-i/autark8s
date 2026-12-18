# Disk IO: findings

Each fact has its source. "Read" means read in this repository on 2026-12-18.

## Which disk metrics the hosts ship today

- **Alloy is the only shipper on a host,** and pushes to Mimir with the label `host`, every 60 seconds. Read: `ansible/ansible_collections/autark8s/host/roles/alloy/templates/config.alloy.j2:190-199`.
- **The node exporter is Alloy's built-in one,** with `enable_collectors = ["systemd"]` and no `diskstats` block or device filter. Read: `config.alloy.j2:10-17`. Whether `diskstats` runs, and whether its default filter passes `sd*`, `md*` and `dm-*`, is not checked.
- **No dashboard or alert reads a `node_disk_*` series.** Read: a search of the repository for `node_disk_`, `diskstats` and `device_mapper`.
- **The libvirt exporter is `inovex/prometheus-libvirt-exporter` v2.7.0,** with no collector flags. Read: `packaging/libvirt-exporter/autark8s-libvirt-exporter.spec:7`, `roles/libvirt_exporter/templates/prometheus-libvirt-exporter.service.j2:7`.
- **Its per-VM read and write bytes are already used,** as `libvirt_domain_block_stats_read_bytes_total` and `libvirt_domain_block_stats_write_bytes_total`, with the label `vm`. Read: `dashboards/hosts/capacity.json:378`, `config.alloy.j2:135-138`. Its request, flush and time series are not dropped by Alloy (`config.alloy.j2:132`), but their names and per-disk labels are not checked.
- **cAdvisor's per-VM series carry bytes and counts only,** with no times, flushes or queue. Read: `config.alloy.j2:82`.
- **Nothing maps a host's `dm-N` to a VM's disk.** Read: the same search.
- **Host alerts are `PrometheusRule` files** under `examples/reference/kubernetes/observability/configs/platform-monitoring/lgtm/hosts/`, such as `drives.yaml`, with a starter copy in `cli/internal/component/starters/lgtm-monitoring/hosts/`. Read: `design/observability/alerting.md:46`.

What a host really ships is in "The metrics, on a host with the same exporter and Alloy" below.

## What the libvirt provider can do

Provider `dmacvicar/libvirt` 0.9.9, as `tofu/modules/talos-vm/versions.tf` pins it.

- **A disk's cache and IO mode are settable:** `devices.disks[].driver.cache` and `.io`. Read: `tofu providers schema -json`.
- **A VM has an IO weight:** `libvirt_domain.block_io_tune.weight`, and one per host device in `block_io_tune.device[]`, which takes a host block device's path. A disk's `io_tune` has caps only. Read: the same schema; https://libvirt.org/formatdomain.html
- **One data volume can be replaced on a changed value** with a `terraform_data` per disk and `replace_triggered_by = [terraform_data.<name>[each.key]]` on the volume, as `tofu/modules/talos-vm/iso.tf:27` does for the system disk. An update of the referenced instance counts as a trigger. Source: https://opentofu.org/docs/language/resources/behavior/ Not run.
- **Whether a changed disk driver updates the VM in place or replaces it is not known.** The schema shows no plan modifiers, and the module's tests mock the provider. The module's README says a domain change in place restarts the VM (`tofu/modules/talos-vm/README.md:28`). To settle it: a plan against a real libvirt.
- **`io=native` is valid only with a cache mode that bypasses the page cache,** so a scratch disk needs `io=threads`. From memory, not checked.

## IO weights and scratch disks on LUKS over mdadm, tried

Measured on 2026-12-18 in an AlmaLinux 10.3 VM (kernel 6.12) that played the host, with two guests. The drives were `null_blk` devices with 5 ms per request at depth 1, not HDDs, so the numbers show the mechanism, not an adopter's latencies. The victim wrote small blocks with an fsync each, like etcd; the noisy guest wrote flat out.

### Weights

- **Weights do not hold on the stack as hosts have it** (an internal write-intent bitmap on the mirror, LUKS with its defaults). The victim's median fsync was 236 to 257 ms with BFQ and a 10:1 weight, the same as with no weights, against 12.5 ms alone. `io.cost` with `io.weight` failed too.
- **The VM that wrote is charged correctly at the drives:** `io.stat` shows it. The weight is lost because two layers submit every VM's writes from one kernel thread:
  - dm-crypt's write workqueue, on by default (`drivers/md/dm-crypt.c:1972-2050`, v6.12);
  - md raid1 with a bitmap, which hands writes to the `raid1d` thread (`drivers/md/raid1-10.c:133-146`, v6.12). That this explains the two-mode results below is a reading, not proven.
- **Weights hold with no bitmap and with dm-crypt's `no_read_workqueue` and `no_write_workqueue`.** `io.cost` with `io.weight` kept the victim's median at 12 to 16 ms, with a p99 near 325 ms. BFQ with weights gave 61 to 68 ms, against 81 ms without weights and 287 ms with `mq-deadline`.
- **With only one of the two changed, they do not hold.** No bitmap and LUKS defaults: 196 to 215 ms. The bitmap and the dm-crypt flags: runs fell into two modes, about 20 ms or about 190 ms, with or without weights.
- **A weight costs nothing when the neighbour is idle:** the noisy guest got the drives' full throughput with weights set.
- **libvirt's `blkiotune` weight goes through systemd's `IOWeight`:** 1000 reaches BFQ as 181, and 10000 as 1000.
- **Not tried:** real HDDs, a larger bitmap chunk or a longer bitmap delay, and newer kernels.

### Scratch disks

- **`cache=unsafe` stops the flushes at the drives** (26.7 to 0.3 per second), and the guest writes at memory speed into the host's page cache.
- **It starves the neighbours more, not less.** The victim's fsync, on a disk left at `cache=none`, took over 17 seconds, up to 97. The page cache writes back to the drives in small writes, and the drives carried fewer MB/s than before (3.5 to 4.2 against 9.0). Stopping the VM took about two minutes.
- **`cache=writeback` passes flushes on:** a guest flush becomes an `fdatasync` of the whole volume, and the neighbour starved the same way.

### A changed disk driver, with OpenTofu

- **A changed `driver.cache` updates the VM in place and restarts it.**
- **`terraform_data` with `replace_triggered_by` replaces only the volume;** the VM is not in the plan. On an LVM pool the apply then fails while the VM runs, because the volume is in use. With the VM stopped, one apply replaces the volume and starts the VM. On a `dir` pool the apply succeeds and the running VM keeps writing to the deleted file.

### The metrics, on a host with the same exporter and Alloy

- **The libvirt exporter gives, per VM disk** (labels `domain`, `target_device`): read and write bytes, requests and times, `flush_requests_total`, `flush_time_seconds_total`, and `block_stats_info` with `driver_cache` and `source_dev=/dev/<vg>/<lv>`.
- **`node_disk_*` covers the drives, the md array and every `dm-N`,** without partitions. `node_disk_device_mapper_info` maps a `dm-N` to its volume group and volume.
- **md and dm devices report no flushes:** flush counts are true only at the drives.

The full report, with the commands and every run, is kept outside the repository, with the plan's work files.
