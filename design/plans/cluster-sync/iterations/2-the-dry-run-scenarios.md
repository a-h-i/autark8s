# 2 · The new dry run: scenarios

Status: approved 2027-01-01, by the line lead under the mandate in [#2249](https://github.com/a-h-i/autark8s/issues/2249)

Built: [the list](../../../cluster-plans.md#the-list), and [the trace](../../../cluster-plans.md#the-trace).

`cluster sync` shows one numbered list of what it will do, in the order it does it. The full output of OpenTofu and `talosctl` moves behind `--verbose`, and `--trace <file>` records the run.

## What a sync prints

A new Kubernetes minor, a new app zone, a new worker, and a data disk taken from `worker-1`:

```text
ci: 4 changes

 1. Kubernetes v1.36.8 -> v1.37.4, one component and one node at a time
 2. DNS: app zone shop.example.net made and delegated    after 1
 3. Files: 2 written                                     after 2
 4. Machines                                             after 3
      make worker-2 on host-4
      change the config of worker-1
      DELETE worker-1's data disk `fast` on host-1

If a step fails, those after it are not started.

this deletes volumes of ci:
    worker-1's data disk `fast` on host-1
  make sure no valuable data is left on these disks before you apply
upgrade ci to Kubernetes v1.37.4 and then make these changes? [y/N]
```

- **Files are counted.** Their names are under `--verbose`, and each is named when it is written.
- **DNS:** an app zone is one line. A change of the API's record and every delete have a line of their own, also without `--verbose`.
- **Before a slow read,** a line on standard error says what sync waits for, such as OpenTofu's plan or the images that `talosctl`'s dry run pulls to every node.

## Scenarios

1. **The list is the plan.** Given the sync above, when I run it, then I see that list and one question, without OpenTofu's plan or `talosctl`'s dry run. After my yes the steps run in that order.
2. **What can cost data stands just above the question.** Given a plan that deletes a disk, when the list is shown, then the step names the disk, and today's warning follows the list. The same holds for every warning of today: a control plane that is lost, shorter retention, TopoLVM or the trust bundle going away.
3. **A change that sync has no words for is never hidden.** Given a resource of my own in the cluster's OpenTofu root, when the plan changes it, then its address and what happens to it are a line under Machines.
4. **`--verbose` shows everything.** Given the same sync, when I add `--verbose`, then OpenTofu's whole plan, `talosctl`'s dry run, the name of each file and each DNS change come first, and the same list and question last.
5. **A failure needs no second run.** Given an OpenTofu plan or a `talosctl` dry run that fails, when I run sync without `--verbose`, then I see what the tool said, and nothing is asked or changed.
6. **`--trace` tells what happened.** Given a sync with `--trace sync.trace`, when it ends, fails or is killed, then the file has, in order and with times, what was read, the plan, how each step ended and why, and every command with its arguments, exit code and duration. Only I can read the file, and sync says that it names hosts, addresses and domains. A path that exists or can't be written is refused before anything is read.
7. **A trace holds no secret.** Given a sync that decrypts files and uses DNS and state credentials, when I search its trace for any of those values, then none is there. It never has an environment, standard input or what a command printed, except the error that sync itself shows, without what it quotes from a tool.

## What stays as it is

- **Held by tests that pass unchanged:** what is refused and its wording, the order of the steps, the questions, the exit codes, the wording of the delete warnings, the notes on versions on standard error, `nothing changed`, and what is printed after the yes.
- **A sync that ends before it has a plan** still names the files that would change, and `--files-only`.

## Tests that change, because the output does

Only what they expect to be printed changes. None loses what it holds of calls, files, refusals or exit codes.

- **The whole output:** `TestASyncWithEveryKindOfChangePrintsTheSameOnEachStream` and its two transcripts. Today's text moves to a `--verbose` run.
- **OpenTofu's plan is expected without `--verbose`:** `TestSyncOfAnUnchangedClusterShowsAnEmptyPlanAndAsksNothing`, `TestSyncOnlyShowsATopologyEditUntilItIsAgreedTo`, `TestSyncListsTheVolumesOfAClusterThatLosesTopoLVMAndStillRemovesIt`, `TestSyncNamesEachVolumeThePlanDeletesBeforeItApplies`, `TestSyncSaysWhatLeavesWithTheLastRootBeforeItApplies`, and the helper `refused` of the version tests.
- **`would upgrade` or `talosctl`'s dry run is expected:** `TestOneSyncUpgradesAndThenAppliesThePlan`, `TestANoOrADryRunChangesNoVersionAndNothingOfThePlan`, `TestABumpAloneUpgradesWithinAMinorAndAcrossOne`, `TestASyncWithNothingToApplyUpgradesAlone`, `TestWhatIsNotHealthyIsNamedBeforeTheQuestion`, `TestSyncUpgradesBeforeAnAddedNodeJoins`.
- **`would change <file>` or `dns: would` is expected:** the tests in `cluster_sync_dns_test.go`, `cluster_dns_writer_add_acceptance_test.go` and `cli/tests/ingest` that run a whole sync, and `TestSyncWritesTheCACertificateOfARotatedCAOnTheYesAndCheckLeavesIt`. They ask with `--verbose`.
- **A test that expects a line to be absent** (`would upgrade`, `dns: would`) has to look for the new words, or it passes for nothing.

**The pages that tell the operator to read the plan** get `--verbose` in the same pull request, with the live stages that run their commands: moving, replacing and recovering control planes, removing a worker, creating a cluster, upgrading Kubernetes.

## Live proof

- **`tests/e2e/run upgrade`, every step.** `preview` and `sync` judge the list, and `sync` also runs with `--verbose` to find each component's change. `cutoff` and `carried` run with `--trace`.
- **By hand, in those two traces (`--keep`):** the interrupted one ends with the upgrade cut off and the later steps not started. The other has the upgrade, then OpenTofu's apply, with the versions before and after. Both have mode `0600`. A search for the cluster's Talos keys, the state credentials and the DNS credentials finds nothing.

**Not shown live:** the runbook stages that now use `--verbose`, such as `move` and `lost3`, a yes typed at a terminal, and a sync that is killed.

## Left out

- **Steps that go on after another fails,** and with them one step for each DNS action: iteration 3. Until then every step waits for the one before it.
- **A new read of the cluster just before a step.** The trace has what a sync reads today.
- **All refusals at once.** Which one is shown, and in which words, stays.
- **Branches, hosts, etcd snapshots, Talos, commit and push,** which come with their own iterations.
- **`cluster upgrade`, `--check` and `--files-only`:** their output stays, and they get neither flag.

## Also in this iteration

`upgrade-sync` in `tests/e2e/upgrade.sh` first waits until the control planes have settled after `upgrade-carried`, then notes the restarts, and asserts no less than today.

## Read one by one

2, 3 and 7: a mistake there deletes a disk nobody saw, hides a change, or writes a secret to a file.
