# Iteration 1: removing a worker

Status: draft

## To decide (Ahmed)

**1. Does the push come last?** The page would go: files and checks, commit, `cluster sync`, the Node object, push. The reporter on [#184](https://github.com/a-h-i/autark8s/issues/184) merged first and applied after.

- **Recommended: last.** Once Flux has the change, TopoLVM leaves the node. From then on nothing on the node deletes a volume there. If the node had the cluster's last data disk, TopoLVM's controller goes too, and `kubectl delete node` should then hang on the finalizer TopoLVM put on the node.
- **Cost:** the VM is gone before the change is on `main`, and a project that merges by pull request applies from the branch. The reporter's order is the one that ran on a real cluster. Ours gets its first run here.

**2. May the live run have data disks?** It would be the first run of TopoLVM on the dev platform.

- **Recommended: yes.** A lost volume is what this page must prevent, and scenario 2 has no live proof without it.
- **Cost:** a third server, a second drive on it, and the set-up for both in the stage. Without data disks the run shows only the drain, the VM and the Node object.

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

- **Given** a volume on each worker
- **When** the reader lists the volumes on the leaving worker
- **Then** the page doesn't go on while one is listed. The reader moves its data or deletes its claim: which one is theirs to decide. At the end the other worker's volume is still mounted, with its file, though its lvmd was replaced and the leaving worker's StorageClass is gone.
- **Why a list of its own:** `cluster sync` names the disk it deletes, not the claims on it. And deleting a Node object makes TopoLVM delete the claims on that node, without asking.
- **Test: live,** in the same run: the list stops the run, the claim is deleted, and the run goes on.
- **Test: script,** on the recorded list: a volume on the leaving worker, only on the other one, none at all, and a command that fails, which is a stop.

**3. The reader answers yes only to the leaving worker's own resources.**

- **Given** the plan `cluster sync` shows
- **When** it deletes the worker's domain, system disk, data disks, config ISO and Talos machine, and changes `terraform_data.vms` in place
- **Then** the answer is yes. The host's way-out network and Talos ISO go too when no other VM of the cluster is on that host. Anything else is a stop: another node's domain or volume, a control plane, `talos_cluster`, DNS, a resource created or replaced, or an expected line missing.
- **Test: script,** on the recorded plan, and on copies with one line added, changed or removed.

**4. A default StorageClass that only the leaving worker offered is found before anything is deleted.**

- **Given** the project's patch that makes that class the default
- **When** the reader has edited the topology, written the files with `--files-only` and run the checks
- **Then** the `kustomize` check fails and names the class, and the page says to give the cluster another default first.
- **Test: review** of the order: files and checks, then the sync. The check exists. Tried by hand on a copy of `fixture-projects/forgejo`: `no matches for Id StorageClass.v1.storage.k8s.io/nvme-encrypted`.

**5. The Node object goes after its VM and before the push.** Nothing else deletes it.

- **Given** the sync has deleted the VM
- **When** the reader deletes the Node object
- **Then** the command ends, and only then is the change pushed.
- **Test: review** of the order. That the command ends is part of the live run of 1.

**6. Until the sync, the reader can turn back.**

- **Given** a drain that doesn't finish, or a doubt
- **When** the reader stops
- **Then** the page says how: `kubectl uncordon`, and the topology edit reverted. It also says which step is the first that can't be undone.
- **Test: review.** `cordon` and `uncordon` do what Kubernetes documents.

**7. A reader with another case is sent away at the top.** A control plane goes to [move-a-control-plane.md](../../../../docs/runbooks/move-a-control-plane.md). A host that doesn't answer is a stop. The host stays in `hosts`.

- **Test: review.**

## The live run

One new stage, one run, no live break: the failing cases of 2 and 3 are script tests, and the checks of nodes, Flux, host and settled sync are those of `move`, which have their breaks.

- **Servers:** three, of 8, 16 and 8 GiB: the control plane, the worker that stays, the worker that leaves. The small project has one worker and its control plane takes no ordinary pods, so a drain there has nowhere to go.
- **Disks:** the two data disks have different names and drive types, so that a class goes and the lvmd of the staying worker is replaced. The name of the leaving worker's disk sorts first, which is what moves the other lvmd.
- **Estimated:** 34 GiB of memory, as `lost3`, and 45 to 60 minutes.
- **Kept for iteration 2:** the leaving worker is alone on its host, so the same stage can go on to take the host out of `hosts`.

## What was checked, and how

- **TopoLVM and the Node object:** read in the source of the pinned chart, 17.4.0 (TopoLVM 0.43.0), not run. `topolvm-node` adds the finalizer `topolvm.io/node` (`internal/runners/metrics_exporter.go`). On deletion the controller deletes the node's claims and then takes the finalizer off (`internal/controller/node_controller.go`). The chart leaves this on, and so do we. That the command hangs without the controller is inferred from this.
- **The class and the lvmd:** rendered on the same copy of the fixture. The class is gone, and the staying worker's lvmd goes from the second in the list to the first. The chart names its DaemonSets by that order.
- **The dev platform:** the small project has no data disk, and no stage uses TopoLVM (searched `tests/e2e`, `fixture-projects/small` and `dev-platform`). A server can have several drives of type `nvme`, `ssd` or `hdd` (`dev-platform/server.schema.json`). That TopoLVM runs there is likely, and not tried.

## What no run here shows

- **The cluster's last data disk leaving,** when TopoLVM goes with it. `cluster sync` names that, which `TestSyncRemovesTopoLVMWithTheLastDataDisk` holds. The page's order is meant to be safe for it.
- **Exclusive CPUs.** They are given out in order of VM name on each host. Removing a worker can so change another VM of the cluster on that host, and the plan then updates its domain, which shuts it down. Read in `tofu/modules/topology/main.tf`, not planned. Scenario 3 makes it a stop.
- **Real apps:** a disruption budget that blocks the drain, a replica that needs its own node, a database that moves.
- **A volume with no node affinity,** such as a hand-made `hostPath` one: the list by node can't show it.
