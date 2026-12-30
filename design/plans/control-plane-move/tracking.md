# Tracking

Each page's state, then every open item, as read on `main` on 2026-12-26. An item leaves this file when its change merges. Ids point into the two reviews of 2026-12-23, which are comments on [#1160](https://github.com/a-h-i/autark8s/issues/1160): `A-` the proof audit, `R-` the reader review.

- **Proven:** run as written by a stage, every result judged, each judgement seen failing.
- **Fit:** an operator in an outage can follow it without guessing and without harm. No page is called fit before the walk by an agent.

## Pages

All are published.

| Page                                                                               | Stage                                                                                                       | Not proven or not covered                                                                                                                                |
| ---------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `troubleshooting/control-plane-failed.md`                                          | parts, by `quorum`                                                                                          | its questions are run by no stage                                                                                                                        |
| `troubleshooting/control-plane-vm-stopped.md`                                      | `quorum`                                                                                                    | what an operator answers in step 1, and an old VM that comes back after a recovery                                                                       |
| `runbooks/move-a-control-plane.md`                                                 | `move`, `move3`                                                                                             | what the old VM does if a sync starts it again                                                                                                           |
| `runbooks/control-plane-failure/replace-a-control-plane-while-etcd-has-quorum.md`  | `lost3`                                                                                                     | another host than the lost one's: the page stops the reader                                                                                              |
| `runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md`              | `restore`, `survivor`, also `--dead`, `lost --three --one-left broken` (not run yet)                        | an etcd that has no data or can't start beside a host that is gone for good                                                                              |
| `runbooks/control-plane-failure/recover-every-control-plane-with-a-snapshot.md`    | `lost`, also `--three` and `--dead`, `deadhost-snapshot`                                                    | another host while the old one lives was run once by hand                                                                                                |
| `runbooks/control-plane-failure/recover-every-control-plane-without-a-snapshot.md` | `rebuild`, also `--three` and `--dead`, `deadhost-no-snapshot`                                              | another host while the old one lives                                                                                                                     |
| `runbooks/control-plane-failure/recreate-a-cluster.md`                             | `rebuild --three --one-left`                                                                                | an etcd that says `Failed`; a second sync that changes nothing after a broken etcd; a cluster's only control plane; TopoLVM volumes; OpenBao coming back |
| `runbooks/remove-a-host-that-is-gone-for-good.md`                                  | `deadhost`, `deadhost-snapshot`, `deadhost-no-snapshot`, and `survivor`, `lost` and `rebuild` with `--dead` | its last step, the erased drives; a dropped control plane while etcd has quorum; data disks                                                              |
| `procedures/start-etcd-from-a-snapshot.md`                                         | `restore`, `lost`                                                                                           | more than one worker                                                                                                                                     |
| `procedures/take-an-etcd-snapshot.md`                                              | `restore`, `lost`                                                                                           |                                                                                                                                                          |

## Iteration 2: fit for the reader

| Item                                                                                                                                                                                                                                | Kind   |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------ |
| The walks left: the etcd restore, stopped control planes, and the entry page's new routes, now that 3a and 4b are merged. One of three lost, and the only control plane lost with a snapshot and without, were walked on 2026-12-27 | verify |

## Iteration 3a: a dead host

| Item                                                                                                      | Kind  |
| --------------------------------------------------------------------------------------------------------- | ----- |
| A dead host with data disks, a control plane dropped while etcd has quorum, two clusters on one dead host | prove |

## Iteration 3b: quorum lost

| Item                                                                                                                                                                                                                                   | Kind     |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| Several control planes lost, one left whose etcd has no data or can't start, and a snapshot nobody has tried: the restore page has the steps, and `lost --three --one-left broken` is their stage. Its first run and its break are due | prove    |
| The same with a lost one's host gone for good: the pages stop this reader                                                                                                                                                              | none now |
| Whether a survivor that lagged misses the last writes                                                                                                                                                                                  | discover |
| Deferred: a damaged snapshot retried; a survivor that restarted                                                                                                                                                                        | none now |

## Iteration 4: proven as written

| Item                                                                                                                                                                                                          | Kind     |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| A-M5, [#956](https://github.com/a-h-i/autark8s/issues/956): the CA keys and etcd's data an old host still holds                                                                                               | write    |
| A-X2, X3: the stages wait for the API themselves, where the pages have the reader repeat the command                                                                                                          | prove    |
| [#1088](https://github.com/a-h-i/autark8s/issues/1088): the restart check of `restore`, `lost` and `rebuild` adds up all counts, so one pod's restart can hide another's; the stricter one is only in `move3` | prove    |
| A-E3: the restore from a snapshot was run on a healthy etcd that was wiped, never on a broken one. `rebuild --three --one-left broken` runs the wipe on one, without a snapshot                               | prove    |
| A-L1: a recovery on another host, once by hand: no wait for the DNS record's TTL, and the old host's proxy never configured                                                                                   | prove    |
| A-L2: a volume claim that is bound again was shown for a hand-made `hostPath` volume, not TopoLVM                                                                                                             | prove    |
| A-B4: "the worker does not join by itself" is printed, not judged                                                                                                                                             | prove    |
| [#1027](https://github.com/a-h-i/autark8s/issues/1027): why a worker's Cilium has no backend for the API after a restore. The pages carry the restart                                                         | discover |
| "Do this for each worker" was never run with two                                                                                                                                                              | prove    |
| `move3`: the breaks `api` and `disk` have no recorded failure                                                                                                                                                 | prove    |
| The etcd restore's checks before the wipe that no stage runs, such as `logs etcd`                                                                                                                             | prove    |
| A hunch: when a move's new control plane sorts first by name, `talos_cluster`'s `node` becomes the new, empty one                                                                                             | discover |
