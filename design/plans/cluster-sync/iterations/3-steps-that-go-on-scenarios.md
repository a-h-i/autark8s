# 3 · Steps that go on: scenarios

Status: draft

When a step of `cluster sync` fails, only what needs it is held, and the rest goes on. The end of the output says what was done, what failed and why, what was held and by what, and how to go on.

It comes in two pull requests:

- **3a, a refactor,** needs no scenario: every test and every live stage of today passes unchanged.
- **3b, the behaviour,** is what the scenarios below are for.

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
- A sync where every step is done ends as it does today.
- After Ctrl-C no step starts. The same end then says `not started` for what is left.

**Held by:** a command test.

### 2. An app zone that fails holds only what is below it

Given two new app zones, `shop.example.net` and `blog.example.net`, a new zone `eu.shop.example.net` below the first, and a new worker. When the provider refuses to make `shop.example.net`, then `eu.shop.example.net` is held, and `blog.example.net`, the files and the worker are made.

- An app zone is one line, though it is made in parts. Where a later part fails, the line says which were done: `made, but not delegated`.

**Held by:** a command test.

### 3. An upgrade that fails does not stop the DNS and the files

Given a sync with a Kubernetes upgrade, a new app zone, a file to write and a changed machine config. When `talosctl` fails halfway through the upgrade, then the app zone and the file are made after it, and the machines are held. The way on is `autark8s cluster upgrade ci`, then `autark8s cluster sync ci`, and nothing says that no change was made.

**Held by:** a command test, and live, without the app zone.

### 4. A record goes only after the machines

Given a sync that changes VMs and deletes a record the cluster no longer wants. When OpenTofu's apply fails, then the record and its marker are still there, and the end says that the delete is held by the machines.

**Held by:** a command test.

### 5. A host that is not set up holds only what needs it

Given a new control plane on `host-4`, whose API proxy is not set up, and a file to write. When I run sync, then the list says so before the question, and my yes writes the file alone:

```text
ci: 3 changes, 2 of them held

 1. Files: 1 written
 2. DNS: change api.ci.infra.example.com A to 203.0.113.6, 203.0.113.7, from 203.0.113.6    HELD by host-4
 3. Machines                                                                                HELD by host-4
      make cp-2 on host-4

host-4 is not set up for ci: its API proxy is missing
  run `autark8s host configure host-4`, then sync again

What needs a step that fails is held, and the rest goes on.
make the other changes to ci? [y/N]
```

- Sync exits 1 after it, since a change is left. Where every change is held, it asks nothing and exits 1.
- Sync looks only at a host that gets a VM or comes into the API's record. A host that a control plane leaves holds nothing, though its proxy is still to be removed.
- Only what a VM or the API needs counts as missing: libvirt and its pools, the bridge, the firewall and the API proxy. An older Alloy holds nothing.
- A host where the look itself fails holds the same steps, with the reason.
- Sync changes nothing on a host.

**Held by:** a command test, unit tests for what counts as missing, and live.

### 6. A record that is no plain record any more stays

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

- **What goes on after a failure:** `TestDNSThatCannotBeChangedStopsTheFilesAndTheVMs` and `TestAnUpgradeThatStopsLeavesThePlanAndTheNextSyncCarriesOn`. Both still hold that no VM changes.
- **What is said of the push after a failed apply:** `TestSyncWritesTheFilesWhenTheApplyFails`.
- **The list, and the line under it:** the transcripts of `TestASyncWithEveryKindOfChangePrintsTheSameOnEachStream`, the tests of `cluster_sync_list_test.go`, and the `upgrade` stage.

## Live proof

- **Scenario 3, in `tests/e2e/run upgrade`:** a new step between `cutoff` and `carried` runs a sync with a file to write, and kills `talosctl` during the upgrade. The file is written, the patch is on no node, sync exits 1, and its end names both commands. `carried` then finishes as today.
- **Scenario 5, in `tests/e2e/run move`:** a sync with `--apply` runs before `host configure` of the new host. It exits 1 and names that command, the API's record is unchanged and there is no new VM. After `host configure` the stage goes on as today, and its last syncs show that the host the control plane left holds nothing.

**Not shown live:** a DNS server that lists its records and refuses a change. The dev platform's key may do both, and a server that is off ends the sync at the read.

## Left out

- **A host that OpenTofu can't reach,** such as one without libvirt. Its plan fails, so the sync ends before the question, as today. Iteration 5 makes the plan after the host is set up.
- **A second look at the hosts just before a step.** The one before the question counts.
- **Setting up a host,** commit, push and branches, which come with their own iterations.

## Also in this iteration

[Removing a host that is gone for good](../../../../docs/runbooks/remove-a-host-that-is-gone-for-good.md#sync-it), "Sync it", says plainly: answer no when the list has a `START` line, since an old VM would run again.

## Read one by one

1, 4 and 5: a mistake there tells the operator that something was done when it was not, deletes a name that is still in use, or points the API's name at a host that does not answer.
