# Tracking

Each page's state, then every open item. An item leaves this file when its change merges. Ids point into the two reviews of 2026-12-23, kept in the plan's `work/reports/` while the work runs: `A-` the proof audit, `R-` the reader review.

- **Proven:** run as written by a stage, every result judged, each judgement seen failing.
- **Fit:** an operator in an outage can follow it without guessing and without harm.

## Pages

| Page                                         | Stage             | Proven                                                        | Fit           | Published                       |
| -------------------------------------------- | ----------------- | ------------------------------------------------------------- | ------------- | ------------------------------- |
| `troubleshooting/control-plane-failed.md`    | none              | no stage runs it                                              | no            | yes                             |
| `runbooks/move-a-control-plane.md`           | `move`, `move3`   | with gaps                                                     | usable, heavy | yes                             |
| `runbooks/replace-a-lost-control-plane.md`   | `lost3`           | with gaps; fails when the first control plane is the lost one | close         | yes, and missing from the index |
| `runbooks/restore-etcd-from-a-snapshot.md`   | `restore`         | with gaps                                                     | no            | yes                             |
| `runbooks/restore-a-lost-control-plane.md`   | `lost`            | same host with gaps; another host once by hand                | close         | in #1054                        |
| `runbooks/rebuild-a-lost-control-plane.md`   | `rebuild`         | not yet: one clean run before later edits                     | no            | not pushed                      |
| `procedures/recover-etcd-from-a-snapshot.md` | `restore`, `lost` | with gaps                                                     | yes           | in #1054                        |
| A dead host                                  | none              | not run                                                       | no page       | no                              |
| Three control planes, quorum lost            | none              | by hand, no stage                                             | no page       | no                              |

## Iteration 0: land what is built

| Item                                                                                             | Kind   | State                       |
| ------------------------------------------------------------------------------------------------ | ------ | --------------------------- |
| #1054: checks pass; reviewed by its worker's own reviewer only                                   | review | waits for the lead's review |
| Rebuild: four breaks and a clean run after the last edits                                        | prove  | running                     |
| A-B3: the `rebuild` stage writes into the real runtime folder (`tests/e2e/lib.sh` leaves it out) | fix    | with the worker             |
| A-B1: the stage removes `Failed` pods, the page has no such step                                 | fix    | with the worker             |

## Iteration 1: no page leads into harm

| Item                                                                                                                                                                                               | Kind                                    | State                                                                                                          |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| A-R1, R-B4: the replace page's first command asks the first control plane by name, and fails when that one is lost; `eval` hides it and `kubectl` uses another config. Both reviews, from the code | fix, then prove with the first one lost | the limit is stated in [#1056](https://github.com/a-h-i/autark8s/pull/1056); the working steps need a run (1b) |
| A-E1, R-B1: the restore page wipes etcd before checking that the snapshot exists, is not empty, and that etcd cannot simply be started                                                             | fix                                     | in [#1056](https://github.com/a-h-i/autark8s/pull/1056), text only, not run                                    |
| R-B2: the rebuild page starts an empty etcd without a last look for a snapshot kept elsewhere                                                                                                      | fix                                     | with the worker of iteration 0: the page is not on `main`                                                      |
| R-B3: the rebuild page has the dry run and `--apply` in one block, the warning below it                                                                                                            | fix                                     | with the worker of iteration 0: the page is not on `main`                                                      |
| R-S10, A-X4: plain `cluster sync` asks and applies on yes; the pages say "apply nothing" and never "answer no"                                                                                     | fix, on every page                      | in [#1056](https://github.com/a-h-i/autark8s/pull/1056), text only, not run                                    |
| A-X1: on macOS the snapshot's folder may not be `$XDG_RUNTIME_DIR`                                                                                                                                 | fix                                     | in [#1056](https://github.com/a-h-i/autark8s/pull/1056), text only, not run                                    |
| R-B6, A-T1: a VM that is only shut off has no case, and the nearest rows wipe or rebuild                                                                                                           | fix                                     | in [#1056](https://github.com/a-h-i/autark8s/pull/1056), text only, not run                                    |
| R-S13, A-B2: the rebuild page does not warn that stateful apps start empty before their data is restored                                                                                           | fix                                     | with the worker of iteration 0: the page is not on `main`                                                      |
| R-S6: the replace page has no row in `docs/runbooks/README.md`                                                                                                                                     | fix                                     | in [#1056](https://github.com/a-h-i/autark8s/pull/1056), text only, not run                                    |
| R-B5: the entry page says in a passage what is known for a dead host, and what not to do, until iteration 3                                                                                        | write                                   | in [#1056](https://github.com/a-h-i/autark8s/pull/1056), text only, not run                                    |
| A hunch from #1056's worker: in a replacement where the new control plane sorts first by name, `talos_cluster`'s `node` becomes the new, empty control plane                                       | discover, in 1b's run                   | open                                                                                                           |
| The commands #1056 adds before the wipe (`test -s` on the snapshot, `service etcd`, `logs etcd`, `KUBECONFIG=/dev/null`, the macOS line) are run by no stage                                       | prove, in iteration 4                   | open                                                                                                           |

## Iteration 2: fit for the reader

| Item                                                                                                                                         | Kind                             | State                                |
| -------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------- | ------------------------------------ |
| The frame of a page, on the entry page and one runbook                                                                                       | design                           | waits for the editor; Ahmed approves |
| R-S1 to S4: the entry page as questions in order; every case names its number of control planes; no case without a row                       | write                            | open                                 |
| R-S5: new names for the recovery pages, with redirects from the old ones                                                                     | decide, then write               | open                                 |
| R-S20, S22: taking a snapshot becomes a procedure, used by the reboot, the upgrade, the move and the restore                                 | write                            | open                                 |
| The Talos upgrade and the reboot procedures name the snapshot's folder wrongly for macOS, as the restore page did                            | fix, with the snapshot procedure | open                                 |
| R-S19: the pages say that nothing takes a snapshot on a schedule                                                                             | write                            | open                                 |
| R-S8: each page says how long it takes                                                                                                       | write                            | open                                 |
| R-S9, S24, S25: the trigger says only the trigger; the test's record moves to `dev-platform-tests.md`; how the tool works moves to `design/` | write                            | open                                 |
| R-S12, S21: each "don't" says what to do instead, and each step where to look when it fails                                                  | write, some need a run           | open                                 |
| R-S15 to S18, A-M3: every placeholder defined, readable with the API down; the snapshot's name the same on every page                        | write                            | open                                 |
| R-S14, A-M4: the move's point of no return has its gate, the snapshot's check included                                                       | write                            | open                                 |
| R-S7: the index groups the recovery pages and points at the entry page                                                                       | write                            | open                                 |
| R-S26: "never an agent" leaves the operator's page; the secrets page says what the three pages link to it for                                | write                            | open                                 |
| A live walk of each case by an agent with only the published pages                                                                           | verify                           | open                                 |

## Iteration 3: a dead host

Discovery done 2026-12-23, on the dev platform, one control plane and three on three hosts. The path that works: forget the host's module in the state, take the host out of `hosts` and give the control plane a live host, `cluster sync`, `host configure` on each live host that runs a control plane, `cluster sync` again; then the recovery page of the case. `talos_cluster` was never created or replaced.

| Item                                                                                                                                                                                                          | Kind         | State          |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------ | -------------- |
| 3a: the page "the host is gone for good", and the entry page's route to it                                                                                                                                    | write        | open           |
| 3a: an e2e stage that loses a host for good, with its breaks                                                                                                                                                  | prove        | open           |
| 3a: the recovery from a snapshot restarts the kubelet on each worker; without it the Cilium restart hung in one run                                                                                           | write, prove | open           |
| 3a: the page says never to let the old host back on the network or unlock it before it is wiped; seen: two control planes with one address, and `sync` saying "No changes"                                    | write        | open           |
| 3a: `docs/project/topology.md:71` gets the dead-host exception; the entry page says `check` passes with a dead host                                                                                           | write        | open           |
| 3c: `cluster forget-host`: dry by default, lists what the state holds on the host, refuses while the topology uses the host or the host answers, asks for its name                                            | build        | open, after 3a |
| Not run: the path without a snapshot starting from its own dead host; a dead host with data disks or only workers; two clusters on one dead host; a wiped server rejoining under the same name; real hardware | verify       | open           |
| Both CoreDNS pods can sit on one control plane, so losing its host stops DNS in the cluster until they move                                                                                                   | decide       | open, to Ahmed |

## Iteration 3b: quorum lost

The discovery is done, by hand on the dev platform with the worker's own commands: every case it ran came back with today's commands. No case gets a page of its own. No stage runs any of it yet.

| Item                                                                                                                                                                                                                                                                                                                | Kind                | State       |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- | ----------- |
| The entry page asks whether the stopped control planes can be started again, before it sends anyone to the etcd restore                                                                                                                                                                                             | write               | open        |
| The etcd restore says to keep the lost control planes off, or wiped, before the survivor is recovered; seen: two clusters behind one API name, a lost write, and sync saying nothing changed                                                                                                                        | write and prove     | open        |
| The etcd restore covers a running control plane without quorum: `etcd status` as the check, the snapshot before any restart, the copy of etcd's `db` file with `--recover-skip-hash-check` after one, no Cilium restart, and a sync answered yes that makes the lost ones again                                     | write and prove     | open        |
| The same with the lost control planes' hosts dead: recover first, then the dead-host steps for both hosts; ends with one control plane                                                                                                                                                                              | write and prove     | open        |
| Going from one control plane back to three on new hosts after that                                                                                                                                                                                                                                                  | prove               | not run     |
| A stage that loses two of three control planes and runs the etcd restore page                                                                                                                                                                                                                                       | prove               | open        |
| The two recovery pages cover every control plane lost: one is recovered or bootstrapped, the others join                                                                                                                                                                                                            | write               | open        |
| A stage that loses all three control planes and recovers from a snapshot                                                                                                                                                                                                                                            | prove               | open        |
| A stage that loses all three control planes and rebuilds without a snapshot                                                                                                                                                                                                                                         | prove               | open        |
| The page that recovers from a snapshot restarts the kubelet on each worker (two discoveries agree on the restart), and its check starts a new pod. Without the restart, with every node `Ready`: new pods stayed `Pending` in the lost-quorum run, and the old Cilium pod stayed `Terminating` in the dead-host run | write and prove     | open        |
| A damaged snapshot: `bootstrap` exits 0 and etcd fails afterwards, and the good file is then refused until another wipe. The pages keep the snapshot, and check `service etcd` after `bootstrap`                                                                                                                    | write and prove     | open        |
| A warning: a plain `talosctl bootstrap` on a new control plane while a survivor holds data starts an empty cluster                                                                                                                                                                                                  | write               | open        |
| Whether a survivor that lagged misses the last writes                                                                                                                                                                                                                                                               | discover            | not checked |
| The replace page says a plain sync would only start an unconfigured VM; one run replaced a lost member that way (not the leader). This replaces A-R2's hunch; the stage proof stays open                                                                                                                            | prove, then correct | open        |
| The four runbooks take their new names, with a `was:` for the two that are published; the two recoveries are renamed in #1054 and #1081                                                                                                                                                                             | write               | open        |
| `concepts/etcd-and-quorum`: what etcd is, what quorum is, how many control planes can be lost, what a snapshot is; no commands, so no live proof                                                                                                                                                                    | write               | open        |

For whoever writes the stages:

- Runs of the `small` fixture share one Talos cluster ID, and the public discovery service listed another run's node as a member. No harm was seen; a stage that reads `get members` could be confused.
- The run had one worker, and its claim was a hand-made `hostPath` volume.

Not run: every control plane's host dead; a rebooted host bringing its control planes back.

## Iteration 4: proven as written

| Item                                                                                                                                             | Kind               | State |
| ------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------ | ----- |
| A-M1: the move's hazard step passes whichever way it turns out ([#995](https://github.com/a-h-i/autark8s/issues/995)); `move3` shares it         | prove              | open  |
| A-X2, X3: `cluster kubeconfig` returns before the API answers and `cluster talosconfig` does not wait; the stages hide both with their own waits | fix, then prove    | open  |
| A-M2: "the API answered at every check" is one check that allows three minutes                                                                   | prove, or reword   | open  |
| A-M5: the CA keys the old host may still hold after a move ([#956](https://github.com/a-h-i/autark8s/issues/956))                                | decide, then write | open  |
| A-R2: the replace page's reasons for not applying sync's plan contradict the code; a plain apply replaced a lost member once, see iteration 3b   | discover           | open  |
| A-R3 to R5: the replace page's checks differ from what the stage runs and judges                                                                 | fix                | open  |
| A-E3: the restore was run on a healthy etcd that was wiped, never on a broken one                                                                | prove              | open  |
| A-L1: the control plane back on another host: once by hand, no wait for the TTL, the old host's proxy never configured                           | prove              | open  |
| A-L2: "a volume claim is bound again, with its data" was shown for a hand-made `hostPath` volume, not TopoLVM                                    | prove              | open  |
| A-B4: "the worker does not join by itself" is printed, not judged                                                                                | prove              | open  |
| A-P1, [#1027](https://github.com/a-h-i/autark8s/issues/1027): the Cilium fault's cause is unknown; seen with one worker                          | discover           | open  |
| One worker only: "do this for each worker" was never run with two                                                                                | prove              | open  |
| `move3`: the breaks `api` and `disk` were not seen failing                                                                                       | prove              | open  |

## Later

| Item                                                                                                                                                                                                                     | Kind  |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----- |
| Scheduled snapshots ([#1029](https://github.com/a-h-i/autark8s/issues/1029))                                                                                                                                             | build |
| `cluster sync` refuses to replace `talos_cluster`, and to start a reset control plane                                                                                                                                    | build |
| A shell cannot reach the wrong cluster: [#1061](https://github.com/a-h-i/autark8s/issues/1061) and [#1065](https://github.com/a-h-i/autark8s/issues/1065), built together; no page workaround for #1065 (`decisions.md`) | build |
| The pages' checks as one command                                                                                                                                                                                         | build |
