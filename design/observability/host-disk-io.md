# Host disk IO: the dashboard and `DriveSaturated`

How the platform shows that a host's drives are loaded and which VM loads them. The metrics' meanings are in [libvirt-exporter.md](libvirt-exporter.md); the troubleshooting page that the alert links to is [host-drives-slow.md](../../docs/troubleshooting/host-drives-slow.md).

Nothing new runs on a host: every series is one the hosts ship already, from Alloy's node exporter and the libvirt exporter.

## The alert

`DriveSaturated` is a `warning` in the hosts' rule file `hosts/host.yaml` of the `lgtm` component, beside the other rules that read the node exporter. It fires when a drive takes more than 20 ms per request, with more than 2 requests queued on average, for 10 minutes.

- **The signal is the time a request spends on the drive:** `rate(node_disk_io_time_weighted_seconds_total[5m])` over the rate of reads and writes completed. That is the queue divided by the throughput, so it reads the same on an HDD and on NVMe. A queue alone does not: it is throughput times latency, so an NVMe drive at 100k requests a second and 100 µs holds a queue of 10 with nothing wrong, while an HDD is saturated at a queue of 8. A time per request of 20 ms is slow on any drive.
- **The queue floor of 2 keeps a slow, idle drive quiet:** the time per request of a drive that serves one request now and then is its own latency, and no VM waits on a queue.
- **The numbers it must separate:** the HDD mirror in [#753](https://github.com/a-h-i/autark8s/issues/753) queued 8.09 and 9.26 requests per drive with a `w_await` of 26 to 30 ms, which fires. A busy healthy NVMe drive, at a few milliseconds per request with any queue, never reaches 20 ms. On the proof's emulated NVMe drives, a writer holding a queue of 17 to 18 at 12,000 writes a second kept 2 to 3 ms per request, and the alert stayed silent for 13 minutes. With one drive limited to 300 requests a second, so that it answered like #753's HDDs, a lighter writer gave 26.5 ms and a queue of 7.9, and the alert fired. A queue over 8 alone would have missed that.
- **The window is 5 minutes** because Alloy scrapes every 60 seconds and a `rate` needs two samples; `for: 10m` is how long the condition has to hold. A flush counts in the time and not in the completed requests, so a flushing writer reads a little worse than its writes alone. Discards count the same way, and nobody has seen a long discard pass raise the value: add the discards completed to the denominator if one does.
- **Drives only:** the device matches `sd*` or `nvme*n*`. Partitions, `md*`, `dm-*`, `zram*` and `loop*` never match, so one saturated drive is one alert, not one for each layer above it.
- **Silent for the whole host while any of its arrays checks, resyncs or rebuilds:** `unless on (host) node_md_state{state=~"check|resync|recovering"} == 1`. The node exporter reports each of them as that state with value 1, and `active` drops to 0. A host without an array has no such series, so nothing is silenced there. The silence covers all of the host's drives, a VM that adds to the load included: a check or a rebuild keeps drives busy for hours on purpose, and an alert that fires through it is a false one. The page says so, and the dashboard shows the load while the alert is silent.
- **One alert per drive,** not per VM: a VM's slow writes are a symptom that every VM on the drive shows at once. `EtcdWalFsyncSlow` already catches the symptom on a control plane, and links to the same page.
- **It reaches projects** through the starter for new ones, and a step of `autark8s update` for existing ones, which merges the rule into each cluster's `hosts/host.yaml`.

## The dashboard

`dashboards/hosts/disk-io.json`, uid `host-disk-io`, opened after the alert and when CI jobs or a control plane are slow. The capacity dashboard links to it.

- **The top answers the question:** each drive's time per request and its queue, each with the alert's threshold drawn (20 ms, 2), each drive's busy share, and the VMs ranked by bytes written.
- **Below, per VM disk:** bytes, requests, flushes per second, and the mean time of a write and of a flush, from the libvirt exporter's series, labelled `vm` and `target_device`. They cover disks on `dir` pools too, which have no `dm-N`.
- **Flushes are read per VM disk and per drive only:** md and dm devices report none. In #753 the flushes were the cost, and only the per-VM row shows whose they are.
- **How a project's Grafana gets this dashboard:** `autark8s init` writes `dashboards/` (including this dashboard and `hosts/capacity.json`), `autark8s update` delivers it, and Grafana syncs the project repository's `dashboards/` tree ([observability.md](observability.md#3-the-observability-cluster), [Project dashboards](../../docs/project/dashboards.md)).
- **A VM's disk is not mapped to a `dm-N`:** nothing needs it, since the libvirt series name the VM directly.

## Where it was proven

On a dev platform host installed as an adopter's, with its data on a LUKS mirror of two NVMe drives (emulated, files on the workstation's own disk), two VMs on that mirror, and Mimir, Alertmanager and Grafana in containers standing in for the observability cluster. Run, in order: a writer on the unlimited drives (silent); one drive limited to 300 requests a second through QEMU, with a heavy writer (fired: 830 ms per request); a mirror check started while it fired (silent within two minutes, pending again once the check was stopped); a lighter writer on #753's numbers (fired); the writer stopped (cleared within seven minutes). A mirror is paced by its slow leg, so only the limited drive alerted. It proves the series, the queries, the rule and the dashboard, not the rule's path through Flux.
