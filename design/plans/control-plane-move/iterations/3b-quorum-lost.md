# Iteration 3b: quorum lost

Status: draft, waits for Ahmed

An operator whose cluster lost most or all of its control planes gets it back from the published pages. The rows are in [tracking.md](../tracking.md#iteration-3b-quorum-lost). Nothing is built before Ahmed's yes, and nothing before [#1054](https://github.com/a-h-i/autark8s/pull/1054) and [#1081](https://github.com/a-h-i/autark8s/pull/1081) have merged.

- **The restore page:** `restore-etcd-after-quorum-is-lost`.
- **The two recovery pages:** `recover-every-control-plane-with-a-snapshot` and `recover-every-control-plane-without-a-snapshot`.
- **The survivor:** the control plane that still runs when the others are lost.
- **Break:** what the stage does wrong on purpose, to show that the scenario's judgement can fail.

**Read one by one:** 1, 2, 4, 7, 12 and 15. In each, a wrong step loses data or splits the cluster.

## One control plane survives

Proven by a new stage, `quorum`. It loses two of three, one of them the first by name, which `cluster kubeconfig` asks.

1. **The snapshot comes before anything else.**
   - **Given** three control planes of which two are lost for good, and the survivor has not restarted,
   - **when** the operator follows step 1 of the restore page,
   - **then** the survivor answers that etcd has no leader, and a snapshot of it is on their machine before any command that changes the cluster.
   - **Break:** the snapshot is not taken; the page's check says stop, and the wipe does not run.
2. **The lost control planes stay away.**
   - **Given** a lost control plane whose VM is still on its host, shut off, with its old disk,
   - **when** the operator reaches the gate before the wipe,
   - **then** the page's check shows that VM and stops them. It sends them back to starting it, or, when it can't run again, has them remove the VM and its disk before they go on.
   - **Break:** the VM is left in place; the check must report it.
3. **The survivor is recovered.**
   - **Given** the snapshot, and no lost control plane that can come back,
   - **when** the operator wipes the survivor's etcd and recovers it from the snapshot,
   - **then** the API answers, with a kubeconfig that did not come from a lost control plane. An object made just before the loss is there, a Secret has its value, a volume claim is bound with its file, and the worker's pod ran throughout.
   - **Break:** the recovery is skipped; a second break makes the object after the snapshot.
4. **Sync makes the lost ones again, and starts no old one.**
   - **Given** the recovered survivor,
   - **when** the operator runs `cluster sync` and reads its plan,
   - **then** the page has them answer yes only when every lost VM is created. A plan that starts an existing VM, or creates or replaces `talos_cluster`, is answered no. After the yes, etcd has three voting members, every node is `Ready`, a new pod starts on the worker, and a second sync changes nothing.
   - **Break:** three: a shut-off VM is left for the plan to start; `talos_cluster` is tainted; a new control plane's VM is stopped, so that etcd has two members that answer.
5. **The survivor restarted before a snapshot was taken.**
   - **Given** a survivor that restarted without quorum, so that the snapshot command hangs,
   - **when** the operator follows the page's branch for it,
   - **then** they stop the command after the time the page names, copy etcd's database file, and recover from that copy with the same result as in 3 and 4. The page says that nothing checks this copy.
   - **Break:** the option that skips the hash check is left out; etcd must fail and the stage must say so.
6. **The lost control planes' hosts are dead.**
   - **Given** both hosts gone for good, so that sync can't plan,
   - **when** the operator recovers the survivor first, then follows the dead-host steps for both hosts,
   - **then** the cluster runs on one control plane, the API's name points only at its host, and a second sync changes nothing. The page says that the cluster now has no spare, and never to let the old hosts back before they are wiped.
   - **Break:** one dead host is left in the project; sync must fail and name it.

## Every control plane is lost

Proven by `lost` and `rebuild`, each also run on three control planes.

7. **A control plane that still runs stops the reader.**
   - **Given** a control plane that still answers,
   - **when** the operator opens either recovery page,
   - **then** step 1 shows it and sends them to the entry page, before any VM is made and before `talosctl bootstrap`. The page says why: a plain bootstrap beside a survivor starts an empty cluster that looks healthy.
   - **Break:** one control plane is left running; the check must report it.
8. **With a snapshot, one is recovered and the others join.**
   - **Given** three control planes lost with their VMs and disks, and an older snapshot,
   - **when** the operator follows the page,
   - **then** sync makes all three, they recover only the first by name, and the other two join without a step of their own. What the snapshot held is there, what came after it is not, and a second sync changes nothing.
   - **Break:** the recovery is skipped; a second break stops one of the two that should join.
9. **Without a snapshot, one is bootstrapped and the others join.**
   - **Given** the same loss and no snapshot,
   - **when** the operator follows the page,
   - **then** they bootstrap only the first by name, the other two join, the worker registers again, and every Flux layer is ready. What lived only in etcd is gone, as the page said before they began.
   - **Break:** the bootstrap is skipped; a second break stops one of the two that should join.

## Every recovery from a snapshot

Proven on one control plane first, in the shared procedure `start-etcd-from-a-snapshot`, then again by the stages above.

10. **Workers run new pods after going back in time.**
    - **Given** a cluster recovered from a snapshot older than its last change,
    - **when** the operator restarts the kubelet on each worker, then Cilium,
    - **then** a pod made after the recovery starts on every worker. Every node being `Ready` is not taken as proof.
    - **Break:** the kubelet restart is skipped; the new pod must stay `Pending`.
11. **A snapshot just taken from the survivor needs neither restart.**
    - **Given** the recovery of scenario 3,
    - **when** the operator reaches the restarts,
    - **then** the page says to skip them, and a pod made after the recovery starts on the worker.
    - **Break:** the worker's VM is paused; the new pod must not start.
12. **A damaged snapshot is noticed, and the good one still works.**
    - **Given** a snapshot file that was damaged,
    - **when** the operator recovers from it and the command reports success,
    - **then** the page's next check shows that etcd failed. The page sends them to wipe again before they try another file, and the good snapshot then recovers the cluster.
    - **Break:** the second wipe is skipped; etcd must refuse the good file. A second break uses the good file first, so that the check has no failure to show.
13. **The snapshot is kept until the end.**
    - **Given** any recovery from a snapshot,
    - **when** the operator reaches the page's last step,
    - **then** only there, after every check has passed, are they told to remove it.
    - **No break:** text, read in review.

## What must not change

14. **One control plane still recovers as before.**
    - **Given** a cluster with one control plane,
    - **when** the operator follows any of the three pages,
    - **then** it comes back as it does today, and no step asks them for a control plane they never had.
    - **Break:** the ones that `restore`, `lost` and `rebuild` already have.
15. **Every "no" has a way on.**
    - **Given** a check, a plan or a wait that doesn't show what the page expects,
    - **when** the operator looks for what to do,
    - **then** the page names another step or page, or says to change nothing and ask for help. An explicit "no leader" and a command that never answers are told apart, each with its own next step.
    - **No break:** text, read in review and in iteration 2's walk by an agent.

## Machine time

Building a cluster of three took 28 minutes in the discovery, with the memory of the `lost3` stage (34 GiB). The recoveries were timed there by hand. **The totals are estimates** until a stage has run.

| Scenarios  | Stage                                   | Added to the build         | One clean run |
| ---------- | --------------------------------------- | -------------------------- | ------------- |
| 10, 12     | `lost` on one control plane             | about 10 min on today's 33 | 45 min        |
| 7, 8       | `lost` on three                         | about 20 min               | 50 min        |
| 7, 9       | `rebuild` on three                      | about 25 min               | 55 min        |
| 1 to 4, 11 | `quorum`                                | about 20 min               | 50 min        |
| 5          | `quorum`, a second loss in the same run | about 15 min               | 65 min in all |
| 6          | `quorum`, a last loss in the same run   | about 20 min               | 85 min in all |
| 14         | `restore`, `lost`, `rebuild` as today   | none                       | 110 min       |
| 13 and 15  | none                                    | none                       | none          |

- **Breaks:** one that only judges takes a few minutes on a kept cluster. One that must fail in the middle of a recovery costs that recovery again, or a build. Plan about 2 to 3 hours for each pull request with a stage, its clean runs included.
- **In all:** about 12 to 18 hours of machine time over the six pull requests. Two stages fit side by side when the machine has 70 GiB free.

## Pull requests

One waits for Ahmed at a time, in this order. Each is a page change with the stage that proves it.

| #   | Outcome                                                          | Scenarios          | Waits for                                                                 |
| --- | ---------------------------------------------------------------- | ------------------ | ------------------------------------------------------------------------- |
| 1   | A recovery from any snapshot ends with workers that run new pods | 10, 12, 13         | #1054                                                                     |
| 2   | Every control plane lost, with a snapshot                        | 7, 8, 14           | 1                                                                         |
| 3   | Every control plane lost, without a snapshot                     | 7, 9, 14           | 2, #1081                                                                  |
| 4   | One survives, the others' hosts run                              | 1 to 4, 11, 13, 14 | 1, and the editor's rename of the restore page and its snapshot procedure |
| 5   | One survives and has restarted                                   | 5                  | 4                                                                         |
| 6   | One survives, the others' hosts are dead                         | 6                  | 4, and the dead-host page (3a)                                            |

- Scenario 15 is read in each of them.
- **4 may go before 2 and 3** when the editor's rename lands first: it is the case with no path at all today.
- **The entry page sends nobody to a widened page before its stage has passed.** Its links change after 2, 3, 4 and 6.

## What the editor's pull request holds

- **The entry page:** the leader check, skipped when no control plane runs; "no leader" told apart from no answer; and "can the lost ones be started?" before any recovery. After a restart without quorum the survivor's `etcd status` gives no answer while the node does, so that reader belongs to scenario 5.
- **The renames, the frame, `take-an-etcd-snapshot` and `concepts/etcd-and-quorum`.** Scenarios 1 and 5 need the snapshot procedure to leave room for a cluster without quorum: today's text is for a healthy one.

## Open choices

| Choice                                                                                | Recommended                                                                                                                                                                                                        | Otherwise                                                                                        |
| ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------ |
| A lost control plane's VM is still defined and can't run again (scenarios 2 and 4)    | The operator removes the VM and its system disk by hand on its host, behind a gate. The survivor's snapshot exists by then                                                                                         | The page stops there and says to ask for help. Safe, and the reader stays with one control plane |
| Which control plane is recovered when all three are lost                              | The first by name: `cluster kubeconfig` asks that one ([#1061](https://github.com/a-h-i/autark8s/issues/1061))                                                                                                     | Any of them, with a longer kubeconfig step                                                       |
| The author of these scenarios also builds them, which the way we work advises against | Accept it, since the author ran every case. A reviewer from another model family compares the scenarios with the plan before the yes, and each stage's judgements with the approved text. Nothing else enforces it | Another worker builds, and learns the cases again                                                |

**Why the first choice matters:** with the lost VMs shut off, sync's plan was to start them (`running = false -> true`, seen in a dry run). A yes at the page's last step would then bring the old members back beside the recovered cluster. When that happened by hand in the discovery, two clusters answered behind one API name.

## Not covered

- **Whether a survivor can lack the last writes.** Not checked; the page says that they may be missing.
- **From one control plane back to three on new hosts,** and every control plane's host dead. Not run; the pages say so where it changes what the reader does.
- **"Each worker":** every stage has one worker.
- **A real volume driver:** the claim is a hand-made `hostPath` volume.
- **The replace page's claim about a plain sync:** its row stays open for the page's own stage.

## Unsure

- **Scenario 10's break may not fail every time.** The new pods stayed `Pending` in one run, on three control planes with an older snapshot. **Hunch:** the kubelet waits until etcd's revision passes the one it last saw, so the stage must make many changes between the snapshot and the loss. If the break can't be seen failing, the pull request says so and the judgement does not count as proven.
- **Scenario 2's removal of a shut-off VM** was only ever done as the fault that a run makes, never as a step for an operator.
- **Scenario 5's waiting time:** the snapshot command was stopped after 70 seconds, three times. How long it would hang is not known.
