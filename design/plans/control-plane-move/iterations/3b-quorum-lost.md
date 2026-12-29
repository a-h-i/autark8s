# Iteration 3b: quorum lost

Status: approved 2026-12-23, amended 2026-12-24 ([the pages' rules](#the-choices)). Built: 4a-i and 4a-ii, which are scenarios 1, 7, 16, 17, 18, the first half of 12, and the part of 2 that names what is left; 4b, which is 3, 4, 11 and the gate of 2; 8 and 9; and 6, rewritten as [6a to 6e](#quorum-lost-with-dead-hosts).

**Decided (Ahmed, 2026-12-23).** The reasons, and what was rejected, are in [The choices](#the-choices).

1. **A lost control plane's VM or disk still exists and can't be started:** the page keeps the disks and stops.
2. **Two dead hosts:** the reader goes on only if neither host can start again before its old control plane can no longer run, and they accept that the last writes may be lost.
3. **The order:** 4a-i (the all-lost pages refuse), 4a-ii (start or stop safely), 4b (recover the survivor), then 6 (dead hosts), each its own pull request.
4. **The cut:** only those four are built now, about 11 to 15 hours of machine time. The other four are deferred. Changed on 2026-12-28: 8 and 9 come before 6 ([the order](#pull-requests)).

## Words

- **Pages:** the restore page is `restore-etcd-after-quorum-is-lost`; the two recovery pages are `recover-every-control-plane-with-a-snapshot` and `recover-every-control-plane-without-a-snapshot`.
- **The survivor:** the control plane that still runs when the others are lost.
- **Gone:** the host answers, and has neither the control plane's VM nor its system disk. Silence, a VM that is shut off and a host that is off are not "gone".
- **Break:** what the stage does wrong on purpose, to show that a judgement can fail.
- **Refusal:** a situation in which the page must stop the reader. The stage judges that the page's check names it, and that no VM, disk or etcd data changed.

**Read one by one:** 16, 18, 2, 4, 6, 7, 17 and 12. In each, a wrong step loses data or splits the cluster. The numbers are kept from the reviews.

## Start or stop

16, 18, 1 and 2 are proven by a new stage, `quorum`, on three control planes, of which it loses two, one of them the first by name. 7 and 17 are proven by `lost` and `rebuild` with their one control plane.

**16. Control planes that only stopped are started.**

- **Given** two of three control planes shut off with their disks whole, a survivor whose etcd says "no leader", and an operator who knows that nobody has begun a recovery and has looked at the stopped VMs as the troubleshooting page shows,
- **when** they start the two VMs,
- **then** the original quorum is back with nothing wiped: the same three members, each answering and naming the same leader, and an object made just before the loss.
- **Break:** one of the two is not started.

**18. After a recovery has begun, no old control plane is started.**

- **Given** two old control planes shut off, and a recovery that was begun, finished or may have been,
- **when** the operator comes back to the page,
- **then** it stops them: start no old VM, unlock no encrypted host, keep the old ones apart, ask for help.
- **Refusals:** the survivor's etcd is wiped and waits; the survivor is recovered and leads alone; the operator doesn't know.
- **If old ones already came back,** the page says to stop writing to the cluster, and to ask for help before judging whose data is right. A VM that a recovery was run on is never turned off. Another is turned off only if everyone who can run a recovery was asked, and they, or their record, confirm that it was not recovered and has not joined since; otherwise none is. It gives no repair: a reset makes them join again, and loses what they alone had written.

**1. The snapshot comes before anything else.**

- **Given** a survivor that has not restarted since the loss, and whose etcd says "no leader",
- **when** the operator follows the entry page,
- **then** a new snapshot is on their machine, with the hash, revision and key count that the command printed, and nothing in the cluster has changed. The page says not to restart the survivor before this.
- **Break:** no snapshot is taken, into an empty folder; the check says stop.
- **It is on the entry page, under "Several are lost",** and a stop follows it. This was written for step 1 of the restore page, whose step 2 is a wipe that no stage has proven beside lost control planes. 4b moves it there.

**2. Before the wipe, every lost control plane is gone.** Choice 1. Its gate comes with 4b, which brings the wipe. In 4a-ii the entry page stops this reader, and the stage shows only that the check names two VMs that are shut off.

- **Given** the snapshot,
- **when** the operator reaches the gate before the wipe,
- **then** the page's check names each lost control plane that is not gone. They start it as in 16, or keep its disks and ask for help.
- **Refusals:** a VM that is shut off; a system disk left without its VM; a host that does not answer.
- **The page says before the wipe** that writes the survivor never received may be lost. A reader who can't accept that, or doesn't know, keeps every copy and stops.

**7. On both recovery pages, a control plane that answers stops the reader.**

- **Given** one control plane that answers and two that are gone,
- **when** the operator follows step 1 of either page,
- **then** it names the one that answers and sends them to the entry page. The page says why: beside a survivor, a plain `talosctl bootstrap` starts an empty cluster that looks healthy.
- **Refusal:** this situation.

**17. On both recovery pages, silence is not loss.** Choice 1.

- **Given** no control plane that answers, and one that is not gone,
- **when** the operator follows step 1 of either page,
- **then** it names what is left, and nothing is applied or bootstrapped. They go to 16 or 18, or stop.
- **Refusals:** a VM that runs but does not answer; a VM that is shut off; a system disk left without its VM; a host that is off or does not answer.

## One control plane survives

**3. The survivor is recovered.**

- **Given** the gate of 2 passed,
- **when** the operator wipes the survivor's etcd and recovers it from the snapshot,
- **then** etcd has one member, the survivor, and its service is healthy. The API answers, with a kubeconfig that did not come from a lost control plane. In the stage, each of these holds too:
  - an object made just before the loss, and a Secret's value;
  - a bound volume claim, and its file;
  - no gap over five seconds in a worker pod that writes the time every second.
- **Breaks:** the recovery is skipped; the object is never made; the Secret has another value; the file is removed; the worker is paused for half a minute.

**4. Sync makes the lost ones new, and touches no old disk.**

- **Given** the recovered survivor,
- **when** the operator runs `cluster sync` and reads its plan,
- **then** they answer yes only when, for each lost control plane, a VM and a system disk are created and nothing of it is started, replaced or destroyed but its config ISO's entry. Nothing of the survivor's VM or disk changes, and `talos_cluster` is not created or replaced. Afterwards:
  - exactly the three expected members vote, each answers by itself, and all name the same leader;
  - every node is `Ready`, and a pod made now runs on the worker;
  - a second sync changes nothing.
- **Refusals, never applied:** a plan that starts an old VM; one for a disk left without its VM, whether sync shows a plan or fails; one that creates or replaces `talos_cluster`. A plan that replaces a system disk is refused by the same check, fed a changed copy of a real plan.
- **Breaks:** a new control plane is paused before the members are asked; the worker is paused before the new pod; the topology is changed before the second sync.

**11. A snapshot just taken from the survivor needs no restart of the kubelet or Cilium.**

- **Given** the recovery of 3 with neither restarted, **when** a new pod is made, **then** it runs on the worker within the page's time. The page's hand-off leaves both restarts out.
- **Break:** the worker is paused. It tests the check, not the missing restart.

**6. The lost control planes' hosts are dead.** Replaced by [Quorum lost, with dead hosts](#quorum-lost-with-dead-hosts).

**5. The survivor restarted before a snapshot was taken.**

- **Given** evidence that the survivor restarted, a snapshot command that does not finish in the page's time, and the gate of 2 passed with the possible loss accepted,
- **when** the operator copies etcd's database file to their machine, and only then wipes and recovers from the copy,
- **then** the checks of 3, 4 and 11 hold. The page says that nothing verifies this copy, and names the option that skips the hash check in this branch only.
- **Refusal:** a copy that failed or is partial. Nothing is wiped, and the survivor is kept as it is.
- **Break:** the option is left out; etcd must fail with `snapshot missing hash`.
- **Until all of this has been run, or without evidence of a restart,** the page stops this reader.

## Quorum lost, with dead hosts

Status: approved by Ahmed, 2026-12-28, and built. It replaces scenario 6 as approved on 2026-12-23, which was written before `autark8s host remove` and the restore page existed.

**Outcome:** a cluster that lost quorum, or every control plane, is whole again when some of the lost ones were on hosts that are gone for good. Today both pages stop this reader.

**The path joins pages that exist:** save the survivor's state, take each dead host out with `host remove`, prepare the hosts that are left, then follow the restore page or a recovery page. **Dead** means that the server never starts again with its disks.

**Read one by one:** 6a, 6c and 6d.

**6a. One control plane survives, and the other two were on dead hosts.**

- **Given** three control planes, two of them on two dead hosts, and a survivor that says "no leader",
- **when** the operator saves its state, takes both hosts out of the project, moves both control planes to hosts that are left, and follows the restore page,
- **then** the checks of 3 and 4 hold: three voting members that name one leader, what was made just before the loss is there, and a second sync changes nothing. The project and the API's name no longer name a dead host.
- **And when** they drop both control planes instead, for want of room, **then** the survivor is the only member and leads, the dropped ones are in neither the topology nor the cluster, and the other checks hold. The page says that this cluster has no spare, and that one of the two is not dropped alone: with two left, losing either stops the cluster.
- **Before the sync** the API's name still points at both dead hosts. The page's commands reach the survivor all the same, within the times it gives.
- **Breaks:** one dead host stays in the project, and sync fails with a connection error; a new control plane is paused before the members are asked.

**6b. No control plane is left, and at least one was on a dead host.**

- **Given** three control planes gone, the first by name with its dead host and the others from hosts that answer,
- **when** the operator takes the dead host out, moves its control plane, and follows the recovery page for their case, with a snapshot or without,
- **then** the plan makes the moved one and the two lost ones, and the checks of 8 hold with a snapshot, or of 9 without.
- **Breaks:** those of 8; the dead host stays in the project.

**6c. A control plane that can still start is started first.**

- **Given** one dead host, a survivor that says "no leader", and a third control plane that is only shut off,
- **when** the operator follows the dead-host page,
- **then** it sends them to start that one before the project changes. Two of three are a quorum again, nothing is wiped, and the page goes on as for one lost control plane.

**6d. It stops, with no file, state or disk changed, when:**

- a host that doesn't answer could start again: it is not dead, and is brought back first;
- the operator can't accept that the last writes may exist only on the dead disks;
- the survivor restarted before its state was saved, until 5 has been run.

**6e. The dead servers' drives are erased last.**

- **Given** a cluster that came back, **when** the operator has checked it and misses nothing, **then** the page has them erase the drives or have them destroyed. Until then the servers stay off, with their drives.

### How each is shown

| Scenario | By                                                                                                                                                                                                                            |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 6a       | two live runs on `gobag`, on the `survivor` stage, with the power of two servers cut: both moved, and both dropped. A third for [one dead host and one control plane gone on a host that answers](#the-choices-of-2026-12-28) |
| 6b       | two live runs, on `lost --three` with a snapshot and on `rebuild --three` without                                                                                                                                             |
| 6c       | review. Starting a stopped control plane is run by `quorum`; a dead host with quorum by `deadhost`                                                                                                                            |
| 6d, 6e   | review: they are a person's decisions                                                                                                                                                                                         |

### The choices of 2026-12-28

1. **A lost control plane may be moved or dropped (Ahmed),** and the page offers dropping only once its run has passed. The first control plane by name may change: the `move` stage did that, and its plan changed `talos_cluster` in place. **Rejected:** moving only, which leaves a reader without room with no path.
2. **6b is run without a snapshot too (Ahmed):** "surprises are abundant". **Rejected:** relying on its parts, which each ran alone.
3. **A control plane that was shut off, is started, stays alone and says `no leader` stops the reader (Ahmed),** with the project unchanged. It has restarted, so it is scenario 5, whose snapshot command never finished. **Rejected:** treating it as 6a's survivor.
4. **One dead host, and another control plane gone on a host that answers, has the steps of 6a (Ahmed),** and a run of its own, for the reason of choice 2.
5. **After dropping, the page expects the config ISO of every VM that stays to be written again (Ahmed, 2026-12-29).** The first run with both dropped found it: the page answered no to its own plan. The next run applied that plan, and neither the survivor nor the worker restarted. **Rejected:** taking the offer to drop out of the page.

### Tried first

**Whether the commands reach the survivor while the API's name points at two dead hosts.** The kubeconfig asks the node that answers, and each live host's proxy passes a connection on. But nothing answers at a dead host's address, so the client itself has to go on to the next one until sync corrects the name. If they don't, the work stops and the way round it comes to Ahmed.

**They do,** seen on 2026-12-28 with the power of two hosts cut. With both addresses silent, `talosctl` and `cluster kubeconfig` took under a second and each `kubectl` call 20 seconds, 10 for each dead host. On the dev platform a dead server's address refuses instead, and a `kubectl` call took from under a tenth of a second to 8 seconds.

### Not covered

- More than one cluster on the dead hosts, and data disks on them.
- A dead host that starts again after the recovery: seen by hand, and not run again.

## Every control plane is lost

Proven by `lost` and `rebuild`, each also run on three control planes. All three must be gone: hosts that are off or don't answer stop the reader (17).

**8. With a snapshot, one is recovered and the others join.**

- **Given** three control planes gone, and an older snapshot,
- **when** the operator follows the page,
- **then** they hold the plan to 4 and recover only the first by name, and the others join by themselves. The members, nodes, new pod and second sync are as in 4. An object and a Secret from before the snapshot are there, a later object is not, and the volume claim is bound with its file.
- **Breaks:** the recovery is skipped; a joining control plane is paused before the members are asked; each object is made on the wrong side of the snapshot.

**9. Without a snapshot, one is bootstrapped and the others join.**

- **Given** three control planes gone, and no snapshot,
- **when** the operator follows the page,
- **then** they hold the plan to 4 and bootstrap only the first by name, and the others join by themselves. The members, nodes, new pod and second sync are as in 4, and every Flux layer is ready. An object that is not in the project is gone, as the page said, and the claim's file is still on the worker's disk.
- **Breaks:** the bootstrap is skipped; a joining control plane is paused before the members are asked; the object is made again; a Flux layer is suspended.

## Every recovery from a snapshot

**12. A damaged snapshot is noticed, and the good one still works.** It comes in two releases.

- **First, with 4a-ii: stop.** After any recovery the page checks etcd's service. On a failure, whatever its cause, the operator keeps the snapshot, wipes nothing and asks for help.
- **Later, once its stage has passed: one retry.**
  - **Given** a verified snapshot, and a copy with eight bytes changed,
  - **when** the operator recovers from the copy and the command reports success,
  - **then** the check shows etcd `Failed` with a checksum mismatch. Only for that cause, with the verified snapshot at hand and the gate before the wipe passed again, do they wipe once more and recover from the verified one.
- **Break:** the second wipe is skipped; etcd must refuse the good file with `etcd data directory is not empty`.
- **Refusals:** etcd fails for another cause; the good file is used first, so etcd is healthy. No wipe runs in either.

**13. The snapshot is kept until the last step,** after every check has passed. Read in review.

**10. Workers run new pods after going back in time.** Owned by #1054. In 8 and 12 it must keep holding; its break is a worker that can't start the pod. What leaving out the kubelet restart does is reported as an experiment.

## What must not change

**14. A cluster with one control plane is still recovered.** Every judgement of `restore`, `lost` and `rebuild` on `main` still passes, by name, with its breaks, and no step asks for a control plane they never had.

**15. Every "no" has a way on.** The one stop rule at the top of the page gives it: change nothing and ask for help. A step adds its own only where the reader does something else, such as starting a stopped VM. "No leader" and silence are told apart, and silence alone is never read as a restart or a loss. Read in review and in iteration 2's walk by an agent.

## Pull requests

Each is a page change with the stage that proves it. 4a-i merged as [#1209](https://github.com/a-h-i/autark8s/pull/1209) and [#1210](https://github.com/a-h-i/autark8s/pull/1210), 4a-ii as [#1250](https://github.com/a-h-i/autark8s/pull/1250) and [#1251](https://github.com/a-h-i/autark8s/pull/1251), 4b as [#1694](https://github.com/a-h-i/autark8s/pull/1694), 2 and 3 as [#1730](https://github.com/a-h-i/autark8s/pull/1730), and 6 as [#1810](https://github.com/a-h-i/autark8s/pull/1810).

| Order  | #     | Outcome                                                                   | Scenarios    | Also waits for                                | One clean run |
| ------ | ----- | ------------------------------------------------------------------------- | ------------ | --------------------------------------------- | ------------- |
| merged | 4a-i  | Both all-lost pages refuse when a control plane is left                   | 7, 17        | nothing more                                  | 55 min        |
| merged | 4a-ii | Stopped control planes are started, or the survivor's reader stops safely | 16, 18, 1, 2 | 4a-i, the editor's rename of the restore page | 55 min        |
| merged | 4b    | One survives, the others are gone                                         | 3, 4, 11     | 4a-ii                                         | 65 min        |
| merged | 2     | Every control plane lost, with a snapshot                                 | 8            | 4a-i                                          | 60 min        |
| merged | 3     | Every control plane lost, without a snapshot                              | 9            | 2                                             | 65 min        |
| merged | 6     | Quorum lost, with dead hosts                                              | 6a to 6e     | 4b, the dead-host page (3a)                   | 5 runs, 4 h   |
| later  | 1     | A damaged snapshot is retried safely                                      | 12           | 4a-ii                                         | 45 min        |
| last   | 5     | One survives and has restarted                                            | 5            | 4b                                            | 85 min        |

- **13, 14 and 15** hold in each of them, and so does one warning: no restart before the snapshot. 14 costs up to 110 minutes when all three stages run.
- **A troubleshooting page, "A control plane's VM is stopped", comes from a spike:** why it stopped is often not known, so no page demands it. It comes with 4a-ii. It doesn't look at the disk: a wiped one that is started waits and changes nothing, and the page's last step stops the reader.
- **4b hands off nothing of `start-etcd-from-a-snapshot` but its last check,** the new pod. The recover command is on the page, because the snapshot has another name there and a reader who forgets it would restore an older file. The page does its own credentials and checks. The procedure's step 2 waits on the first control plane by name, which may be lost, and its step 3 stops on a node that isn't `Ready`, as the lost ones aren't.
- **7 and 17 are proven with one control plane:** the check reads one host at a time and never asks the cluster, so two more show nothing new. A reader who stops after the first host stays unshown.
- **4a-i stops its reader safely by itself:** until 4a-ii gives the entry page its route, it says to change nothing and ask for help.
- **4a-ii also brings the entry page's route,** and puts the first half of 12 into the shared procedure.
- **Old VMs that return after a recovery are a test of their own** in 18, never part of the run that shows a clean recovery (3, 4, 6).
- **The times are estimates.** A cluster of three was built in 28 minutes, with 34 GiB, and the recoveries were timed by hand. With the breaks, a pull request takes 2 to 4 hours; two stages fit side by side with 70 GiB free.
- **The entry page sends nobody to a widened page before its stage has passed.**
- **Order (Ahmed, 2026-12-28):** 4b, then 8 and 9, then 6. Deferred: 5, and 12's retry.

## The choices

**Pages follow the runbook guide's rules (Ahmed, 2026-12-24).** No guard against losing data is dropped.

- **4:** no runbook says that a clean second sync isn't health; the reader has checked the cluster directly. It belongs in troubleshooting.
- **3:** no page warns against another wipe when a recent object is missing. Nobody has seen one go missing here.
- **6, and choice 2 as amended:** go on only if neither host can start again before its old control plane can no longer run. Nothing is written down; how the operator ensures it is theirs.
- **18:** the refusal "a move had reset one of the VMs" leaves the page and the stage, and 16 no longer asks about it. It was never run. Three stay: a wiped survivor, a recovered one, and an operator who doesn't know.
- **11:** no page says to skip the two restarts; the hand-off leaves them out.
- **15:** one stop rule at the top of the page, not one at every "no".

**1. A VM or disk that can't be started.** Nobody has checked whether a survivor can lag, or how to tell which disk is newest, so a deleted disk may have been the newest copy. **Rejected:** the operator deletes the VM and its disk once the snapshot is safe, and has a cluster back that night. It could destroy that copy, and was never run as an operator's step. A third way, not run, could replace both later: setting the old disk aside under another name.

**2. Two dead hosts.** Recovering the survivor touches nothing on them, so every copy is kept. The danger is a host that starts again: two came back in the discovery, and two clusters answered behind one API name. That is why "off" is not enough. **Rejected:** stopping here too. It is safer, but leaves two dead hosts without a path, although a dead host is to be covered ([decisions.md](../decisions.md#a-host-that-no-longer-answers-is-covered)).

**3 and 4. The order and the cut.** 4a-i keeps a reader from bootstrapping an empty cluster, and needs nothing else. 4a-ii helps the most readers: control planes that only stopped are the likeliest case. 4b alone serves a rare one, but 6 is built on it. Until 2 and 3 land, the recovery pages keep saying that they were run with one control plane. 5 goes last: nothing verifies its copy, and stopping is safe. **Rejected:** building all eight now, about 18 to 29 hours.

**Decided with them:**

- **The first control plane by name is the one recovered** when all are lost: `cluster kubeconfig` asks that one ([#1061](https://github.com/a-h-i/autark8s/issues/1061)).
- **The author of these scenarios builds them,** which the way we work advises against. The author ran the recoveries by hand, though not the refusals. A reviewer from another model family read the scenarios, and compares each stage's judgements with the approved text.

## What the editor's pull request holds

- **The entry page:** the leader check, skipped when no control plane runs; "has anyone begun a recovery?" before "can the lost ones be started?"; and a survivor that gives no answer led to step 1 of the restore page.
- **The renames, the frame, `take-an-etcd-snapshot` and `concepts/etcd-and-quorum`.** The snapshot procedure must leave room for a cluster without quorum.

## Not covered

- Whether a survivor can lack the last writes, and which of several disks is newest.
- From one control plane back to three on new hosts.
- More than one worker, and a real volume driver: the claim is a hand-made `hostPath` volume.

## Unsure

- **How a reader sees that the survivor restarted** (5). No command has been tried; without one, 5 stays a stop.
- **What sync does with a disk left without its VM** (4). Read from the module, not run.
- **How long the snapshot command would hang** (5). It was stopped after 70 seconds, three times.
- **Whether every begun recovery can be seen** (18). A wiped or recovered survivor shows it; with no control plane running, the page can only ask.
