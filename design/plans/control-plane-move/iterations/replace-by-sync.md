# Iteration: replace a lost control plane with a plain sync

Status: approved 2026-12-24

## Decided (Ahmed, 2026-12-24)

**The page stops when the project may differ from what was last applied** ([5](#the-scenarios)). Reason: a sync applies the whole project, and the six expected actions don't show that no other change is waiting. Cost: a reader with any commit or edit since their last apply, for another cluster or an update too, or who noted no commit, is left on two control planes with no spare, and asks for help.

**A failed apply is a stop** ([4](#the-scenarios)), where [replace-a-control-plane-while-etcd-has-quorum](../../../../docs/runbooks/replace-a-control-plane-while-etcd-has-quorum.md) allows a limited retry. Reason: nobody has seen a plain sync's retry plan, so there is nothing to judge one against. Cost: a reader whose apply failed on a refused connection waits for help instead of retrying.

## Outcome

A cluster of three lost one control plane's VM and system disk. Its reader checks the case, runs `cluster sync`, reads the plan, types `yes`, and has three control planes again under the same names. Nothing is removed from etcd by hand and the topology is not edited.

**Why:** `replace-a-control-plane-while-etcd-has-quorum` has the reader remove the member by hand, delete the node and rename the control plane in the topology, to do what one sync did in four runs out of four.

## Test levels

- **Live:** the `lost3` stage on the dev platform, for what is not our code.
- **Script:** a judgement on text, fed output recorded from a real run.
- **Go:** the command's own test.
- **Review:** the page's text, where no command can tell.

A **stop** means: change nothing, keep every disk, and ask for help.

## The scenarios

**1. The lost control plane is replaced.** Talos removes the old member by hostname and the new VM joins: three voters, the old member's ID gone, an object made before the loss still there, and a second sync changes nothing.

- **Test: live,** one run of `lost3` as it follows the rewritten `replace-a-control-plane-while-etcd-has-quorum`: it judges a dry plan, then runs `--apply`. It loses the first control plane by name, as today. The same run is the guard for a Talos upgrade.
- **Shown by:** `tests/e2e/run lost3` at `ffa12ab1`, every step passed: the dry plan was the six, one `--apply` finished, `small-cp-1` came back under a new ID with three voters, the ConfigMap made before the loss kept its UID, and the next sync changed nothing. The members were right and every node and layer Ready within the page's 5 minutes. Its Talos version only.

**2. The page goes on only with a quorum it has seen.** Each survivor answers `etcd status` itself, both name the same leader, it is one of the two, and each lists the three expected voters. Silence, disagreement or anything unclear is a stop. Sync itself runs without quorum and says nothing.

- **Test: script,** on both survivors' recorded output.
- **Test: live,** on the kept cluster after the clean run: it asks two control planes, one of them the leader. With nothing paused the check goes on, and with the follower of the two paused it stops. The third voter stays up, so the stop comes from the silence alone. This is the one live break: the judgement is new, and what a paused member makes `talosctl` do is not ours.
- **Shown by:** script: `mise run test mise-tasks/tests/develop-platform/e2e-run`, passed at `ffa12ab1`, on the two survivors' output from that run. Live, at `4e299e45`, before the check also compared member IDs, on the kept cluster: the committed `lost-before` step, called directly, went on with nothing paused and stopped with the follower paused (`the second gave no clean etcd status`). `tests/e2e/run lost3 --break quorum` as a whole run was not made.

**3. The page goes on only with a whole loss.** A system disk or config ISO left, a VM there without its disk or shut off, or a host that does not answer, is a stop.

- **Test: script,** on recorded `virsh` output, with the whole loss as the case that goes on.
- **Shown by:** script: `mise run test mise-tasks/tests/develop-platform/e2e-run`, passed at `ffa12ab1`, on the lists from the run, with a VM, shut off or running, a system disk and a config ISO each added. A host that does not answer is the command's failure, seen in no test.

**4. The reader answers yes only to the six actions,** for the lost one on its own host: its domain, system volume and config ISO created; its `terraform_data.config_iso` replaced; its `terraform_data.system_disk` and `terraform_data.vms` updated in place. Anything else is no: an existing domain or volume, `talos_cluster`, a Talos machine, DNS, a file, another node or host, or one of the six missing. After a failed apply the reader stops and asks for help: no second sync.

- **Test: script,** on the recorded plain-sync replacement plans, and on copies with one line added, changed or removed.
- **Test: review** for the stop after a failed apply. The stage does not retry either: a failed apply fails the run.
- **Shown by:** script: `mise run test mise-tasks/tests/develop-platform/e2e-run`, passed at `ffa12ab1`, on the run's dry plan and changed copies. Review, not done yet: the stop after a failed apply is in step 2 of the page, and the stage applies once.

**5. The reader says yes only when they know the inputs are the applied ones.** The page asks: "Has anything in the project been merged or edited since your last successful sync of this cluster, or was anything uncommitted when you ran it?" Yes, or not sure, is a stop, even with exactly the six actions. No means all of this: their own record names the commit of an apply of this cluster that finished, from a clean tree, and `HEAD` is that commit with a clean tree now. A preview or a declined prompt is not an apply.

- **Test: review.** autark8s records nothing about the last apply, noted for [#1158](https://github.com/a-h-i/autark8s/issues/1158).
- **Shown by:** review, not done yet: step 1.4 of the page. No test.

**6. What the reader types is what happens.** `no` changes nothing, and `yes` applies the plan that was shown.

- **Test: Go,** which exists: `TestSyncOnlyShowsATopologyEditUntilItIsAgreedTo` in `cli/autark8s/cmd/cluster_sync_test.go`.
- **Shown by:** `go test ./autark8s/cmd/ -run TestSyncOnlyShowsATopologyEdit`, passed on the tree of `4e299e45`; the command is unchanged.

**7. A reader who needs another host is stopped before anything changes.** Another host is iteration 3a's, with the dead host.

- **Test: review** for the text; **script** for the plan that names another host, which 4 refuses.
- **Shown by:** script: `mise run test mise-tasks/tests/develop-platform/e2e-run`, passed at `ffa12ab1` (a plan of another host is refused). Review, not done yet: the end of step 1.

**8. `move` and `move3` behave as before,** and the entry page still sends a reader with one lost control plane here.

- **Test: review.** Neither stage nor page changes, and the script tests of `tests/e2e/run` still pass.
- **Shown by:** review, not done yet: no move page or stage changed, and the entry page still links here. `mise run test mise-tasks/tests/develop-platform/e2e-run`, passed at `ffa12ab1`.

**9. Every stop says what to do next.**

- **Test: review.**
- **Shown by:** review, not done yet: the stop rule at the top of the page.

**10. Wrong members after the sync stop the reader.** They go on only with three voters, the old ID not among them, within the page's time. A stale, extra or unpromoted member is a stop: remove nothing by hostname and don't run the recovery again.

- **Test: script,** on the recorded member list, and on copies with the old ID and a learner.
- **Shown by:** script: `mise run test mise-tasks/tests/develop-platform/e2e-run`, passed at `ffa12ab1`, on the member lists from the run and copies with the old ID, a learner, an extra and a missing member. The run showed only the passing case.

## Cost

- **Machine time, estimated:** one clean run of 60 to 75 minutes on 34 GiB, then about 10 minutes on the kept cluster for the break of 2 and to record the outputs the script tests read.
- **Not run again:** `lost3`'s judgements that don't change. Its `bootstrap` and `member` breaks leave with the steps they break.

## What no run here shows

- A retry after a failed apply: nobody has seen a plain sync's retry plan. A recorded one would bring the retry back. How often a first apply fails is not known either.
- Losing the last control plane by name, or etcd's leader on purpose: each was run once by hand with a plain sync, and the stage does not repeat it.
- A disk that failed rather than was deleted.
- A large etcd: the runs held about 20 MB, so the new member caught up in seconds.
