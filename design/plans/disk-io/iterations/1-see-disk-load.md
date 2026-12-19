# Iteration 1: see which VM loads a host's drives

Status: approved 2026-12-19

The iteration's outcome, Holds, Done when and Watch are in [design.md](../design.md#1-see-which-vm-loads-a-hosts-drives). The decisions are in [decisions.md](../decisions.md), the facts in [findings.md](../findings.md). This page holds only what those don't.

## Read first

- `docs/contributing/dashboard-writing-guide.md`, `design/observability/alerting.md`, `design/observability/libvirt-exporter.md`.
- `docs/contributing/runbook-writing-guide.md` for the troubleshooting pages, `docs/contributing/release-flow.md` sections 2 and 6, `docs/contributing/live-proofs.md`.
- `dev-platform/README.md`: "Servers" and "The CLI".

## Files

| File                                                                                                                 | Change                                                                                                                                           |
| -------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `dashboards/hosts/disk-io.json`                                                                                      | New. Uid `host-disk-io`, the `host` variable and the `mimir-hosts` datasource as `capacity.json` has them.                                       |
| `dashboards/hosts/capacity.json`                                                                                     | A link to the new dashboard, beside the one to cluster capacity.                                                                                 |
| `cli/internal/component/starters/lgtm-monitoring/hosts/host.yaml`                                                    | The rule `DriveSaturated`, after `ArrayDegraded`: both read the node exporter.                                                                   |
| `examples/reference/…/lgtm/hosts/host.yaml`, `fixture-projects/forgejo/…/lgtm/hosts/host.yaml`                       | The same file, byte for byte.                                                                                                                    |
| `cli/internal/update/snapshot.go`, `cli/internal/update/snapshots/v0.2.0/`                                           | A `Merge` of each cluster's `configs/platform-monitoring/lgtm/hosts/host.yaml`, in the `v0.2.0` snapshot, as `mimirRules` does for `mimir.yaml`. |
| `kubernetes/configs/platform-monitoring/etcd.yaml`                                                                   | A `runbook_url` on `EtcdWalFsyncSlow`.                                                                                                           |
| `docs/troubleshooting/host-drives-slow.md`, `docs/troubleshooting/README.md`, `web-docs/nav.yaml`                    | The new page, its row in the index and its place on the website.                                                                                 |
| `docs/troubleshooting/host-storage.md`, `docs/troubleshooting/ci-jobs-slow-or-queued.md`, `docs/project/topology.md` | Pointers to it.                                                                                                                                  |
| `docs/releases/unreleased/<name>.yaml`                                                                               | The note.                                                                                                                                        |
| `design/observability/`, `design/research/host-storage.md`, `design/not-doing.md`, `design/README.md`                | The close.                                                                                                                                       |

## Steps, in build order

Each ends in a commit.

1. **The series, on a real host.** Bring up the live proof's setup (below) and read the series the dashboard and the rule need. Settle the two unverified facts before writing a query: which md state series this Alloy's node exporter gives during a check or a resync, and the labels on the libvirt block series after Alloy's relabel. Record what differs from `findings.md` there.
2. **The rule.** `DriveSaturated`, `warning`, in the starter's `host.yaml` and its two copies.
   - The signal is `rate(node_disk_io_time_weighted_seconds_total[…])` over the requests completed per drive, over 20 ms, with that rate over 2. Leave out `dm-*` and `md*` devices: a drive is alerted once, not again for each layer above it.
   - Silent while the host has an array in a resync, a recovery or a check.
   - `summary`, `description` with the host, the drive and the value, and `runbook_url: https://autark8s.org/docs/latest/<route of the new page>/`.
   - Passes `scripts/check-fixture --only alert-rules --only kustomize`.
3. **The update step.** A `Merge` of `host.yaml`, registered in `v0.2.0`, with the file as this release ships it and a base for each earlier release whose `host.yaml` differs. Its frozen-content test, as `lgtm_merge_test.go` has for the existing merges. Tests: a project from `v0.1.1` gets the rule; a second run changes nothing; a project whose `host.yaml` the adopter changed elsewhere keeps the change and gets the rule; a change the merge can't make stops the update.
4. **The dashboard,** built against the live setup, then exported to `dashboards/hosts/disk-io.json`.
   - Description: `The question: which VM is loading this host's drives, and are the drives keeping up?` and `Opened when: DriveSaturated fired, or CI jobs or a control plane on this host are slow.`
   - Top row: each drive's queue with the rule's threshold drawn, each drive's busy share with how to read it on NVMe in its description, and the VMs ranked by bytes written.
   - Below, per VM disk: bytes, requests, flushes per second, and the mean time of a write and of a flush.
   - Passes `autark8s-check --root . --checks scripts/check.d --only dashboards`.
5. **The guidance,** written while following it on the live setup.
   - `docs/troubleshooting/host-drives-slow.md`, "A host's drives are saturated, or the VMs on them write slowly": what healthy looks like on the dashboard and with `iostat` on the host, the causes seen (a VM writing flat out; a mirror's resync, rebuild or check), and the ways out the platform has. It links to the dashboard. Only causes seen on the live run or in #753 go in.
   - `host-storage.md`: a pointer under its mirror section, since a rebuild is one of the causes.
   - `ci-jobs-slow-or-queued.md`: a saturated host drive as a cause, with the pointer.
   - `topology.md`: where a VM's `storage_pool` is chosen, a line on not sharing a control plane's drives with heavy writers.
   - `EtcdWalFsyncSlow` gets a `runbook_url` to the same page, in the website form the `web-docs` check requires under `kubernetes/`.
6. **The live proof,** the three runs of "Done when". `autark8s update` on a throwaway project made at `v0.1.1` was not run: `chooseTarget` refuses a target GitHub does not list and hands a dev build off to the target's verified CLI (`cli/internal/update/update.go`), so no build can run the step before a v0.2.0 release or candidate exists; the merge is proven by tests with the real `Merge` and real git instead. The run on the first v0.2.0 release candidate closes it: `autark8s update --to v0.2.0-rc.N` on a project made at v0.1.1, then a second run that changes nothing. Screenshots of the dashboard and the alert go in the pull request's `## Before and after`.
7. **The note and the close.** The release note says `autark8s update` adds the alert to each cluster that has the `lgtm-monitoring` rules. Then the close, as design.md lists it, with the storage stack roadmap item's text shown to the lead before it is filed.

## The live proof's setup

- A dev platform host in a namespace of your own, on `gobag` or `barn`, installed as an adopter's, with a mirror of two drives, and two VMs whose disks are on that mirror. One writes flat out with `fio`; the other is idle.
- Mimir with its ruler, Alertmanager and Grafana in containers, reachable from the host. The host's Alloy ingest address points at that Mimir, in the tenant `hosts`.
- The rule file goes into that Mimir's ruler as it is in the starter. The dashboard is imported into that Grafana by hand, with a datasource whose uid is `mimir-hosts`.
- The host needs its ingest password like any host. Make it the way the project's docs say for an adopter; never write or print its value.

## What could bite

- **A host with no mirror** has no md series. The rule's "unless" must not make the alert impossible there: test the expression with the md series absent.
- **`device` names:** NVMe drives are `nvme0n1`, HDDs `sda`. The rule's device filter must keep both and drop partitions, `dm-*`, `md*`, `zram*` and `loop*`.
- **A VM's disk on a `dir` pool** (qcow2) has no `dm-N`. The dashboard's per-VM rows come from the libvirt series, which cover both.
- **The 60-second scrape:** a `rate` window under two scrapes is empty. Use `$__rate_interval` on the dashboard and at least `5m` in the rule.
- **The reference project** changes through `update` in the release flow. Its copy edited here must equal what the merge step produces from the previous release's file.

## Pull request

One, on `feat/disk-io-dashboard`, with `DO NOT MERGE` until its review ends. It starts from the plan's branch: rebase onto `main` once [#756](https://github.com/a-h-i/autark8s/pull/756) merges.

## Out of scope

IO control of any kind, the four existing host alerts' links ([#772](https://github.com/a-h-i/autark8s/issues/772)), how a project's Grafana gets dashboards, and SMR detection ([#757](https://github.com/a-h-i/autark8s/issues/757)).

## Decisions this plan makes

1. The rule sits in `hosts/host.yaml`, not in `drives.yaml` or a new file: `drives.yaml` is the smartctl exporter's, and one merged file is one update step.
2. The dashboard's uid is `host-disk-io` and its file `dashboards/hosts/disk-io.json`.
3. The alert covers physical drives only, not arrays or volumes.
4. `EtcdWalFsyncSlow` gets its `runbook_url` here, to the new page: a slow drive under the control plane's disk is the first cause to rule out. No general page on a slow etcd is written.
5. The new page is `docs/troubleshooting/host-drives-slow.md`.
