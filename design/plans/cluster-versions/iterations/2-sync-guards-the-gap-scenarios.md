Status: approved 2026-12-26

# `cluster sync` guards the gap: scenarios

Iteration 2 of [the plan](../design.md#iterations). The gap is the time between a change of `kubernetes_version` in the cluster's file and the end of `autark8s cluster upgrade <cluster>`.

- **The danger:** in the gap, a sync that changes a machine config gives every node it changes the new Kubernetes images at once ([seen live](../findings.md#a-bump-with-another-machine-config-change)), and a node added then joins on a kubelet newer than the API server.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag.

## The rule

**When the plan touches a machine config or a node,** sync reads which Kubernetes images each node's machine config names. It touches one when it changes a machine config, the version alone included, or adds a node. In the plan, that is a `talos_machine` created or updated. A plan that changes only a node's VM, such as a lost node made again or a worker with more memory, doesn't count. Any other sync reads no node, and neither does the sync that makes a new cluster: its plan creates `talos_cluster.this`.

**The gap is open** while the API server, controller manager, scheduler or kubelet of a node names another version than the file.

| The plan                                                    | Nodes read | With the gap open, sync                        |
| ----------------------------------------------------------- | ---------- | ---------------------------------------------- |
| creates `talos_cluster.this`: the cluster is new            | no         | goes on as today, whatever else the plan holds |
| changes a machine config beyond the version, or adds a node | yes        | refuses, in the dry run too                    |
| changes machine configs by the version alone, the bump      | yes        | goes on, and says what is left to do           |
| touches no machine config and no node                       | no         | goes on as today, and says nothing of the gap  |

**Each message has one text, whichever side is newer** ([decision](../decisions.md#each-message-has-one-text)). It names every version the nodes run and the one the file states, and gives both ways out. The adopter sees the versions and picks.

**With no control plane answering, sync never refuses,** whatever the table says: it says it could not read the version, and goes on (scenario 13).

An added node is refused on a patch bump too: one rule for patches and minors.

When the gap is closed, sync does and prints what it does today.

What it rests on:

- **A changed machine config** shows in the plan as a `machine_configuration_hash` that is not known yet; a bump alone keeps the hash ([findings](../findings.md#a-bump-with-another-machine-config-change)).
- **An added node** is a `talos_machine` the plan creates ([`main.tf`](../../../../tofu/modules/talos-cluster/main.tf)). One it replaces, as after a change of the node's `ip_last_octet`, is refused too, and the message names it as it names any other node.
- **A new cluster** is a `talos_cluster.this` the plan only creates. One it replaces, as after `tofu taint`, belongs to a cluster that was bootstrapped, so the guard holds. A bootstrap that failed is not in the state, so the next plan creates it again ([findings](../findings.md#what-a-guard-can-read-in-the-plan)).
- **The refusal has a place:** sync already refuses a plan that deletes DNS, after the plan and before the question (`cli/autark8s/cmd/cluster/sync.go:281`).
- **The plan alone can't show the gap.** Once a sync has carried the bump, the state holds the new version while the nodes run the old one, so the nodes are read. The plan does show when a read is needed: a bump not carried yet, another machine config change and an added node each change a `talos_machine`.

## Scenarios

The cluster is `small`: it runs v1.37.3, and its file says v1.37.4, unless a scenario says otherwise.

### The refusal

**1. A sync that also changes a machine config is refused**

- **Given** the gap is open, and I also changed a Talos patch
- **When** I run `autark8s cluster sync small`, with or without `--apply`
- **Then** it shows the plan, asks nothing, changes nothing and fails with:

  ```text
  small runs Kubernetes v1.37.3 and its file says v1.37.4. This plan would give small-cp-1 and small-worker-1 v1.37.4 at once, outside `autark8s cluster upgrade`. Before you sync, run `autark8s cluster upgrade small` to bring the cluster to the file's version, or, where every node runs the same version, set kubernetes_version to it
  ```

- **And** no node's config, no DNS record and no file of the project changed
- **Level:** live with `--apply`; Go tests for the message, and for a plan whose machine configs are not known yet, as after a change of `extensions`

**2. A sync that adds a node is refused**

- **Given** the gap is open, and I added a worker to the file
- **When** I run the sync
- **Then** it fails with the text of scenario 1, which names the added node:

  ```text
  This plan would give small-worker-2 v1.37.4 at once, outside `autark8s cluster upgrade`.
  ```

- **Level:** live, as a dry run; a Go test for the message, and for a plan that does both

**3. The refusal holds after a sync has carried the bump**

- **Given** I bumped the version and synced, so OpenTofu's state already has v1.37.4, and did not upgrade
- **When** I change a Talos patch and sync
- **Then** it is refused as in scenario 1
- **Level:** live: the stage's order is this one

**4. The refusal holds halfway through an upgrade**

- **Given** an upgrade that stopped halfway, so some components run v1.37.4 and others v1.37.3
- **When** I sync a change of a Talos patch
- **Then** it is refused. The text is scenario 1's and says `small runs Kubernetes v1.37.3 and v1.37.4`. Its second way out doesn't apply, as the text itself says: no one version in the file closes this gap
- **Level:** a Go test

**5. Both ways out work**

- **Given** a refused sync
- **When** I run the upgrade and sync again, or set `kubernetes_version` back to v1.37.3 and sync again
- **Then** the sync goes through and applies my change, and no Kubernetes component changes its version
- **Level:** live: the first way applied, the second as a dry run; a Go test for the second

**5a. The text is right when the file is behind**

- **Given** the cluster runs v1.37.4 everywhere, and my checkout's file still says v1.37.3, as when a colleague bumped and upgraded and I have not pulled
- **When** I sync a change of a Talos patch, or add a node
- **Then** it is refused with the text of scenario 1, which now starts `small runs Kubernetes v1.37.4 and its file says v1.37.3`. I see that my file is behind, and set `kubernetes_version` to v1.37.4
- **And** a cluster that runs versions on both sides of the file, such as v1.37.3 and v1.37.5 with a file at v1.37.4, gets the same text with both versions
- **Level:** a Go test for each

### The notice

**6. A sync that carries only the bump goes through and says what is left**

- **Given** the gap is open, and nothing else changed
- **When** I run the sync
- **Then** after OpenTofu's output I see:

  ```text
  small runs Kubernetes v1.37.3 and its file says v1.37.4, and a sync does not change what it runs. Run `autark8s cluster upgrade small` to bring the cluster to the file's version, or, where every node runs the same version, set kubernetes_version to it
  ```

- **And** it is printed once: at the end of a dry run, after a no, or after the apply. After an apply that failed it is not printed, so the error comes last. The sync succeeds and no Kubernetes component restarts
- **Level:** live; a Go test for its place in the three, and for its absence after a failed apply

**7. A sync that touches no machine config and no node stays as it is**

- **Given** I bumped and synced, and did not upgrade, so the gap is open and the plan no longer shows the bump
- **When** I sync again, with nothing to do or with only a DNS record or a node's VM to change
- **Then** no node is read, whether the nodes answer or not, and I see what I see today, such as `small matches its topology: nothing changed`. The line of scenario 6 is absent
- **Level:** a Go test whose `talosctl` fails the test when a node's machine config is asked for; live for what is printed

**8. The sync after the upgrade doesn't say it**

- **Given** bump, upgrade, then sync, in the procedure's order. Its plan is the same as in scenario 6
- **When** I run the sync
- **Then** the line is absent, and the sync goes through
- **Level:** a Go test on the same plan as scenario 6, with nodes on v1.37.4. Live, `after` reads upgraded nodes and shows that the line is absent. The stage's `settled` sync has nothing to do, so it reads no node and can't show it

### What must not be blocked

**9. A new cluster**

- **Given** a cluster whose plan creates `talos_cluster.this`: it was never bootstrapped, or its first sync stopped before the bootstrap was done
- **When** I sync
- **Then** no node is read, nothing is refused, nothing new is printed, and the sync goes on as today
- **Level:** Go tests for both; live, every stage builds its cluster this way

**10. A lost node made again**

- **Given** a control plane whose VM and disks are gone, whether the gap is open or not
- **When** I sync, as [its runbook](../../../../docs/runbooks/replace-a-control-plane-while-etcd-has-quorum.md) says
- **Then** it is not refused, also when no other node answers. When the plan also carries the bump, the line of scenario 6 is printed. When a sync has carried the bump before, no node is read and the line is absent
- **Level:** Go tests on a plan of the runbook's shape, which changes no `talos_machine`, and on one that also carries the bump. The first fails when a node is asked

**11. A node that leaves**

- **Given** a worker taken out of the file, whose host is switched off
- **When** I sync
- **Then** that node is not read, and it holds nothing up
- **But** a control plane that leaves changes the machine config of every node that stays, which lists the control planes' addresses ([`common.yaml.tftpl`](../../../../tofu/modules/talos-config/patches/common.yaml.tftpl)). In the gap that is refused as in scenario 1
- **Level:** a Go test for the worker; the control plane is scenario 1's plan

### When a node doesn't answer

Each node has 20 seconds, all are asked at once, and none is asked twice. An answer that can't be understood counts as none. A sync that touches no machine config and no node asks none, so neither scenario applies to it.

**12. Some nodes don't answer**

- **Given** at least one control plane answers, and another node doesn't
- **When** I run a sync that changes a machine config, by the version alone or beyond it, or adds a node
- **Then** the nodes that answered decide, and I see which one didn't:

  ```text
  could not read the Kubernetes version of small-worker-1: <reason>
  ```

- **And** the node that didn't answer is not checked: if it comes back before the apply, the change can reach it, with the new images ([decision](../decisions.md#a-node-that-does-not-answer-is-not-checked))

- **Level:** a Go test

**13. No control plane answers**

- **Given** no control plane answers
- **When** I run a sync that changes a machine config, by the version alone or beyond it, or adds a node
- **Then** it is not refused. Where the line of scenario 6 would be, I see:

  ```text
  could not read which Kubernetes version small runs: <reason>
  ```

- **And** that holds for the recovery of every control plane [on another host](../../../../docs/runbooks/recover-every-control-plane-with-a-snapshot.md#2-where-it-comes-back), whose plan changes machine configs while nothing can answer ([decision](../decisions.md#no-control-plane-answers-sync-goes-on))
- **Level:** Go tests, one with a plan of the recovery's shape; the recovery once live, by hand. A machine config holds the cluster's secrets, so the tests also check that `<reason>` never repeats what was read

## What stays as it is

- **`--check` and `--files-only`** read no node and say nothing new. A sync that takes over a `dns.tf` makes no plan, so it doesn't either.
- **Outside a terminal,** `--apply` meets the same refusal and the same line as an answered question.
- **`autark8s cluster tofu <cluster> -- apply`** has no guard. It is the way past the refusal, as it is for DNS.

## What was decided

Why each choice was made, and what was rejected, is in [the decisions](../decisions.md#sync-guards-the-gap).

## Left out

For a later iteration, or for good:

- the version of each component on each node in the messages, and a reminder of the upgrade in a sync with nothing to do: iteration 5;
- `cluster upgrade` ending without a question when nothing is left to upgrade;
- a guard in `cluster tofu`.

## What the pages say

- **[The procedure](../../../../docs/procedures/upgrade-kubernetes.md):** the warning at step 1 becomes what sync does: it refuses another machine config change or a new node until the upgrade is done, and names both ways out. It also says that going back a patch on purpose is `autark8s cluster upgrade` right after lowering the version. "No other change waiting for a sync" leaves `Needs`. "When it stops" names the case that has no other way: a half-done upgrade that can't finish because a control plane is dead for good. Taking that control plane out of the file changes every other node's config, so sync refuses it, and another control plane answers, so sync refuses it. It names the replacement of a control plane on its host first, which changes no machine config, and `cluster tofu <cluster> -- apply` for one that can't be made again there, with what that does to the nodes.
- **[Upgrading Talos](../../../../docs/procedures/upgrade-talos.md):** `Needs` gains that no Kubernetes upgrade is open. That page applies with `cluster tofu`, which has no guard, and a new Talos version changes the machine config's install image.
- **[The design page](../../../kubernetes-upgrades.md):** the rule, why the nodes are read, and [the decisions](../decisions.md#sync-guards-the-gap).
- **`cluster sync --help`:** one sentence each for the refusal and the line, and when the nodes are read.
- **[The dev platform's tests](../../../../docs/contributing/dev-platform-tests.md):** the `upgrade` stage's table gets the judgements below.
- **The release note:** the unreleased `cluster-sync-no-kubernetes-upgrade.yaml` is `Changed` and gains one sentence: until the upgrade is done, a sync that carries the new version says so, and sync refuses a plan that changes a machine config or adds a node. Its `custom.Action` stays. If a release ships that note first, this gets a `Changed` note of its own, with the `Action`: finish the upgrade, then sync.

## The live proof

On `barn`, on the installed dev platform.

**`tests/e2e/run upgrade`, extended.** It needs what it needs today: no VM is added.

| Judgement | New or extended | What passes                                                                                                                                                                     | What `--break` changes                                                 |
| --------- | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `sync`    | extended        | The bump alone goes through, with the line after OpenTofu's output. A second sync, with nothing to do, prints `small matches its topology: nothing changed` without it.         | As today.                                                              |
| `config`  | new             | With a sysctl patch added, `sync --apply` is refused with the message, every node stays on v1.37.3 and no component restarts. With the file set back, a dry run is not refused. | Sets the file back first, so the sync applies and isn't refused.       |
| `node`    | new             | With a second worker in the file, a dry run is refused and names it.                                                                                                            | Sets the file back first, so the dry run isn't refused. No VM is made. |
| `after`   | new             | The sysctl patch then applies, the nodes have it, every component stays on v1.37.4, and the line is absent.                                                                     | Leaves the patch out, so the nodes don't have it.                      |

`config` and `node` run between `sync` and `dryrun`, and leave the file as they found it. `settled` stays as it is. Each new judgement must be seen failing with its break. In `sync`, the gap is open at the second sync, so a line there would mean that the nodes were read; that they are never asked is the Go test's to show. The Go tests of scenarios 6 and 7 carry the line's presence and absence, so `sync` gets no new break for them. The danger itself, without the guard, is [already recorded](../findings.md#a-bump-with-another-machine-config-change) and is not repeated.

**The recoveries on the same host need no live run here:** their plans change no `talos_machine`, so sync reads nothing in them. Scenario 10's Go test shows it. The recovery on another host changes machine configs, and is run once by hand (scenario 13).

**The second worker of `node`** is `small-worker-2`: 1024 MiB on `small-host-2`, with `ip_last_octet` 14. Computed from the topology's memory check, not run: 1792 reserved, 5120 for `small-cp-2`, 8192 for `small-worker-1` and 1024 make 16128 MiB of 16384. It is never made.

I read the stages and ran none.

## Not covered

- **A lost control plane made again with the gap open,** and a cluster that can neither finish its upgrade nor be set back: Go tests at most, not run live.
- **A cluster that counts as new though it was bootstrapped:** its first sync bootstrapped etcd and failed before the state was written, or its `talos_cluster` was removed from the state. It is not guarded.
- **A control plane dead for good after a half-done upgrade, while others answer:** sync refuses to take it out of the file, and `cluster tofu <cluster> -- apply` is the way left. Not run.
- **A cluster that is up whose control planes all miss the 20 seconds:** the sync applies, with nothing checked.
- **A minor upgrade's gap:** iteration 7.
- **An adopter's own Talos patch that pins a component's image** to another version than the file: the gap would never close. No page describes such a patch; I found none in `docs/project/`, the reference project or the fixtures.
- **Two people at once,** such as a sync applied while another's upgrade starts after the read.

## How they are shown

No separate acceptance test: each outcome fits in a line, and the builder's tests and the live judgements state it. Review reads them against this page. Read scenarios 1, 2, 5a, 9, 10 and 13 one by one: they are where a mistake harms a cluster or blocks a recovery.
