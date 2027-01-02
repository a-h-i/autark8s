# 3 · Steps that go on: scenarios

Status: approved 2027-01-01, by the line lead under the mandate in [#2249](https://github.com/a-h-i/autark8s/issues/2249)

When a step of `cluster sync` fails, only what needs it is held, and the rest goes on. The end of the output says what was done, what failed and why, what was held and by what, and how to go on.

## Scenarios

### 1. The end says what happened

Given a sync with these changes:

```text
ci: 5 changes

 1. DNS: app zone shop.example.net made and delegated
 2. DNS: change api.ci.infra.example.com A to 203.0.113.6, 203.0.113.7, from 203.0.113.6
 3. Files: 2 written
 4. Machines                                                                                after 2
      make cp-2 on host-4
 5. DNS: DELETE old.ci.infra.example.com A 203.0.113.9 from ci.infra.example.com at main    after 4

What needs a step that fails is held, and the rest goes on.
```

When I say yes, and the DNS server refuses the change of the API's record, then the app zone and the files are made, and no VM and no delete is. The output ends with this, and sync exits 1:

```text
ci: 2 of 5 changes done

 1. done     DNS: app zone shop.example.net made and delegated
 2. FAILED   DNS: change api.ci.infra.example.com A to 203.0.113.6, 203.0.113.7, from 203.0.113.6
               main: the server refused the update
 3. done     Files: 2 written
 4. held     Machines, by 2
 5. held     DNS: DELETE old.ci.infra.example.com A 203.0.113.9 from ci.infra.example.com at main, by 4

Commit the files, and push them once the machines are made: Flux applies what is pushed.
To go on: fix what failed, then run `autark8s cluster sync ci` again. It lists only what is left.
```

And when the server takes changes again and I run sync again, then it lists 2, 4 and 5 alone, and makes them.

- The numbers are those of the list. Where two steps fail, both are there with their reasons.
- The end goes to standard error, the reasons too. The line on the files goes to standard output.
- A sync where every step is done ends as it does today. So does one of a single change that fails: its reason is the error of the command.
- After Ctrl-C no step starts. The same end then says `not started` for what is left.

**Held by:** a command test.

### 2. An app zone that fails holds only what is below it

Given two new app zones, `shop.example.net` and `blog.example.net`, a new zone `eu.shop.example.net` below the first, and a new worker. When the provider refuses to make `shop.example.net`, then `eu.shop.example.net` is held, and `blog.example.net`, the files and the worker are made.

- The machines do wait for an app zone above the cluster's own domain, since the API's name does not resolve before that zone is delegated.
- An app zone is one line, though it is made in parts. Where a later part fails, the line says which were done: `made, but not delegated`.

**Held by:** a command test.

### 3. An upgrade that fails does not stop the DNS and the files

Given a sync with a Kubernetes upgrade, a new app zone, a file to write and a changed machine config. When `talosctl` fails halfway through the upgrade, then the app zone and the file are made after it, and the machines are held. The way on is `autark8s cluster upgrade ci`, then `autark8s cluster sync ci`, and nothing says that no change was made.

**Held by:** a command test, and live, without the app zone.

### 4. A record goes only after the machines

Given a sync that changes VMs and deletes a record the cluster no longer wants. When OpenTofu's apply fails, then the record and its marker are still there, and the end says that the delete is held by the machines.

**Held by:** a command test.

### 5. A record that is no plain record any more stays

Given a record with the cluster's marker that someone turned into an alias at the provider, and that the cluster no longer wants. When I run sync, then the list says that the marker goes and the record stays. After my yes only the marker is gone, and the next sync has nothing to change.

```text
 1. DNS: delete the marker of old.ci.infra.example.com A at main. The record stays: it is an alias or the like, so delete it there if nothing uses it
```

**Held by:** a command test.

## What stays as it is

- What ends a sync before its question: DNS that can't be read, an OpenTofu plan or a `talosctl` dry run that fails, and every refusal on versions or on deleted DNS.
- One step runs at a time, and an upgrade comes first. The DNS starts once it has ended, well or not.
- A file to create that is already there by then is refused before the upgrade and the DNS.
- What is printed without `--verbose`. The notes on the DNS no longer depend on the words of the plan, and today's tests hold that.

## Tests that change, because the behaviour does

- **What goes on after a failure.** All still hold that no VM changes:
  - `TestDNSThatCannotBeChangedHoldsOnlyTheMachines`, once `TestDNSThatCannotBeChangedStopsTheFilesAndTheVMs`: the files are written, OpenTofu applies nothing, and the end says that the DNS holds the machines.
  - `TestAnUpgradeThatStopsLeavesThePlanAndTheNextSyncCarriesOn`: the file is written and nothing is applied. The way on is named once, in the end, and the next sync carries on as before.
  - `TestATraceSaysWhyAStepFailedAndWhatWasNotStarted`: after the failed upgrade the trace has the DNS and the files as done and the machines as held.
  - `TestTheMachinesWaitForTheUpgradeAndTheDNSAndNothingElseIsHeld` and `TestAnUpgradeComesFirstAndTheDNSBeforeTheFilesWhereverTheirPartsStand`, in place of `TestEachStepOfASyncWaitsForTheOneBeforeIt`: what holds each step, and that the upgrade runs first and the DNS before the files, whatever the order of the parts.
- **The upgrade's own words, in a sync with other changes:** the other tests of `cluster_sync_upgrade_test.go` that expected `none of the plan's changes are made`. They hold what the upgrade finished, when it can carry on, and the same two commands, in the end.
- **The end, where a change is not done:**
  - `TestNoStepStartsOnceTheRunIsCancelled`: what is left after Ctrl-C is `not started`, and none of it was called.
  - `TestACommandNamesItsSubjectAndClosesWithItsOwnLinesInOrder`: standard error has the count, each change and the reason, then the command's own line. The error is one that is not printed again.
  - `TestAPlanThatCannotBeAppliedAfterTheUpgradeIsNotMadeAgain`: the end says that the upgrade is done and the machines failed, and names the next sync. OpenTofu still plans once.
  - `TestAFileToCreateThatAppearsDuringTheSyncIsRefusedBeforeTheDNS`: the end says that the upgrade is done only where it was, and always names the next sync. Nothing else is changed, as before.
  - The step `cutoff` of the `upgrade` stage: its trace says that the machines were not started, and its end has both changes and both commands.
- **What is said of the push after a failed apply:** `TestSyncWritesTheFilesWhenTheApplyFails`. The files are written, and the line says to commit them and to push once the machines are made.
- **The list, and the line under it:** the transcripts of `TestASyncWithEveryKindOfChangePrintsTheSameOnEachStream`, the tests of `cluster_sync_list_test.go`, `TestATraceTellsWhatASyncReadPlannedAndRan`, and the `upgrade` stage with its own test, `e2e-upgrade`. `after` names only what holds.
- **Each delete has its own number.** `TestEveryDNSDeleteHasALineWithoutVerbose` and `TestARecordThatBecameAnAliasStaysWhenOnlyItsMarkerIsDeleted` hold the whole line in the list. `TestDNSNamesEachZoneRecordAndDelete` holds the titles of the deletes apart from the lines of the writes. `TestChangesAreThoseOfThePlan` holds the order of the actions, even when the first marker has lost its record.
- **The DNS step comes from the actions.** `TestTheStepsASyncTakes`, `TestTheMachinesWaitForTheUpgradeAndTheDNSAndNothingElseIsHeld` and `TestAnUpgradeComesFirstAndTheDNSBeforeTheFilesWhereverTheirPartsStand` give the sync a zone to make and hold the same order and dependencies.

## Live proof

- **Scenario 3, in `tests/e2e/run upgrade`:** a new step between `cutoff` and `carried` runs a sync with a file to write, and kills `talosctl` during the upgrade. The file is written, the patch is on no node, sync exits 1, and its end names both commands. `carried` then finishes as today.
- **Scenario 4, in `tests/e2e/run cluster`:** sync changes the API address, then OpenTofu refuses a flag before it changes a machine. The old record and marker still answer. On retry the trace shows the machines finish before the delete starts, and the server reports both names gone.

**Not shown live:** a DNS server that lists its records and refuses a change. The dev platform's key may do both, and a server that is off ends the sync at the read.

## Left out

- **A look at whether the hosts are set up.** Iteration 5 sets them up as a step. Until then the runbooks run `host configure` first.
- **Commit, push and branches,** which come with their own iterations.

## Also in this iteration

[Removing a host that is gone for good](../../../../docs/runbooks/remove-a-host-that-is-gone-for-good.md#sync-it), "Sync it", says plainly: answer no when the list has a `START` line, since an old VM would run again.

## Read one by one

1 and 4: a mistake there tells the operator that something was done when it was not, or deletes a name that is still in use.
