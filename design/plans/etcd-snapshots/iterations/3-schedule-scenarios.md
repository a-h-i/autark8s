Status: approved 2026-12-31

# 3 · The schedule and its alert: scenarios

Outer interface: `etcd.backups` in `topology/clusters/<cluster>.yaml` ([design](../../../etcd-snapshots.md)), `autark8s cluster sync`, `autark8s check`, and the alert `EtcdSnapshotMissing`.

## Turning it on

1. **Snapshots without remembering.** Given a running cluster, when I state a schedule and a store, make the credential file, sync and push, then encrypted snapshots named `<cluster>-<time>.snap.zst.age` arrive in the bucket on the schedule, and no node restarts.
2. **Every admin can open one.** Given no `recipients`, then each admin's age key opens a scheduled snapshot. Given `recipients`, then those keys open it and no other.
3. **An admin leaves or joins.** Given a schedule, when I add or remove an admin, then `autark8s check` says that the snapshots still go to the old keys, until I sync.

## Refusals, before anything is written

4. **No credential.** Given a schedule without its credential file, when I sync, then it names the file and how to make it.
5. **Both kinds of age key.** Given admins with classic and post-quantum keys, when I sync, then it says who has which, and the two ways on.
6. **A setting that can't work:** a schedule that is not cron, an endpoint that is not https, or a missing bucket is refused by `autark8s check` and by sync.

## When it goes wrong

7. **Someone is told.** Given a schedule, when a due snapshot has not succeeded for two hours, or none was started, then `EtcdSnapshotMissing` fires, and it ends after the next good one. It holds for a schedule by the hour and by the week.

## What must not change

8. **A cluster without `etcd.backups`** gets no job, no namespace and no access to the Talos API, and its files stay as they are.
9. **Turning it off.** Given a schedule, when I take the section out, sync and push, then the job and its access to the Talos API are gone. The snapshots in the bucket and the credential file stay.
10. **The job can do nothing else.** Given a schedule, then the job's access takes a snapshot and nothing more, and no other namespace gets access. A patch of the project that opens the Talos API too is merged with it, and the page says so.

## Shown live, not by a test

- On the dev platform: turn it on, two scheduled snapshots arrive, one is downloaded, passes `verify` and is restored by the page. With classic keys, and once with post-quantum keys.
- The job is broken with a wrong credential, and the alert's expression becomes true in the cluster's metrics.
- The snapshot run by hand before risky work.

## Not covered

- How long snapshots are kept: the bucket's lifecycle rules decide.
- That a scheduled snapshot is whole: `verify` shows that when it is opened.
- A cluster that sends its metrics nowhere: nobody is told, and the page says so.
