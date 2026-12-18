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

Still to check on a host: the series `127.0.0.1:9177/metrics` gives per VM disk, and the devices the node exporter's `node_disk_*` series cover.

## What the libvirt provider can do

Provider `dmacvicar/libvirt` 0.9.9, as `tofu/modules/talos-vm/versions.tf` pins it.

- **A disk's cache and IO mode are settable:** `devices.disks[].driver.cache` and `.io`. Read: `tofu providers schema -json`.
- **A VM has an IO weight:** `libvirt_domain.block_io_tune.weight`, and one per host device in `block_io_tune.device[]`, which takes a host block device's path. A disk's `io_tune` has caps only. Read: the same schema; https://libvirt.org/formatdomain.html
- **One data volume can be replaced on a changed value** with a `terraform_data` per disk and `replace_triggered_by = [terraform_data.<name>[each.key]]` on the volume, as `tofu/modules/talos-vm/iso.tf:27` does for the system disk. An update of the referenced instance counts as a trigger. Source: https://opentofu.org/docs/language/resources/behavior/ Not run.
- **Whether a changed disk driver updates the VM in place or replaces it is not known.** The schema shows no plan modifiers, and the module's tests mock the provider. The module's README says a domain change in place restarts the VM (`tofu/modules/talos-vm/README.md:28`). To settle it: a plan against a real libvirt.
- **`io=native` is valid only with a cache mode that bypasses the page cache,** so a scratch disk needs `io=threads`. From memory, not checked.
