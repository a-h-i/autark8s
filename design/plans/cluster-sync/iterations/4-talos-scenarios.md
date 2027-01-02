# 4 · Talos upgrade: scenarios

Status: approved 2027-01-02, by the line lead under the mandate in [#2249](https://github.com/a-h-i/autark8s/issues/2249)

`autark8s cluster sync` upgrades a cluster's Talos version and extensions one node at a time, inside the same plan as everything else sync changes. OpenTofu ignores `image` on `talos_machine` (`ignore_changes = [image]`), so sync alone upgrades running nodes while OpenTofu updates the install and config ISOs afterwards.

## Scenarios

### 1. A new Talos version on three control planes and a worker

Given a healthy cluster `ci` (`cp-1`, `cp-2`, `cp-3`, `worker-1`) on Talos `v1.14.9` and Kubernetes `v1.37.4`, with `talos_version` set to `v1.15.0`. When I run `autark8s cluster sync ci`, sync shows one plan and asks one question:

```text
ci: 3 changes

 1. etcd snapshot
 2. Talos v1.14.9 -> v1.15.0, one node at a time                                 after 1
      RESTARTS cp-1, cp-2, cp-3, worker-1
 3. Machines                                                                     after 2
      replace the Talos ISO on host-1, host-2, host-3
      replace the config ISO of cp-1, cp-2, cp-3 and worker-1

What needs a step that fails is held, and the rest goes on.
```

When I say yes, sync saves one encrypted etcd snapshot and prints its path, upgrades `cp-1`, `cp-2`, `cp-3` in file order and then `worker-1` without draining, verifies each node's new image, new boot, Ready status, pods and disruption budgets before moving to the next, keeps etcd quorum and member IDs throughout, and updates the ISOs in `Machines` without restarting any node. Sync exits 0, and the next `autark8s cluster sync ci` says `ci matches its topology: nothing changed`.

- **Workers alone:** no `etcd snapshot` step is planned.
- **With a Kubernetes upgrade:** Kubernetes runs after Talos and defers its dry run when it needs the newer Talos.
- **With `--drain` (off by default):** the list shows `drains each node before install` under the Talos step; sync removes only its own cordon and leaves an operator's cordon alone.
- **One or two control planes:** the list shows `DOWNTIME: the API stops while each control plane reboots` and goes on once answered yes.

**Held by:** a command test, and live (below).

### 2. The CLI is killed during an install and during a reboot

Given `ci` upgrading from `v1.14.9` to `v1.15.0`:

- **Killed during an install:** when `cluster sync` is killed (`SIGKILL`) while the installer runs on `cp-1`, the next `autark8s cluster sync ci` lists `1. Talos: settle cp-1` before `2. etcd snapshot` (`after 1`), waits out the running installer without starting a second install on `cp-1`, verifies `cp-1` on `v1.15.0`, takes a snapshot, and starts `cp-2`.
- **Killed during a reboot:** when that sync is killed (`SIGKILL`) while `cp-2` is rebooting and silent, the next sync lists `1. Talos: settle cp-2` before `2. etcd snapshot` (`after 1`), waits for `cp-2` before taking a snapshot, verifies `cp-2` without reinstalling it, leaves `cp-1` untouched (same boot), takes a snapshot for `cp-3`, and finishes `cp-3`, `worker-1` and `Machines`.
- **Ctrl-C:** no new node starts; any sync cordon whose install had not started is released, and sync exits 130 with `not started` for what is left.

**Held by:** a command test, and live (below).

### 3. The file is set back halfway

Given a `v1.14.7 -> v1.14.9` upgrade stopped after `cp-1` moved to `v1.14.9` and `cp-2` is stable on `v1.14.7` with an install of `v1.14.9` begun, while `cp-3` and `worker-1` are untouched on `v1.14.7`. When I set `talos_version` back to `v1.14.7` and run `autark8s cluster sync ci`, every node is stable and Ready so no settle step is listed:

```text
ci: 3 changes

 1. etcd snapshot
 2. Talos -> v1.14.7, one node at a time                                         after 1
      cp-1: v1.14.9 -> v1.14.7
      cp-2: install v1.14.7 again, an install of v1.14.9 was begun
      RESTARTS cp-1, cp-2
 3. Machines                                                                     after 2
      replace the Talos ISO on host-1, host-2, host-3
      replace the config ISO of cp-1, cp-2, cp-3 and worker-1

What needs a step that fails is held, and the rest goes on.
```

When I say yes, sync snapshots etcd, moves `cp-1` back to `v1.14.7`, and installs `v1.14.7` again on `cp-2` without touching `cp-3` or `worker-1`. `cp-2`'s unfinished-install marker stays until the reinstall is verified, so an interruption mid-reinstall cannot hide the changed boot slot on the next sync. Afterwards every node runs `v1.14.7`, and a fresh reboot of `cp-2` boots `v1.14.7`.

**Held by:** a command test, and live (below).

### 4. Changed extensions on an unchanged version

Given `ci` running `v1.15.0` with an official extension added to `extensions` and `talos_version` unchanged. When I run `autark8s cluster sync ci`, sync compares each node's running extensions against the file even when OpenTofu's plan is empty, lists `Talos v1.15.0 (new extensions), one node at a time` with `RESTARTS cp-1, cp-2, cp-3, worker-1`, registers the new schematic if needed, rolls one node at a time, and updates the ISOs in `Machines`. Afterwards every node runs the new extensions and the next sync says nothing changed.

**Held by:** a command test, and live (below).

### 5. Stopped by etcd majority or a node that does not recover

Given `ci` upgrading `v1.14.9 -> v1.15.0` beside an independent file change and `Machines`:

- **No healthy majority without the node:** when `cp-3`'s etcd is unhealthy before `cp-2` starts, sync stops before touching `cp-2` and names `cp-3`.
- **Node does not return or never gets Ready:** when `cp-2` fails to come back or stays unready, sync stops without starting `cp-3` or `worker-1`, keeps `cp-2`'s marker, holds `Machines` (and Kubernetes), lets `Files` and independent `DNS` go on, and exits 1 with the end on standard error:

```text
ci: 2 of 4 changes done

 1. done     etcd snapshot
               saved to ci-2027-01-02T07-00-00Z.snap.zst.age
 2. FAILED   Talos v1.14.9 -> v1.15.0, one node at a time
               cp-1 done; cp-2 came back but is not Ready; check the console of cp-2 on host-2
 3. done     Files: 1 written
 4. held     Machines, by 2

Commit the files, and push them once the machines are made: Flux applies what is pushed.
To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.
```

- A failed snapshot holds Talos, Kubernetes and `Machines`, while `Files` and independent `DNS` still go on.

**Held by:** a command test, and live (below).

### 6. A blocked drain stops before install and releases only sync's cordon

Given `ci` with a workload on `worker-1` whose disruption budget allows no disruptions, and `cp-3` already cordoned by the operator. When I run `autark8s cluster sync ci --drain`, each node is drained before install. When `worker-1`'s drain is blocked, sync installs nothing onto `worker-1` (no target marker is written and its boot slot stays on the old version), uncordons `worker-1`, leaves `cp-3` cordoned, holds `Machines`, names the blocked drain, and exits 1. Once the budget allows eviction, running sync again finishes.

**Held by:** a command test, and live (below).

### 7. Refused before the question

Given `ci` running Talos `v1.15.0` and Kubernetes `v1.37.4`:

- **Lower minor:** when `talos_version` is `v1.14.9` (whole cluster, or halfway through `v1.14.9 -> v1.15.0` after a node moved to `v1.15.0`), sync refuses before asking, changes nothing and exits 1. It tells the operator to set `talos_version` to `v1.15.0`. Where rolling back would not take etcd down a minor (running control planes use the same etcd minor as `v1.14.9`, or only workers moved), it also names `talosctl rollback` on the nodes that moved (one control plane at a time, if their previous boot slot still holds `v1.14.9`), then `autark8s cluster sync ci` again; sync never runs the rollback itself. After rolling back a node that had finished `v1.15.0`, the next sync finds nothing to do on it (a node rolled back with its install marker still open gets one reinstall of `v1.14.9` to clear it).
- **Unknown version or incompatible pairing:** when `talos_version` is unknown to this CLI (such as `v1.16.0`), the upgrade path is unsupported, or an intermediate or final `(Talos, Kubernetes)` pairing is incompatible, sync refuses before asking, changes nothing and exits 1, naming a newer CLI for an unknown version.

**Held by:** a command test for every refusal and both rollback-then-sync cases; live for rollback-then-sync below.

## Period record

One node at a time, quorum kept, and waiting for pods are judged from independent records of the period, not from the end state alone:

- **Control planes and quorum:** one host's HAProxy log for the three API servers (`:6443` `/readyz`, which checks the local control plane and each peer's `*_here` backend on one clock). Each control plane goes down at least once, never two at a time, with a gap wider than HAProxy's detection delay (measured by the trial); at least two of the three stay up throughout. Boot IDs prove a later sync did not reboot a node again.
- **Worker:** a timestamped ping of the worker from its host during the step; it must still answer after the last control plane became Ready, with a margin for the time a node goes on answering while it shuts down.
- **Waiting for pods:** the Kubernetes `Ready` times of pods tied to each node (such as DaemonSet pods) precede the next node going down. Kubernetes keeps only the last of these times, so the first live run records them, and they become a check only if they hold still. Until then the command tests alone hold this, and always for disruption budgets.
- **Integrity and control:** a missing, short or interrupted log fails the check. Rebooting two control planes together once on a throwaway cluster proves the check fails when overlap occurs.

## Live proof

**One three-control-plane, one-worker cluster (~34 GiB) built at Talos `v1.14.7` and Kubernetes `v1.37.4` carries all live proofs in ~85–90 minutes** (~30 min cluster build + ~55–60 min of steps, saving a second 30 min build; if that is too long to retry after a late failure, split into two ~55 min runs at `v1.14.7` and `v1.14.9`). The Go harness ([PR #2518](https://github.com/a-h-i/autark8s/pull/2518)) owns interrupted commands and checks the period record.

| Order | Scenario            | Run and fault to make                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Est.    |
| ----- | ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| 1     | 3                   | `v1.14.7 -> v1.14.9`, kill after `cp-1` finishes and `cp-2` begins install; set file back to `v1.14.7`; kill `cp-2`'s reinstall once; finish on next sync; confirm `cp-3` and `worker-1` kept boot IDs; reboot `cp-2` once to prove GRUB boots `v1.14.7`.                                                                                                                                                                                                                                                                                                                                                                     | ~10 min |
| 2     | 2                   | `v1.14.7 -> v1.14.9`: harness sends `SIGKILL` during `cp-1`'s install, runs sync again, sends `SIGKILL` while `cp-2` is rebooting/silent, runs sync a third time; confirm `cp-1`'s boot ID stayed unchanged on later syncs and all etcd member IDs are unchanged.                                                                                                                                                                                                                                                                                                                                                             | ~12 min |
| 3     | 7 (rollback)        | Bump to `v1.15.0`, stop after `cp-1` finishes; set file back to `v1.14.9` and confirm refusal names `talosctl rollback`; run `talosctl rollback` on `cp-1`; confirm next sync finds nothing to do.                                                                                                                                                                                                                                                                                                                                                                                                                            | ~4 min  |
| 4     | 5 (majority) + 1    | Bump to `v1.15.0`: pause `cp-3` and confirm sync refuses to touch `cp-1` and holds `Machines`; resume `cp-3`, run clean uninterrupted `v1.14.9 -> v1.15.0`, checking versions, boot IDs, etcd member IDs, valid snapshot, `Machines` restarting nothing, clean follow-up sync, and the period record.                                                                                                                                                                                                                                                                                                                         | ~12 min |
| 5     | 4 + 6 + 5 (unready) | On `v1.15.0`, add an official extension (`siderolabs/util-linux-tools`), cordon `cp-3` as operator, add a 1-replica `minAvailable: 1` PDB on `worker-1` and an independent file change. Run `sync --drain`: `cp-1..3` move (`cp-3` stays cordoned), `worker-1` stops on blocked drain before install and is uncordoned, `Files` writes, `Machines` is held; reboot `worker-1` to prove old schematic. Remove PDB, run `sync --drain` and pause `worker-1` during reboot to trigger the unready timeout naming the console; resume `worker-1` and run sync to finish and verify every node's extensions and a clean next sync. | ~18 min |

**Not shown live:** Scenario 7's pure compatibility/version refusals (no live behaviour beyond command tests), 1–2 voter downtime, a failing snapshot store, and a kernel panic loop (seen in [findings.md](../../cluster-versions/findings.md#when-a-talos-upgrade-fails-and-the-way-back)).

## Read one by one

1, 2, 3 and 5: a mistake in these can reboot two control planes together and break etcd quorum, lose track of an unfinished boot slot, or carry on into `Machines` while the cluster is unhealthy.
