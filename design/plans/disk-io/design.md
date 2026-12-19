# Disk IO: design

Status: approved 2026-12-19

## Outline

[outline.md](outline.md).

## Goals

- An adopter learns that a host's drives are saturated without looking: an alert says so.
- From the alert, one dashboard answers which VM is loading the drives and whether the drives keep up.
- From the dashboard, a troubleshooting page says what the adopter can do with what the platform has.
- Nothing new runs on a host: every series is one the hosts already ship.

## Architecture

```text
host                                   observability cluster
  libvirt exporter ─┐
  (per VM disk)     ├─ Alloy ── remote write ──> Mimir, tenant `hosts`
  node exporter ────┘                              │
  (per drive, array, volume)                       ├─ PrometheusRule (hosts/) ──> Alertmanager
                                                   └─ Grafana ── dashboards/hosts/
```

- **The series exist already** ([findings.md](findings.md#the-metrics-on-a-host-with-the-same-exporter-and-alloy)). The libvirt exporter gives each VM disk's bytes, requests, times and flushes. The node exporter gives each drive's busy time and queue, and `node_disk_device_mapper_info` names the volume behind a `dm-N`. Alloy drops none of them.
- **The dashboard** is a new one in `dashboards/hosts/`, beside the capacity dashboard, which answers a different question. Its question: which VM is loading this host's drives, and are the drives keeping up? It is opened after the alert, and when CI jobs or a control plane are slow.
  - The top answers the question: each drive's queue and busy share, and the VMs ranked by what they write.
  - Below, per VM disk: bytes, requests, flushes, and the time a write and a flush take. In #753 the flushes were the cost, and only this row shows whose they are.
  - Flushes are read per VM disk and per drive only: md and dm devices report none.
  - The capacity dashboard keeps "where a VM goes" and links here.
- **The alert** is `DriveSaturated`, severity `warning`, a rule in the hosts' rule files. It fires when a drive's queue stays long, with the host and the drive.
  - **The signal is the time a request spends on the drive, with a queue floor,** from `node_disk_io_time_weighted_seconds_total` over the requests completed, not the busy share, and not the queue alone: a busy share near 100% is normal on NVMe, and a deep queue is normal on a fast one, while a long time per request is slow on any drive.
  - **It stays silent while the host's mirror resyncs, rebuilds or runs its scheduled check,** which the node exporter's md series show. Those load the drives for hours and are expected.
  - **Its `runbook_url` is a troubleshooting page of its own,** for a host's slow or saturated drives, which links to the dashboard, as [alerting.md](../../observability/alerting.md) and the dashboard guide say.
- **How the rule reaches a project:**
  - The rule files are a starter: `cli/internal/component/starters/lgtm-monitoring/hosts/`, copied into a cluster once, which then owns them (`cli/internal/component/component.go:36`).
  - A new project gets the rule from the starter. An existing one gets it only through a step in the unreleased snapshot of `autark8s update` ([release flow, section 6](../../../docs/contributing/release-flow.md#6-a-snapshot-for-autark8s-update)), with its frozen-content test.
  - The reference project and the fixture hold copies of the starter. No check compares them: they are kept the same by hand.
- **The guidance** is a new troubleshooting page: what healthy looks like on the dashboard and on the host, the causes seen, and the ways out. The slow CI page and the host storage page point to it, and so does the topology reference where a VM's placement is chosen. It says what the platform has today: put a control plane on drives it does not share with heavy writers, and give runners tmpfs.
- **Why the alert is on the drive, not on a VM's write time:** a saturated drive is the cause, and one alert per drive is one thing to act on. A VM's slow writes are a symptom that every VM on the drive shows at once. The clusters' `EtcdWalFsyncSlow` already catches the symptom for a control plane.
- **Out of scope: how a project's Grafana gets the platform's dashboards.** A project has no `dashboards/` folder, and the Git Sync runbook connects Grafana to a repository. That is the same for the capacity dashboard today.

## The live proof

The dev platform has no observability cluster: nobody has brought one up there, and a host's Alloy has had nowhere to write. So the proof uses a stand-in:

- a dev platform host, installed as an adopter's, with two VMs on the same drives;
- Mimir, Alertmanager and Grafana in containers, as a stand-in for the observability cluster: the host's Alloy writes to that Mimir, the rule file is loaded into its ruler, and the dashboard is imported into that Grafana by hand.

It proves the series, the queries, the rule and the dashboard. It does not prove the rule's path through Flux and the observability cluster's Alloy, which this work does not change.

## Iterations

### 1. See which VM loads a host's drives

- **Outcome:** an adopter is alerted when a host's drives stay saturated, sees on a dashboard which VM writes, and reads what to do about it.
- **Holds:**
  - the dashboard, and a link to it from the capacity dashboard;
  - the alert rule in the starter and its two copies, its threshold drawn on the dashboard, and the step in the unreleased snapshot that brings it to an existing project;
  - the new troubleshooting page, the pointers to it, and a `runbook_url` on `EtcdWalFsyncSlow` to the same page;
  - a release note that says `autark8s update` adds the rule;
  - the plan's close: the spike's facts move to `design/research/host-storage.md`, how the dashboard and the alert read the series to `design/observability/`, the ideas decided against to `design/not-doing.md`, the storage stack study is filed as a roadmap item, and this folder is removed.
- **Done when:**
  - on the live proof's setup, with one VM writing flat out, the alert fires and the dashboard names the writer and shows the drives' queue;
  - with the writer stopped, the alert clears;
  - with a check of the mirror started (`sync_action`) and no VM writing, the alert stays silent;
  - the troubleshooting steps were followed on that run, as written;
  - `autark8s update` on a project made at the last release adds the rule, and changes nothing on a second run;
  - these pass: `scripts/check-fixture --only alert-rules --only kustomize`, `autark8s-check --root . --checks scripts/check.d --only dashboards`, the same with `--only release-notes`, the snapshot's test, and a `diff` of the starter against its two copies.
- **Watch:**
  - The dev platform's drives are files on the workstation's own disk. A threshold tuned on them says nothing about an adopter's HDDs: choose it from what a queue means, and let the run confirm that it fires and clears.
  - Whether the node exporter in the hosts' Alloy reports a resync and a check as md states is not verified. If it does not, the builder comes back before choosing another way.
  - The dashboard guide's rules: the question and occasion in the description, a description per panel, the answer first. The busy share's panel says how to read it on NVMe.
  - `design/not-doing.md` gets four lines: weights, caps, scratch disks and libvirt's disk options in general, each with what would reopen it.
  - The new alert's `runbook_url` is `https://autark8s.org/docs/latest/<route>/`, as `alerting.md` asks. The four existing host rules link to github.com, and nothing pins either form to a release in a starter: that is [#772](https://github.com/a-h-i/autark8s/issues/772), and they are not changed here.

## Calls made without the user

1. One iteration, not two: the dashboard without the alert, or the guidance without either, has no outcome of its own.
2. A new dashboard, not more rows on the capacity one: it answers a different question, and the dashboard guide gives each question its own.
3. The alert is on a drive's time per request while requests queue, not on its busy share, its queue alone or a VM's slow writes.
4. No new exporter, collector or label on the hosts.
5. The storage stack study is not planned here: it becomes a roadmap item of its own.
6. How a project's Grafana gets the platform's dashboards is left as it is.

## Left to the builder

- The dashboard's file name and title, its panels and their queries.
- The alert's expression, threshold and duration.
- Which kind of snapshot step brings the rule, and whether the rule sits in an existing rule file or a new one.
- Which pages get which lines of guidance, within the pages named above.
