# Iteration 3b: quorum lost

Status: draft, waits for Ahmed

An operator whose cluster lost most or all of its control planes gets it back from the published pages, or is stopped before a step that could cost data. The rows are in [tracking.md](../tracking.md#iteration-3b-quorum-lost). Nothing is built before Ahmed's yes, and nothing before [#1054](https://github.com/a-h-i/autark8s/pull/1054) and [#1081](https://github.com/a-h-i/autark8s/pull/1081) have merged.

- **The restore page:** `restore-etcd-after-quorum-is-lost`.
- **The two recovery pages:** `recover-every-control-plane-with-a-snapshot` and `recover-every-control-plane-without-a-snapshot`.
- **The survivor:** the control plane that still runs when the others are lost.
- **Out for good:** a lost control plane that can't come back by itself, not even after its host reboots. Either its host answers and shows neither its VM nor its system disk, or a person has confirmed that its host is switched off and stays off. No answer is never enough, and neither is a VM that is shut off.
- **Break:** what the stage does wrong on purpose, to show that a judgement can fail. **Refusal:** a situation in which the page must stop the reader. The stage judges what the page's check names, and that nothing changed.

**Read one by one:** 1, 2, 4, 6, 7, 12, 16 and 17. In each, a wrong step loses data or splits the cluster. The numbers are those of the first review; 16 and 17 came from it.

## Choices for Ahmed

The scenarios are written for the recommended answers. **Pending Ahmed** marks each one that depends on them.

### 1. A lost control plane's VM or disk still exists and can't be started

- **Recommended: the page stops, keeps the disks and sends the reader to ask for help.** That disk may hold writes the survivor lacks: nobody has checked whether a survivor can lag, or how to tell which disk is newest. Removing it has never been run as an operator's step. Cost: this reader has no path yet.
- **Alternative, the author's first pick: the operator removes the VM and its disk by hand,** once the survivor's snapshot is safe. The reader gets a cluster back that night. Cost: it may destroy the only newer copy.
- **Not run, and could replace both later:** setting the old disk aside under another name, so that nothing is destroyed.

### 2. A dead host whose disks can't be read

- **Recommended: the reader goes on, once a person has confirmed that the host is off and stays off.** Recovering the survivor touches nothing on that host, so its disks are kept. The page says that they may hold later writes, and not to wipe them until the cluster has been checked.
- **Alternative: stop here too,** as in choice 1. Cost: two dead hosts then have no path, although a dead host is to be covered ([decisions.md](../decisions.md#a-host-that-no-longer-answers-is-covered)).

### 3. Which control plane is recovered when all three are lost

- **Recommended: the first by name.** `cluster kubeconfig` asks that one ([#1061](https://github.com/a-h-i/autark8s/issues/1061)).
- **Alternative:** any of them, with a longer kubeconfig step.

### 4. The author of these scenarios also builds them

- **Recommended: accept it.** The way we work advises against it, but the author ran these recoveries by hand, though not the refusals. A reviewer from another model family reads the scenarios before the yes, and each stage's judgements against the approved text. Nothing else enforces it.
- **Alternative:** another worker builds.

## Before anything is wiped

Proven by a new stage, `quorum`, on three control planes. It loses two, one of them the first by name.

**16. Control planes that can be started are started.**

- **Given** two of three control planes shut off, with their disks whole,
- **when** the operator starts their VMs,
- **then** the original quorum returns with nothing wiped: the same three members as before, each answering and naming the same leader, and an object made just before the loss is there.
- **Break:** one of the two is not started; the check for three answering members fails.

**1. The snapshot comes before anything else.**

- **Given** two control planes out for good, and a survivor that has not restarted since,
- **when** the operator follows step 1 of the restore page,
- **then** the survivor says that etcd has no leader, and a new snapshot of it is on their machine, with the hash, revision and key count that the command printed. Nothing in the cluster has changed. The page says not to restart the survivor before this.
- **Break:** no snapshot is taken, into a folder that holds none; the page's check says stop, and the survivor's etcd data is still there.

**2. A lost control plane that could come back stops the reader.** Pending Ahmed, choice 1.

- **Given** a lost control plane that is not out for good,
- **when** the operator reaches the gate before the wipe,
- **then** the page's check names it, and nothing is wiped. They are sent to start it (16). When it can't be started, they keep its disks and ask for help.
- **Refusals:** a VM that is shut off; a VM that is gone while its system disk is left; a host that does not answer.
- **Passes:** in the run of scenario 3, where both are out for good.

## One control plane survives

Proven by the same stage, after both lost control planes are out for good.

**3. The survivor is recovered.**

- **Given** the snapshot of scenario 1 and the gate of scenario 2 passed,
- **when** the operator wipes the survivor's etcd and recovers it from the snapshot,
- **then** etcd has one member, the survivor, and the API answers with a kubeconfig that did not come from a lost control plane. Each of these holds:
  - an object made just before the loss is there, and a Secret has its value;
  - a volume claim is bound, and its file has its content;
  - a pod on the worker that writes the time every second has no gap longer than five seconds.
- **Breaks:** the recovery is skipped; the object is never made; the Secret gets another value; the file is removed; the worker is paused for half a minute.

**4. Sync makes the lost ones new, and starts no old one.**

- **Given** the recovered survivor,
- **when** the operator runs `cluster sync` and reads its plan,
- **then** the page has them answer yes only when each lost control plane gets both a new VM and a new system disk. Afterwards:
  - exactly the three expected members vote, each answers when asked by itself, and all name the same leader;
  - every node is `Ready`, and a pod made now starts on the worker;
  - a second sync changes nothing. The page says that this alone does not show a healthy cluster.
- **Refusals, on plans that are never applied:** one that starts an existing VM; one that makes a VM for a disk that is still there; one that creates or replaces `talos_cluster`. The first two are read in the situations of scenario 2.
- **Breaks:** a new control plane is paused just before the members are asked; the worker is paused just before the new pod; the topology is changed before the second sync.

**11. A snapshot just taken from the survivor needs no restart of the kubelet or Cilium.**

- **Given** the recovery of scenario 3, with neither restarted,
- **when** a new pod is made on the worker,
- **then** it runs within the page's time. The page says to skip both restarts here.
- **Break:** the worker is paused. It shows that the check can fail, not that a restart was left out.

**5. The survivor restarted before a snapshot was taken.**

- **Given** a survivor that restarted without quorum, whose snapshot command does not finish,
- **when** the operator follows the page's branch for it,
- **then** they have evidence of the restart itself, and not only of the silence. They copy etcd's database file and recover from the copy. Every check of 3, 4 and 11 holds. The page says that nothing verifies this copy.
- **Break:** the option that skips the hash check is left out; etcd must fail with `snapshot missing hash`. Any other failure, or a timeout, fails the run.
- **Until its pull request lands,** the page stops this reader: change nothing, ask for help.

**6. The lost control planes' hosts are dead.** Pending Ahmed, choice 2.

- **Given** two hosts that don't answer,
- **when** the operator reaches the gate before the wipe,
- **then** they go on only after confirming that both hosts are switched off and stay off, by the provider's console or by someone on site. The page says that a host which comes back later splits the cluster.
- **And when** they recover the survivor, and only then follow the dead-host steps for both hosts,
- **then** etcd has one member, the survivor. The API returns the object made just before the loss, its name points only at the survivor's host, and a second sync changes nothing. The page says that the cluster now has no spare.
- **Refusals:** a host that does not answer and that nobody has confirmed off (in 2); a host that is only cut off from the network.
- **Break:** one dead host stays in the project; sync must fail with its connection error naming that host. Any other failure fails the run.

## Every control plane is lost

Proven by `lost` and `rebuild`, each also run on three control planes.

**7. A control plane that still answers stops the reader.**

- **Given** two control planes out for good and one that answers,
- **when** the operator opens either recovery page,
- **then** step 1 names the one that answers and sends them to the entry page. No VM is made and no `talosctl bootstrap` runs. The page says why: beside a survivor, a plain bootstrap starts an empty cluster that looks healthy.
- **Refusal:** this situation. **Passes:** in the runs of 8 and 9.

**17. Silence is not loss.** Pending Ahmed, choice 1.

- **Given** no control plane that answers, and at least one that is not out for good,
- **when** the operator follows step 1 of either recovery page,
- **then** the check on each host names what is left. Nothing is applied and nothing is bootstrapped. They are sent to start it, or, when it can't be started, to keep its disks and ask for help.
- **Refusals:** a VM that runs but does not answer; a VM that is shut off; a system disk left without its VM.
- **Passes:** in the runs of 8 and 9.

**8. With a snapshot, one is recovered and the others join.**

- **Given** three control planes out for good, and an older snapshot,
- **when** the operator follows the page,
- **then** the plan is held to the same refusals as in 4, and sync makes three new ones. They recover only the first by name, and the others join without a step of their own. Each of these holds:
  - the members, the nodes, the new pod and the second sync, as listed in 4;
  - an object and a Secret from before the snapshot are there, and an object made after it is not;
  - a volume claim from before the snapshot is bound, and its file has its content.
- **Breaks:** the recovery is skipped; a joining control plane is paused just before the members are asked; each of the two objects is made on the wrong side of the snapshot.

**9. Without a snapshot, one is bootstrapped and the others join.**

- **Given** the same loss and no snapshot,
- **when** the operator follows the page,
- **then** the plan is held to the same refusals as in 4, and they bootstrap only the first by name. Each of these holds:
  - the members, the nodes, the new pod and the second sync, as listed in 4;
  - every Flux layer is ready, and the worker has registered again;
  - an object that is not in the project is gone, as the page said before they began, and the volume claim's file is still on the worker's disk.
- **Breaks:** the bootstrap is skipped; a joining control plane is paused just before the members are asked; the object is made again; a Flux layer is suspended.

## Every recovery from a snapshot

**12. A damaged snapshot is noticed, and the good one still works.**

- **Given** a verified snapshot, and a copy of it with eight bytes changed,
- **when** the operator recovers from the copy and the command reports success,
- **then** the page's next check shows etcd `Failed`, and its log a checksum mismatch. Only on that failure does the page have them wipe again. The verified snapshot then recovers the cluster, with the object from before it.
- **Break:** the second wipe is skipped; etcd must refuse the good file with `etcd data directory is not empty`.
- **Refusal:** the good file is used first. Etcd is healthy, so the page has nothing to repair and no wipe runs.

**10. Workers run new pods after going back in time.** Owned by #1054, which adds the kubelet restart and the new-pod check.

- Here it is a check that must keep holding in 8 and 12: a new pod on each worker runs within the page's time.
- **What leaving the restart out does** is an experiment of its own, reported as seen. It is not this check's break: a worker that can't start the pod is.

**13. The snapshot is kept until the end.**

- **Given** any recovery from a snapshot,
- **when** the operator reaches the page's last step,
- **then** only there, after every check has passed, are they told to remove it.
- **Text,** read in review.

## What must not change

**14. A cluster with one control plane is still recovered.**

- **Given** a cluster with one control plane,
- **when** the operator follows any of the three pages,
- **then** every judgement that `restore`, `lost` and `rebuild` have on `main` when the change is built still passes, by name. No step asks for a control plane they never had.
- **Breaks:** those of the three stages.

**15. Every "no" has a way on.**

- **Given** a check, a plan or a wait that doesn't show what the page expects,
- **when** the operator looks for what to do,
- **then** the page names another step or page, or says to change nothing and ask for help. "No leader" and silence are told apart, and silence alone is never read as a restart or a loss.
- **Text,** read in review and in iteration 2's walk by an agent.

## Pull requests

Ahmed reviews one at a time. Each is a page change with the stage that proves it.

| Order | #   | Outcome                                                          | Scenarios    | Waits for                                      |
| ----- | --- | ---------------------------------------------------------------- | ------------ | ---------------------------------------------- |
| 1st   | 4a  | Lost control planes are started, or the reader is stopped safely | 16, 1, 2     | the editor's rename of the restore page, #1054 |
| 2nd   | 4b  | One survives, the others are out for good on hosts that run      | 3, 4, 11, 14 | 4a                                             |
| 3rd   | 2   | Every control plane lost, with a snapshot                        | 7, 17, 8, 14 | #1054                                          |
| 4th   | 6   | One survives, the others' hosts are dead                         | 6            | 4b, and the dead-host page (3a)                |
| 5th   | 3   | Every control plane lost, without a snapshot                     | 7, 17, 9, 14 | 2, #1081                                       |
| 6th   | 1   | A damaged snapshot is noticed and retried safely                 | 12, 13       | #1054                                          |
| 7th   | 5   | One survives and has restarted                                   | 5            | 4b                                             |

- **When the editor's rename is late,** 2 goes first.
- **Scenario 15** is read in each. So are two warnings: no restart before the snapshot, and a clean sync does not mean a healthy cluster.
- **The entry page sends nobody to a widened page before its stage has passed.** Its links change after every one of them but 1.

### If Ahmed wants less

- **Keep 4a, 4b and 6.** 4a is the smallest and helps the most readers: control planes that only stopped are the likeliest case, and it stops everyone else before harm. 4b alone serves a rare case, VMs and disks gone while their hosts run, but 6 is built on it, and two dead hosts are the likelier disaster.
- **Defer 5 first.** It is narrow, nothing verifies its copy, and stopping to ask for help is safe.
- **Then 1.** One line in the shared procedure, to look at etcd after the recovery, carries most of its worth. The stage can wait.
- **Then 3, then 2.** Until they land, those pages keep saying that they were run with one control plane. Scenarios 7 and 17 should then still reach both pages, since they guard against harm with any number of control planes.

## Machine time

Building a cluster of three took 28 minutes in the discovery, with the memory of the `lost3` stage (34 GiB). The recoveries were timed there by hand, the refusals were not run. **All totals are estimates.**

| #   | Stage                                                | One clean run  |
| --- | ---------------------------------------------------- | -------------- |
| 4a  | `quorum`, up to the gate                             | 45 min         |
| 4b  | `quorum`, the recovery after it                      | 65 min         |
| 2   | `lost` on three                                      | 60 min         |
| 6   | `quorum`, the hosts lost after the first recovery    | 90 min         |
| 3   | `rebuild` on three                                   | 65 min         |
| 1   | `lost` on one control plane                          | 45 min         |
| 5   | `quorum`, a loss of its own after the first recovery | 85 min         |
| 14  | `restore`, `lost` and `rebuild` on one control plane | 110 min in all |

- **Breaks:** one that only judges takes a few minutes on a kept cluster. One in the middle of a recovery costs that recovery again, or a build.
- **In all:** 2 to 4 hours for each pull request, about 15 to 25 hours for the seven, and about 8 to 11 for 4a, 4b and 6. Two stages fit side by side when the machine has 70 GiB free.

## What the editor's pull request holds

- **The entry page:** the leader check, skipped when no control plane runs, and "can the lost ones be started?" before any recovery. When a control plane runs and its `etcd status` does not answer, the reader goes to the restore page's step 1, which tells a restart from other causes.
- **The renames, the frame, `take-an-etcd-snapshot` and `concepts/etcd-and-quorum`.** Scenario 1 needs the snapshot procedure to leave room for a cluster without quorum: today's text is for a healthy one.

## Not covered

- **Whether a survivor can lack the last writes,** and which of several disks is newest. The pages say that writes may be missing.
- **From one control plane back to three on new hosts,** and every control plane's host dead.
- **More than one worker.** The pages say "each worker"; every stage has one.
- **A real volume driver:** the claim is a hand-made `hostPath` volume.
- **The replace page's claim about a plain sync:** its row stays open for that page's own stage.

## Unsure

- **How the reader sees that the survivor restarted** (5). No command for it has been tried. If none is found, 5 stays a stop.
- **The plan when a VM is gone and its disk is left** (2, 4). Not run. That it makes a VM on the old disk is read from the module, not seen.
- **How long the snapshot command would hang** (5). It was stopped after 70 seconds, three times.
- **Whether the kubelet experiment of 10 fails every time.** New pods stayed `Pending` in one run on three control planes. The cause is a hunch.
