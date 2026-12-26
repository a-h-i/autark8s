# Tracking

Each page's state, then every open item, as read on `main` on 2026-12-26. An item leaves this file when its change merges. Ids point into the two reviews of 2026-12-23, which are comments on [#1160](https://github.com/a-h-i/autark8s/issues/1160): `A-` the proof audit, `R-` the reader review.

- **Proven:** run as written by a stage, every result judged, each judgement seen failing.
- **Fit:** an operator in an outage can follow it without guessing and without harm. No page is called fit before the walk by an agent.

## Pages

All are published.

| Page                                                         | Stage              | Not proven or not covered                                                                                        |
| ------------------------------------------------------------ | ------------------ | ---------------------------------------------------------------------------------------------------------------- |
| `troubleshooting/control-plane-failed.md`                    | parts, by `quorum` | its questions are run by no stage. A dead host, and several lost with one that still runs, end at "ask for help" |
| `troubleshooting/control-plane-vm-stopped.md`                | `quorum`           | what an operator answers in step 1, and an old VM that comes back after a recovery                               |
| `runbooks/move-a-control-plane.md`                           | `move`, `move3`    | the hazard step passes either way ([#995](https://github.com/a-h-i/autark8s/issues/995))                         |
| `runbooks/replace-a-control-plane-while-etcd-has-quorum.md`  | `lost3`            | another host than the lost one's: the page stops the reader                                                      |
| `runbooks/restore-etcd-after-quorum-is-lost.md`              | `restore`          | a cluster of three; an etcd that is broken rather than wiped                                                     |
| `runbooks/recover-every-control-plane-with-a-snapshot.md`    | `lost`             | a cluster of three; another host was run once by hand                                                            |
| `runbooks/recover-every-control-plane-without-a-snapshot.md` | `rebuild`          | a cluster of three; another host                                                                                 |
| `procedures/start-etcd-from-a-snapshot.md`                   | `restore`, `lost`  | more than one worker                                                                                             |
| `procedures/take-an-etcd-snapshot.md`                        | `restore`, `lost`  |                                                                                                                  |

## Iteration 2: fit for the reader

| Item                                                                                                                                                                                                                                                                                                                                                                                                                                      | Kind   |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------ |
| [#1317](https://github.com/a-h-i/autark8s/issues/1317): the two recover-every-control-plane pages and the replace page miss parts of the frame, don't all say where `<ip>` comes from, and say "both checks" of three. It waited for [#1311](https://github.com/a-h-i/autark8s/pull/1311), which has merged. Their titles stay: [a name is ahead of its text](decisions.md#the-names-say-the-case-and-etcd-and-quorum-get-a-concept-page) | write  |
| R-S19: the entry page and the snapshot procedure say that nothing takes a snapshot on a schedule                                                                                                                                                                                                                                                                                                                                          | write  |
| R-S7: the runbooks' index groups the recovery pages and points at the entry page                                                                                                                                                                                                                                                                                                                                                          | write  |
| A live walk of each case by an agent with only the published pages                                                                                                                                                                                                                                                                                                                                                                        | verify |

## Iteration 3a: a dead host

What the discovery showed is in [findings.md](findings.md#a-dead-host).

| Item                                                                                                                                                                                                                        | Kind  |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----- |
| The page "the host is gone for good", and the entry page's route to it                                                                                                                                                      | write |
| A stage that loses a host for good, with its breaks                                                                                                                                                                         | prove |
| The page says never to let the old host back on the network, or unlock it, before it is wiped. `autark8s host wipe` and [the retire page](../../../docs/runbooks/retire-a-host.md) exist since for a host that still starts | write |
| `docs/project/topology.md` says to keep a host listed until its last VM has moved off: it gets the dead host's exception. The entry page says that `check` passes with a dead host                                          | write |

## Iteration 3b: quorum lost

| Item                                                                                                                                                                                   | Kind            |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------- |
| 4b: the etcd restore covers a running control plane without quorum, and a sync answered yes makes the lost ones again; a stage that loses two of three                                 | write and prove |
| 6: the same with the lost control planes' hosts dead, after 3a                                                                                                                         | write and prove |
| Whether a survivor that lagged misses the last writes                                                                                                                                  | discover        |
| Deferred by [the cut](iterations/3b-quorum-lost.md#the-choices): every control plane of three lost, with a snapshot and without; a damaged snapshot retried; a survivor that restarted | none now        |

## Iteration 4: proven as written

| Item                                                                                                                                                                                                          | Kind     |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| A-M1, [#995](https://github.com/a-h-i/autark8s/issues/995): the move's hazard step passes whichever way it turns out; `move3` shares it. `lost3` no longer does                                               | prove    |
| A-M5, [#956](https://github.com/a-h-i/autark8s/issues/956): the CA keys and etcd's data an old host still holds                                                                                               | write    |
| A-X2, X3: the stages wait for the API themselves, where the pages have the reader repeat the command                                                                                                          | prove    |
| [#1088](https://github.com/a-h-i/autark8s/issues/1088): the restart check of `restore`, `lost` and `rebuild` adds up all counts, so one pod's restart can hide another's; the stricter one is only in `move3` | prove    |
| A-E3: the restore was run on a healthy etcd that was wiped, never on a broken one                                                                                                                             | prove    |
| A-L1: a recovery on another host, once by hand: no wait for the DNS record's TTL, and the old host's proxy never configured                                                                                   | prove    |
| A-L2: a volume claim that is bound again was shown for a hand-made `hostPath` volume, not TopoLVM                                                                                                             | prove    |
| A-B4: "the worker does not join by itself" is printed, not judged                                                                                                                                             | prove    |
| [#1027](https://github.com/a-h-i/autark8s/issues/1027): why a worker's Cilium has no backend for the API after a restore. The pages carry the restart                                                         | discover |
| "Do this for each worker" was never run with two                                                                                                                                                              | prove    |
| `move3`: the breaks `api` and `disk` have no recorded failure                                                                                                                                                 | prove    |
| The etcd restore's checks before the wipe that no stage runs, such as `logs etcd`                                                                                                                             | prove    |
| A hunch: when a move's new control plane sorts first by name, `talos_cluster`'s `node` becomes the new, empty one                                                                                             | discover |
