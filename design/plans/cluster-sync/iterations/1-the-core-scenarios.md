# 1 · The core: scenarios

Status: approved 2027-01-01, by the line lead under the mandate in [#2249](https://github.com/a-h-i/autark8s/issues/2249)

`cluster upgrade` and `cluster sync` move onto the new core, and the operator sees no difference. "The same" means the same words on the same stream (standard output or error), the same questions, the same order of changes and the same exit code, for the same project and cluster.

**No test today** marks a gap. Its test is written first and passes on the old code, in a commit before the move.

## What the design has and this iteration leaves out

Each of these would change what the operator sees, so it comes later:

- **The order of the reads stays today's:** the DNS, then TopoLVM's volumes, then OpenTofu.
- **No second read of the cluster just before a step,** and none after Ctrl-C.
- **A refusal on versions keeps today's precedence and wording,** also where two rules refuse at once.
- **"No skipped minor" is a guard of sync's chain only.** In `cluster upgrade`, `talosctl`'s dry run refuses it in its own words.
- **Saving files in a sync compares nothing with what was read.** It still refuses two paths that are one file, and a file to create that is already there, before the DNS changes. Other commands save as they do today.

## First pull request: `cluster upgrade`

1. **No access is left behind.** Given any run of `cluster upgrade`, when it ends, fails or is interrupted, then the folder with its 12-hour admin certificate is gone. _No test today._
2. **Ctrl-C ends it without another look at the cluster.** Given an upgrade under way and a node that is not `Ready`, when I press Ctrl-C, then it lists what this run finished and how to carry on. It reads nothing more from the cluster and says nothing of that node. _No test today._

**Held by today's tests,** which pass unchanged:

- A dry run that fails ends it before the question, in `talosctl`'s own words: `TestUpgradeShowsWhyTheDryRunFailedAndUpgradesNothing`.
- A lost node or an unhealthy etcd is named and never refused: `TestUpgradeReportsAFaultBeforeTheQuestionAndRefusesNothing`, `TestAnUpgradeStartsWithTheFirstControlPlaneLost`.
- A stop lists what is done before anything else is read: `TestAFailedUpgradeListsWhatIsDoneBeforeTheCheckStarts`.
- A kubelet left behind fails the command, and other faults don't: `TestWhatTheReadAfterAnUpgradeFinds`.

**Live proof:** every step of `tests/e2e/run upgrade` passes. `dryrun`, `interrupt`, `resume` and `again` are this command's. With `--keep`, no `.private.*` folder is left in the run's runtime folder, looked at by hand before the cleanup.

## Second pull request: `cluster sync`

3. **The whole output is the same.** Given a sync that changes DNS, files and VMs and upgrades first, when I run it without `--apply` and then with it, then each stream is the same as before the move, line for line. _No test today:_ the tests look for single lines, mostly with both streams joined.
4. **DNS that can't be read ends the sync early.** Given files to change and a DNS provider that refuses to list its records, when I run sync, then I still see which files would change and how to write them alone. Nothing is asked, OpenTofu is not started, and nothing changes. _No test today._
5. **DNS that can't be changed stops what follows.** Given a plan with DNS, files and VMs, when the provider refuses a record after my yes, then no file is written and OpenTofu applies nothing. Sync fails with the provider's reason. _No test today,_ nor one that DNS comes before the files.
6. **The VMs get a fresh certificate.** Given an upgrade that outlasts the certificate OpenTofu planned with, when sync goes on to the VMs, then OpenTofu applies the saved plan with a new one. _No test today._
7. **Ctrl-C just after an upgrade is still a stop.** Given a sync with only an upgrade to do, when I press Ctrl-C while it looks at the nodes after it, then it says that the cluster is upgraded, and exits as interrupted. `cluster upgrade` exits 0 there. _No test today._
8. **An edit during the sync no longer stops it.** Given a sync that waits for my answer, when I save a change to the topology and then say yes, then it makes the changes it showed and not my edit, also where it writes the file that I edited. Its help says not to edit the project during a sync. _New: today it refuses._

**Held by today's tests,** which pass unchanged:

- A refused or unreadable plan asks and changes nothing: `TestSyncRefusesAPlanThatDeletesDNSBeforeItConfirms`, `TestSyncAppliesNothingWhenItCantReadThePlan`, and the tests of `cluster_sync_skew_test.go`, which hold the wording of each refusal.
- An upgrade that fails or is interrupted leaves the plan undone and names the way on: `TestAnUpgradeThatStopsLeavesThePlanAndTheNextSyncCarriesOn`, `TestAnInterruptStopsTheSync`.
- Only the saved plan is applied, and never a second one: `TestAPlanThatCannotBeAppliedAfterTheUpgradeIsNotMadeAgain`.
- A lost node or no quorum means no upgrade, and the rest goes on: `TestSyncStartsALostNodeWhoseDiskIsThereOnAnyVersion`, `TestNoUpgradeWhileEtcdHasNoQuorum`.
- Files stay written when OpenTofu's apply fails: `TestSyncWritesTheFilesWhenTheApplyFails`.
- Ctrl-C during the apply waits for OpenTofu: `TestCtrlCDuringAnApplyReachesTofuOnceAndWaitsForIt`.

**Live proof:** every step of `tests/e2e/run upgrade` passes again. It makes a new cluster with sync, then runs `preview`, `cutoff`, `carried`, `sync`, `skew` and `settled`.

## Read one by one

1, 5 and 6: a mistake there leaves admin access on the workstation, changes VMs behind DNS that is not there, or stops a sync halfway after a long upgrade.

## Not shown live

A yes typed at a terminal, a lost node and etcd without quorum. The tests stand in for them, as today.
