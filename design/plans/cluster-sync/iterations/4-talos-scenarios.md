# 4 · Talos upgrade: scenarios

Status: approved 2027-01-02, by the line lead under the mandate in [#2249](https://github.com/a-h-i/autark8s/issues/2249)

`autark8s cluster sync` upgrades a cluster's Talos version and extensions one node at a time, inside the same plan as everything else sync changes. OpenTofu ignores `image` on `talos_machine` (`ignore_changes = [image]`), so sync alone upgrades running nodes while OpenTofu updates machine configurations and ISOs afterwards.

## Scenarios

### 1. A new Talos version on three control planes and a worker

Given a healthy cluster `ci` (`cp-1`, `cp-2`, `cp-3`, `worker-1`) on Talos `v1.14.9` and Kubernetes `v1.37.4`, with `talos_version` set to `v1.15.0`. When I run `autark8s cluster sync ci`, sync shows one plan and asks one question:

```text
ci: 3 changes

 1. etcd snapshot
 2. Talos v1.14.9 -> v1.15.0, one node at a time                                 after 1
      RESTARTS cp-1, cp-2, cp-3, worker-1
 3. Machines                                                                     after 2
      make host-1's Talos ISO again
      make host-2's Talos ISO again
      make host-3's Talos ISO again
      change the config of cp-1, cp-2, cp-3 and worker-1

What needs a step that fails is held, and the rest goes on.
```

When I say yes, sync saves one encrypted etcd snapshot and prints its path, upgrades `cp-1`, `cp-2`, `cp-3` in file order and then `worker-1` without draining, verifies each node's new image, new boot, Ready status, pods and disruption budgets before moving to the next, keeps etcd quorum and member IDs throughout, and updates configurations and ISOs in `Machines` without restarting any node. Sync exits 0, and the next `autark8s cluster sync ci` says `ci matches its topology: nothing changed`.

- **Workers alone:** no `etcd snapshot` step is planned.
- **With a Kubernetes upgrade:** Kubernetes runs after Talos and defers its dry run when it needs the newer Talos.
- **With `--drain` (off by default):** the list shows `drains each node before install` under the Talos step; sync removes only its own cordon and leaves an operator's cordon alone.
- **Command tests:** a Kubernetes upgrade alone gets a snapshot first. An existing workload fault appears before the question and does not block the rollout.
- **One or two control planes already present in the file, excluding additions:** the list shows `DOWNTIME: the API stops while each control plane reboots` and goes on once answered yes. Test growth from one to three. With three existing control planes but only two voters, refuse to restart either voter.

**Held by:** a command test, and live (below).

### 2. The CLI is killed during an install and during a reboot

Given `ci` upgrading from `v1.14.9` to `v1.15.0`:

- **Killed during an install:** when `cluster sync` is killed (`SIGKILL`) while the installer runs on `cp-1`, the next `autark8s cluster sync ci` lists `1. Talos: settle cp-1` before `2. etcd snapshot` (`after 1`), waits out the installer and finds `cp-1` still running `v1.14.9`. It snapshots, installs again without overlap, reboots, verifies `v1.15.0` and starts `cp-2`.
- **Killed during a reboot:** when that sync is killed (`SIGKILL`) while `cp-2` is rebooting and silent, the next sync lists `1. Talos: settle cp-2` before `2. etcd snapshot` (`after 1`), waits for `cp-2` before taking a snapshot, verifies `cp-2` without reinstalling it, leaves `cp-1` untouched (same boot), takes a snapshot for `cp-3`, and finishes `cp-3`, `worker-1` and `Machines`.
- **Ctrl-C:** no new node starts; sync releases its own cordon if it has not sent the reboot, and sync exits 130 with `not started` for what is left.
- **Command tests:** killed after Ready but before clearing the target, sync finishes checks and cleanup without reinstalling. With the Kubernetes API down, sync reports unknown intent, plans no Talos step and never says nothing changed.
- **Recovery test:** with a marked node to remake or start, sync skips Settle, snapshot and upgrades and runs Machines. It announces that it defers its cordons and the target of a node to start. It clears the target of a node to remake just before Machines. Adding a new worker alone keeps the upgrade.
- **Silent worker command test:** name silent `worker-1` before the question. When `worker-2` needs the upgrade, upgrade it first and stop at `worker-1` with Machines held. When no other node needs the upgrade, omit Talos and run Machines. Neither run reports a match.

**Held by:** a command test, and live (below).

### 3. The file is set back halfway

Given a `v1.14.7 -> v1.14.9` upgrade stopped after `cp-1` moved to `v1.14.9` and `cp-2` is stable on `v1.14.7` with an install of `v1.14.9` begun, while `cp-3` and `worker-1` are untouched on `v1.14.7`. When I set `talos_version` back to `v1.14.7` and run `autark8s cluster sync ci`, every node is stable and Ready so no settle step is listed:

```text
ci: 2 changes

 1. etcd snapshot
 2. Talos -> v1.14.7, one node at a time                                         after 1
      cp-1: v1.14.9 -> v1.14.7
      cp-2: install v1.14.7 again, an install of v1.14.9 was begun
      RESTARTS cp-1, cp-2

What needs a step that fails is held, and the rest goes on.
```

When I say yes, sync snapshots etcd, moves `cp-1` back to `v1.14.7`, and installs `v1.14.7` again on `cp-2` without touching `cp-3` or `worker-1`. `cp-2`'s unfinished-install marker stays until the reinstall is verified, so an interruption mid-reinstall cannot hide the changed boot slot on the next sync. Afterwards every node runs `v1.14.7`, and a fresh reboot of `cp-2` boots `v1.14.7`.

**Held by:** a command test, and live (below).

### 4. Changed extensions on an unchanged version

Given `ci` running `v1.15.0` with an official extension added to `extensions` and `talos_version` unchanged. When I run `autark8s cluster sync ci`, sync compares each node's running extensions against the file even when OpenTofu's plan is empty, lists `Talos v1.15.0 (new extensions), one node at a time` with `RESTARTS cp-1, cp-2, cp-3, worker-1`, registers the new schematic if needed, rolls one node at a time, and updates configurations and ISOs in `Machines`. Afterwards every node runs the new extensions and the next sync says nothing changed.

**Held by:** a command test, and live (below).

### 5. Stopped by etcd majority or a node that does not recover

Given `ci` upgrading `v1.14.9 -> v1.15.0` beside an independent file change and `Machines`:

- **No healthy majority without the node:** when `cp-3`'s etcd is unhealthy before `cp-2` starts, sync stops before touching `cp-2` and names `cp-3`.
- **Node does not return or never gets Ready:** when `cp-2` fails to come back or stays unready for 20 minutes, sync stops without starting `cp-3` or `worker-1`, keeps `cp-2`'s marker, holds `Machines` (and Kubernetes), lets `Files` and independent `DNS` go on, and exits 1 with the end on standard error:

```text
ci: 2 of 4 changes done

 1. done     etcd snapshot
               saved to ci-2027-01-02T07:00:00Z.snap.zst.age
 2. FAILED   Talos v1.14.9 -> v1.15.0, one node at a time
               cp-1 done; cp-2 came back but is not Ready; check the console of cp-2 on host-2
 3. done     Files: 1 written
 4. held     Machines, by 2

Commit the files, and push them once the machines are made: Flux applies what is pushed.
To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.
```

- **Command test after install:** lose a voter before reboot. Sync refuses the reboot, releases its cordon, keeps the target and warns that any reboot starts the new image.
- **Command test in rollout and Settle:** after node verification, let the separate workload wait expire. In Settle the fault was already visible before the question. Sync names the budgets, clears the target and stops. The next plan names the fault and a yes lets it proceed.
- A failed snapshot holds Talos, Kubernetes and `Machines`, while `Files` and independent `DNS` still go on.

**Held by:** a command test, and live (below).

### 6. A blocked drain stops before install and releases only sync's cordon

Given `ci` with a workload on `worker-1` whose disruption budget allows no disruptions, and `cp-3` already cordoned by the operator. When I run `autark8s cluster sync ci --drain`, each node is drained before install. When `worker-1`'s drain is blocked, sync installs nothing onto `worker-1` (no target marker is written and its boot slot stays on the old version), uncordons `worker-1`, leaves `cp-3` cordoned, holds `Machines`, names the blocked drain, and exits 1. Once the budget allows eviction, running sync again finishes.

**Held by:** a command test, and live (below).

### 7. Refused before the question

Given `ci` running Talos `v1.15.0` and Kubernetes `v1.37.4`:

- **Lower minor:** when `talos_version` is `v1.14.9` (whole cluster, or halfway through `v1.14.9 -> v1.15.0` after a node moved to `v1.15.0`), sync refuses before asking, changes nothing and exits 1. It tells the operator to set `talos_version` to `v1.15.0`. Where rolling back would not take etcd down a minor (running control planes use the same etcd minor as `v1.14.9`, or only workers moved), it also names `talosctl rollback` on the nodes that moved (one control plane at a time, if their previous boot slot still holds `v1.14.9`), then `autark8s cluster sync ci` again; sync never runs the rollback itself. After rolling back a node that had finished `v1.15.0`, the next sync finds nothing to do on it (a node rolled back with its install marker still open gets one reinstall of `v1.14.9` to clear it).
- **Silent first node:** set the file back to `v1.14.9` while `cp-1` reboots with a `v1.15.0` target. Refuse the lower minor even if every answering node runs `v1.14.9`. If the VM and system disk are gone, allow the rebuild and clear the target just before Machines after a yes. Starting the VM or keeping its disk still means refusal.
- **Unknown version or incompatible pairing:** when `talos_version` is unknown to this CLI (such as `v1.16.0`), the upgrade path is unsupported, or an intermediate or final `(Talos, Kubernetes)` pairing is incompatible, sync refuses before asking, changes nothing and exits 1, naming a newer CLI for an unknown version.

**Held by:** a command test for every refusal and both rollback-then-sync cases; live for rollback-then-sync below.

## Period record

One node at a time, quorum kept, and waiting for pods are judged from independent records of the period, not from the end state alone:

- **Control planes and quorum:** one host's HAProxy log for the three API servers (`:6443` `/readyz`, which checks the local control plane and each peer's `*_here` backend on one clock). Each control plane goes down at least once, never two at a time, with a gap wider than HAProxy's detection delay (measured by the trial); at least two of the three stay up throughout. Boot IDs prove a later sync did not reboot a node again.
- **Worker:** a timestamped ping of the worker from its host during the step; it must still answer after the last control plane became Ready, with a margin for the time a node goes on answering while it shuts down.
- **Waiting for pods:** the Kubernetes `Ready` times of pods tied to each node (such as DaemonSet pods) precede the next node going down. Kubernetes keeps only the last of these times, so the first live run records them, and they become a check only if they hold still. Until then the command tests alone hold this, and always for disruption budgets.
- **Integrity and control:** a missing, short or interrupted log fails the check. Rebooting two control planes together once on a throwaway cluster proves the check fails when overlap occurs.

## Live proof

Estimate **169 minutes** across two independent runs. Each builds three control planes and one worker (~34 GiB, 30 minutes) on Kubernetes `v1.37.4`. Splitting before the 20-minute timeout limits a late retry to about 85 minutes. The [harness](https://github.com/a-h-i/autark8s/pull/2518) owns interruptions and checks the period record. On the first run verify that `upgrade --no-reboot` leaves the old boot running until the separate reboot.

**Run A starts on `v1.14.7` (84 minutes including setup).**

1. **Set back (3, 12 min).** Upgrade to `v1.14.9`. Kill during `cp-2`'s install, set the file back and kill its reinstall once. Finish and reboot it to prove GRUB starts `v1.14.7`. Check unchanged boot IDs on `cp-3` and the worker.
2. **Interruptions (2, 16 min).** Retry the upgrade. Kill during `cp-1`'s install. Observe installer completion, snapshot, reinstall and reboot in order. Kill during `cp-2`'s reboot and resume. Check no further reboot of `cp-1` and unchanged member IDs.
3. **Majority and rollback (5 and 7, 10 min).** Set the file to `v1.15.0` and start sync. After planning, pause `cp-3` once `cp-1` is Ready on the new version while its pods recover. Trigger on the cluster or trace, never a timer. If the harness misses the roughly 30-second window, fail the row immediately and say so. Check sync clears the target on `cp-1`, names `cp-3`, refuses to touch `cp-2` and holds Machines. Resume `cp-3`, set the file back to `v1.14.9`, check the refusal, run the suggested rollback and verify a clean sync.
4. **Upgrade (1, 16 min).** Upgrade to `v1.15.0`. Check snapshot, versions, boots, member IDs, period record, no restart by Machines and a clean sync.

**Run B starts on `v1.15.0` (85 minutes including setup).**

5. **Extensions, drain and timeout (4, 6 and 5, 40 min).** Add `siderolabs/util-linux-tools`, cordon `cp-3`, change a file and protect one worker replica with `minAvailable: 1`. Run with `--drain`. Check upgraded control planes, preserved operator cordon, released worker cordon, Files done and Machines held. Reboot the worker to prove the old schematic. Remove the budget, retry and pause the rebooting worker for the full 20 minutes. Check the console advice. Resume and sync to verify extensions and a clean plan.
6. **Recreated control plane (1, 15 min).** With quorum on the other two, recreate a control plane under `ignore_changes`. Verify it boots the file's Talos and extensions, rejoins etcd and becomes Ready.

**Not shown live:** Scenario 7's pure compatibility/version refusals (no live behaviour beyond command tests), downtime with one or two existing control planes, a failing snapshot store, and a kernel panic loop (seen in [findings.md](../../cluster-versions/findings.md#when-a-talos-upgrade-fails-and-the-way-back)).

## Read one by one

1, 2, 3 and 5: a mistake in these can reboot two control planes together and break etcd quorum, lose track of an unfinished boot slot, or carry on into `Machines` while the cluster is unhealthy.
