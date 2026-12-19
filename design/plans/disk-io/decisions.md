# Disk IO: decisions

## Scope

### Seeing and guidance, and no control

- **Decided (Ahmed, 2026-12-19):** the platform shows which VM loads a host's drives and how saturated they are, alerts on it, and says how to place VMs. It adds no setting that shares or limits a VM's disk IO.
- **Why:** on the storage stack every host has, the only control that works is a cap, and a cap is too heavy-handed. A weight shares the drives only under contention, which is the right tool, but weights do not hold through LUKS over an mdadm mirror with a bitmap ([findings.md](findings.md#weights)).
- **Rejected:**
  - Caps on a VM's disk IO: they hold a VM back while the drives are idle, and the number has to be guessed.
  - Changing every host's stack so that weights hold (no bitmap, dm-crypt without its workqueues): a host migration and a full resync after an unclean shutdown, on a result from emulated drives.
  - Exposing libvirt's disk options in general: no test for done, and some pairs of options make a VM that won't start.

### No scratch disks

- **Decided (the lead's reading of Ahmed's choice, 2026-12-19):** no data disk skips flushes.
- **Why:** a disk with `cache=unsafe` writes into the host's page cache, which then floods the drives: a neighbour's fsync took 17 to 97 seconds ([findings.md](findings.md#scratch-disks)). Runners on tmpfs get the same speed without that.
- **Rejected:** `cache=writeback`: it passes flushes on, and starved the neighbour the same way.

### Storage stacks are studied after this

- **Decided (Ahmed, 2026-12-19):** which storage stacks the platform offers under TopoLVM, and whether an adopter chooses between them, is a study of its own, after this plan.
- **Why:** sharing by weight depends on the stack, and so does what a slow drive can carry.

## The alert

### `DriveSaturated`, a warning

- **Decided (Ahmed, 2026-12-19):** the alert is named `DriveSaturated` and has the severity `warning`.
- **Why:** the name lands in adopters' rule files, where they silence and route by it. A saturated drive slows the VMs on it and breaks nothing by itself.

## The guidance

### A troubleshooting page of its own

- **Decided (Ahmed, 2026-12-19):** slow or saturated drives get their own troubleshooting page, and `DriveSaturated` and `EtcdWalFsyncSlow` both link to it.
- **Why:** each troubleshooting page covers one symptom. The host storage page is about storage that is missing or refused, not about load.
- **Rejected:** adding the guidance to the host storage page. A general page on a slow etcd: the only cause seen and understood is a slow drive.

## The live proof

### A stand-in for the observability cluster

- **Decided (Ahmed, 2026-12-19):** the live proof runs on a dev platform host whose Alloy writes to Mimir, Alertmanager and Grafana in containers, with the rule loaded into that Mimir and the dashboard imported by hand.
- **Why:** the dev platform has no observability cluster, and bringing one up is its own piece of work. The stand-in proves the series, the queries, the rule and the dashboard.
- **Rejected:** a full observability cluster on the dev platform first: it would prove the rule's path through Flux, which this work does not change.

## Documents

### Procedures come from live runs

- **Decided (Ahmed, 2026-12-18):** each procedure or troubleshooting step this work adds is written from a live run on the dev platform.
