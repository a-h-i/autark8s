# Host disk IO: the dashboard and `DriveSaturated`

How the platform shows that a host's drives are loaded and which VM loads them. The metrics' meanings are in [libvirt-exporter.md](libvirt-exporter.md); the troubleshooting page that the alert links to is [host-drives-slow.md](../../docs/troubleshooting/host-drives-slow.md).

Nothing new runs on a host: every series is one the hosts ship already, from Alloy's node exporter and the libvirt exporter.

## The alert

`DriveSaturated` is a `warning` in the hosts' rule file `hosts/host.yaml` of the `lgtm` component, beside the other rules that read the node exporter. It fires when a drive's queue stays over 8 for 10 minutes.

- **The signal is the queue,** `rate(node_disk_io_time_weighted_seconds_total[5m])`: the average number of requests waiting on the drive. The busy share is no signal: an NVMe drive serves many requests at once and sits near 100% when it is far from its limit. On the proof's NVMe drives an idle queue was 0.1 to 0.3 and a saturated one 17 to 21; an HDD mirror in [#753](https://github.com/a-h-i/autark8s/issues/753) queued 8 to 9 per drive while CI jobs waited. The threshold is 8, between them. The window is 5 minutes because Alloy scrapes every 60 seconds and a `rate` needs two samples.
- **Drives only:** the device matches `sd*`, `vd*` or `nvme*n*`. Partitions, `md*`, `dm-*`, `zram*` and `loop*` never match, so one saturated drive is one alert, not one for each layer above it.
- **Silent while an array checks, resyncs or rebuilds:** `unless on (host) node_md_state{state=~"check|resync|recovering"} == 1`. The node exporter reports each of them as that state with value 1, and `active` drops to 0. A host without an array has no such series, so nothing is silenced there. The silence covers the whole host, not only the array's drives.
- **One alert per drive,** not per VM: a VM's slow writes are a symptom that every VM on the drive shows at once. `EtcdWalFsyncSlow` already catches the symptom on a control plane, and links to the same page.
- **It reaches projects** through the starter for new ones, and a step of `autark8s update` for existing ones, which merges the rule into each cluster's `hosts/host.yaml`.

## The dashboard

`dashboards/hosts/disk-io.json`, uid `host-disk-io`, opened after the alert and when CI jobs or a control plane are slow. The capacity dashboard links to it.

- **The top answers the question:** each drive's queue with the alert's threshold drawn, each drive's busy share, and the VMs ranked by bytes written.
- **Below, per VM disk:** bytes, requests, flushes per second, and the mean time of a write and of a flush, from the libvirt exporter's series, labelled `vm` and `target_device`. They cover disks on `dir` pools too, which have no `dm-N`.
- **Flushes are read per VM disk and per drive only:** md and dm devices report none. In #753 the flushes were the cost, and only the per-VM row shows whose they are.
- **A VM's disk is not mapped to a `dm-N`:** nothing needs it, since the libvirt series name the VM directly.

## Where it was proven

On a dev platform host installed as an adopter's, with its data on a LUKS mirror of two NVMe drives (emulated, files on the workstation's own disk), two VMs on that mirror, and Mimir, Alertmanager and Grafana in containers standing in for the observability cluster. It proves the series, the queries, the rule and the dashboard, not the rule's path through Flux.
