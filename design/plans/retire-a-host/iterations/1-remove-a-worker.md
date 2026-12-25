# Iteration 1: removing a worker

Status: approved 2026-12-24

## Decided (Ahmed, 2026-12-24)

**The push comes last.** The page goes: files and checks, commit, drain, the lists of scenario 2, `cluster sync`, the Node object deleted, push.

- **Reason:** TopoLVM cleans up when the Node object is deleted, and a push first can take away what it needs for that: the leaving worker's StorageClass, by which it finds the claims to delete, and with the cluster's last data disk its controller, which alone releases the Node object. The deletion could then hang.
- **Cost:** the VM is gone before the change is on `main`, and a project that merges by pull request applies from the branch. The reporter on [#184](https://github.com/a-h-i/autark8s/issues/184) merged first, on a real cluster. This order gets its first run here.
- **Neither order protects data.** The disk goes with the sync, so scenario 2 comes before it in both.

## Decided (lead, 2026-12-24)

**The live run has data disks,** the first run of TopoLVM on the dev platform. Reason: a lost volume is what this page must prevent, and without data disks scenarios 2 and 5 have no live proof. Cost: a third server, a second drive on it, and the set-up for both in the stage.

## Decided (Ahmed, 2026-12-25)

**Cordon, list and decide, and only then drain.** The page goes: files and checks, commit, cordon, the lists of scenario 2 and the reader's decision, drain, the claims and what is left deleted, `cluster sync`, the Node object deleted, push. It replaces "drain, the lists" in the order of 2026-12-24; the push still comes last.

- **Reason:** a pod with a TopoLVM volume can't move, because its volume is on this worker's disk: a drain only leaves it `Pending`. A reader with data to keep must move it while the app still runs, by the app's own means, so they decide before the drain. The cordon comes first so that no new claim chooses the worker after the lists were read.
- **Cost:** new pods no longer start on the worker while the reader moves data.
- **What the lists can't show is said at the lists,** not at the drain (scenario 6): that is where the reader decides about data.

## Outcome

An operator removes a worker from a cluster by following one page in `docs/procedures/`. Afterwards a `cluster sync` plans nothing, and no volume was lost that they did not agree to lose.

## Test levels

- **Live:** one run on the dev platform, for what Kubernetes, TopoLVM, Talos and OpenTofu do.
- **Script:** a judgement on text, fed output recorded from that run.
- **Review:** the page's text, where no command can tell.

A **stop** means: answer no, change nothing more, and ask for help.

## The scenarios

**1. The worker is gone, and the rest of the cluster is as it was.**

- **Given** a cluster with two workers, each with a data disk, and one of them alone on its host
- **When** the reader follows the page to its end for that one
- **Then** its pods run on the other worker, `kubectl get nodes` lists only the other nodes, all `Ready`, every Flux layer is Ready, the host has no VM or volume of the cluster, and `cluster sync` says that nothing changed.
- **Test: live.** How a drain, TopoLVM's finalizer and the destroy act on a worker is not our code. The `move` stage showed the destroy for a control plane without a data disk.

**2. Only the volumes the reader gave up are lost.**

- **Given** a volume on each worker, and the leaving one cordoned, its pods still running
- **When** the reader lists what is on the leaving worker and decides, before the drain, and after it deletes what they gave up and lists again, before the sync:
  - volumes tied to the node;
  - claims, in every namespace, whose selected node it is and whose class is TopoLVM's, bound or not;
  - TopoLVM's own records of volumes on the node (LogicalVolumes)
- **Then** the page doesn't go on while one is listed, or while a list is incomplete. For each, the reader moves the data or agrees to lose it and deletes the claim, and the volume where its class keeps it: which one is theirs to decide. Then they list again. At the end the other worker's volume is still mounted, with its file, though its lvmd was replaced and the leaving worker's StorageClass is gone.
- **Why lists of its own:** `cluster sync` names the disk it deletes, not the claims on it. And deleting a Node object makes TopoLVM delete those claims and records without asking, also ones with no volume.
- **The page doesn't point to sync's warning about TopoLVM volumes.** Sync gives it only while the project's files still list TopoLVM. After `--files-only` took that out, the next sync says nothing.
- **Test: live,** in the same run: the lists stop the run, the claim is deleted, and the run goes on.
- **Test: script,** on the recorded lists:
  - stops: a volume on the leaving worker, a pending claim that selected it, a LogicalVolume with no volume, a list that fails or is cut short;
  - goes on: all empty, volumes only on the other worker, and a cluster without TopoLVM, which has no LogicalVolumes to list.

**3. The reader answers yes only to the leaving worker's own resources.**

- **Given** the plan `cluster sync` shows
- **When** it deletes the worker's domain, system disk, data disks, config ISO and Talos machine, and changes `terraform_data.vms` in place
- **Then** the answer is yes. The host's way-out network and Talos ISO go too when no other VM of the cluster is on that host. Anything else is a stop: another node's domain or volume, a control plane, `talos_cluster`, DNS, a resource created or replaced, or an expected line missing.
- **Test: script,** on the recorded plan, and on copies with one line added, changed or removed.

**4. A default StorageClass that only the leaving worker offered is found before anything is deleted.**

- **Given** the project's patch that makes that class the default
- **When** the reader has edited the topology, written the files with `--files-only` and run the checks
- **Then** the `kustomize` check fails and names the class, and the page says to give the cluster another default first.
- **Test: review** of the order: files and checks, then the drain. The check exists. Tried by hand on a copy of `fixture-projects/forgejo`: `no matches for Id StorageClass.v1.storage.k8s.io/nvme-encrypted`.

**5. The Node object goes after its VM and before the push.** Nothing else deletes it.

- **Given** the sync has deleted the VM, and the Node object still has TopoLVM's finalizer
- **When** the reader deletes the Node object
- **Then** the deletion ends, and only then is the change pushed. If it stalls, that is a stop: the change isn't pushed.
- **Test: live,** in the same run: the finalizer is there before the deletion, or the run fails, and the Node object is gone after it.
- **Test: review** of the order, and of the stop.

**6. The reader knows what a step back restores, and what it doesn't.**

- **Given** a drain that doesn't finish, or a doubt, before the sync
- **When** the reader stops
- **Then** the page says how to go back: `kubectl uncordon` lets pods run there again, and reverting the topology edit and the generated files restores the project. Neither brings back data: count a deleted claim's data as lost, and what the drain discarded.
- **Before the first loss** the page says so where it happens. A claim is deleted only once the reader has agreed to lose its data. One line at the drain says that it discards `emptyDir` data. One line at the lists says that data on a `hostPath` is in none of them: look and decide.
- **Test: review.**

**7. A reader with another case is sent away at the top.** A control plane goes to [move-a-control-plane.md](../../../../docs/runbooks/move-a-control-plane.md). A host that doesn't answer is a stop. The host stays in `hosts`.

- **Test: review.**

## The live run

One new stage, one run, no live break: the failing cases of 2 and 3 are script tests, and the checks of nodes, Flux, host and settled sync are those of `move`, which have their breaks.

- **Servers:** three, of 8, 16 and 8 GiB: the control plane, the worker that stays, the worker that leaves. The small project has one worker and its control plane takes no ordinary pods, so a drain there has nowhere to go.
- **Disks:** the two data disks have different names and drive types, so that a class goes and the lvmd of the staying worker is replaced. The name of the leaving worker's disk sorts first, which is what moves the other lvmd.
- **Estimated:** 34 GiB of memory, as `lost3`, and 45 to 60 minutes.
- **Kept for iteration 2:** the leaving worker is alone on its host, so the same stage can go on to take the host out of `hosts`.

## What was checked, and how

- **TopoLVM and the Node object:** read in the source of the pinned chart, 17.4.0 (TopoLVM 0.43.0), not run. `topolvm-node` adds the finalizer `topolvm.io/node` (`internal/runners/metrics_exporter.go`). On deletion the controller deletes the claims that selected the node and have a TopoLVM class, then the node's LogicalVolumes, and then takes the finalizer off (`internal/controller/node_controller.go`). The chart leaves this on, and so do we. A second reader found the same. That the deletion hangs without the controller is inferred, not seen.
- **Sync's warning:** `cluster sync` lists TopoLVM's volumes only when the files still list TopoLVM and the topology has no data disk (`cli/internal/entail/entail.go`, `RemovesTopoLVM`).
- **The class and the lvmd:** rendered on the same copy of the fixture. The class is gone, and the staying worker's lvmd goes from the second in the list to the first. The chart names its DaemonSets by that order.
- **The dev platform:** the small project has no data disk, and no stage uses TopoLVM (searched `tests/e2e`, `fixture-projects/small` and `dev-platform`). A server can have several drives of type `nvme`, `ssd` or `hdd` (`dev-platform/server.schema.json`). That TopoLVM runs there is likely, and not tried.

## What no run here shows

- **The cluster's last data disk leaving,** when TopoLVM goes with it. The page's order is meant to be safe for it: the run has two data disks and can't show it.
- **Exclusive CPUs.** They are given out in order of VM name on each host. Removing a worker can so change another VM of the cluster on that host, and the plan then updates its domain, which shuts it down. Read in `tofu/modules/topology/main.tf`, not planned. Scenario 3 makes it a stop.
- **Real apps:** a disruption budget that blocks the drain, a replica that needs its own node, a database that moves.
- **Data the lists can't show:** a `hostPath`, also through a hand-made volume with no node affinity.
