Status: draft

# `cluster sync` guards the gap: scenarios

Iteration 2 of [the plan](../design.md#iterations). The gap is the time between a change of `kubernetes_version` in the cluster's file and the end of `autark8s cluster upgrade <cluster>`.

- **The danger:** in the gap, a sync that changes a machine config gives every node it changes the new Kubernetes images at once ([seen live](../findings.md#a-bump-with-another-machine-config-change)), and a node added then joins on a kubelet newer than the API server.
- **What the adopter types does not change:** `autark8s cluster sync <cluster>`, with no new flag.

## The rule

After OpenTofu's plan, sync reads which Kubernetes images each node's machine config names. **The gap is open** while the API server, controller manager, scheduler or kubelet of a node names another version than the file.

| The gap is open, and the plan            | Sync                                                          |
| ---------------------------------------- | ------------------------------------------------------------- |
| changes a machine config, or adds a node | refuses, in the dry run too                                   |
| does anything else, or nothing           | goes on, and says to run `autark8s cluster upgrade <cluster>` |

When the gap is closed, sync does and prints what it does today.

What it rests on:

- **A changed machine config** shows in the plan as a `machine_configuration_hash` that is not known yet; a bump alone keeps the hash ([findings](../findings.md#a-bump-with-another-machine-config-change)).
- **An added node** is a `talos_machine` the plan creates ([`main.tf`](../../../../tofu/modules/talos-cluster/main.tf)).
- **The refusal has a place:** sync already refuses a plan that deletes DNS, after the plan and before the question (`cli/autark8s/cmd/cluster/sync.go:281`).
- **The plan alone can't show the gap.** Once a sync has carried the bump, the state holds the new version while the nodes run the old one, so the nodes are read.

## Scenarios

The cluster is `small`: it runs v1.37.3, and its file says v1.37.4, unless a scenario says otherwise.

### The refusal

**1. A sync that also changes a machine config is refused**

- **Given** the gap is open, and I also changed a Talos patch
- **When** I run `autark8s cluster sync small`, with or without `--apply`
- **Then** it shows the plan, asks nothing, changes nothing and fails with:

  ```text
  small runs Kubernetes v1.37.3 and its file says v1.37.4. This plan changes the machine config of small-cp-1 and small-worker-1, which would give them v1.37.4 at once, with no order and no check: run `autark8s cluster upgrade small` first, then sync. To make this change before the upgrade, set kubernetes_version back to v1.37.3
  ```

- **And** no node's config, no DNS record and no file of the project changed
- **Level:** live with `--apply`; Go tests for the message, and for a plan whose machine configs are not known yet, as after a change of `extensions`

**2. A sync that adds a node is refused**

- **Given** the gap is open, and I added a worker to the file
- **When** I run the sync
- **Then** it fails as in scenario 1, with this in place of the middle sentence:

  ```text
  This plan adds small-worker-2, which would join on v1.37.4, newer than the cluster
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
- **Then** it is refused. The message says `small runs Kubernetes v1.37.3 and v1.37.4`, and leaves out setting the version back, which would not close the gap
- **Level:** a Go test

**5. Both ways out work**

- **Given** a refused sync
- **When** I run the upgrade and sync again, or set `kubernetes_version` back to v1.37.3 and sync again
- **Then** the sync goes through and applies my change, and no Kubernetes component changes its version
- **Level:** live: the first way applied, the second as a dry run; a Go test for the second

### The notice

**6. A sync that carries only the bump goes through and says what is left**

- **Given** the gap is open, and nothing else changed
- **When** I run the sync
- **Then** before the question, and in the dry run, I see:

  ```text
  small runs Kubernetes v1.37.3 and its file says v1.37.4: a sync does not upgrade it, run `autark8s cluster upgrade small`
  ```

- **And** once applied, the same line comes again after OpenTofu's output. The sync succeeds and no Kubernetes component restarts
- **Level:** live; a Go test for the two places

**7. A sync with nothing to do says it too**

- **Given** I bumped and synced, and did not upgrade
- **When** I sync again
- **Then** I see the line of scenario 6, then `small matches its topology: nothing changed`, and it succeeds
- **Level:** live

**8. The sync after the upgrade doesn't say it**

- **Given** bump, upgrade, then sync, in the procedure's order. Its plan is the same as in scenario 6
- **When** I run the sync
- **Then** the line is absent, and the sync goes through
- **Level:** a Go test on the same plan as scenario 6, with nodes on v1.37.4. Live, the stage's last sync shows that the line is absent

### What must not be blocked

**9. A new cluster**

- **Given** a cluster that was never bootstrapped, or whose first sync stopped before the bootstrap
- **When** I sync
- **Then** no node is read, nothing new is printed, and the sync goes on as today
- **Level:** Go tests for both; live, every stage builds its cluster this way

**10. A lost node made again**

- **Given** a control plane whose VM and disks are gone, whether the gap is open or not
- **When** I sync, as [its runbook](../../../../docs/runbooks/replace-a-control-plane-while-etcd-has-quorum.md) says
- **Then** it is not refused, also when no other node answers. With the gap open and the others readable, the line of scenario 6 is printed
- **Level:** Go tests; live with the gap closed, in `lost3` and `lost`

**11. A node that leaves**

- **Given** a worker taken out of the file, whose host is switched off
- **When** I sync
- **Then** that node is not read, and it holds nothing up
- **Level:** a Go test

### When a node doesn't answer

Each node has 20 seconds, all are asked at once, and none is asked twice. An answer that can't be understood counts as none.

**12. Some nodes don't answer**

- **Given** at least one control plane answers, and another node doesn't
- **When** I sync
- **Then** the nodes that answered decide, and I see which one didn't:

  ```text
  could not read the Kubernetes version of small-worker-1: <reason>
  ```

- **Level:** a Go test

**13. No control plane answers**

- **Given** no control plane answers
- **When** I run a sync that changes a machine config or adds a node
- **Then** it is refused, because the cluster's version is not known:

  ```text
  could not read which Kubernetes version small runs: <reason>. This plan changes the machine config of small-cp-1, which could change its Kubernetes version: sync again when a control plane answers
  ```

- **And** any other sync goes on, with only the first sentence printed
- **Level:** Go tests for both. A machine config holds the cluster's secrets, so they also check that `<reason>` never repeats what was read

## What stays as it is

- **`--check` and `--files-only`** read no node and say nothing new. A sync that takes over a `dns.tf` makes no plan, so it doesn't either.
- **Outside a terminal,** `--apply` meets the same refusal and the same line as an answered question.
- **`autark8s cluster tofu <cluster> -- apply`** has no guard. It is the way past the refusal, as it is for DNS.

## Open questions

Each is the maintainer's.

1. **How is the running version read?**
   - **Pick:** each node's machine config, through `talosctl`. It is what a sync would overwrite, it shows a half-done upgrade, and it took under 0.15 s for one node.
   - **Alternative:** `kubectl get nodes`. It is one request, but shows kubelets only: after an upgrade that stopped before the kubelets, nothing would show the control planes' new version. It also needs the Kubernetes API.
2. **What happens when no control plane answers?**
   - **Pick:** scenario 13. Refusing costs little: OpenTofu applies a machine config through the same Talos API, so that sync would fail anyway. No recovery runbook has such a plan.
   - **Alternative:** warn and go on. It never blocks, and an API that comes back between the read and the apply lets the danger through.
3. **Is a lost node made again refused in the gap?** The design says "adds a node" and doesn't settle this. The new node starts on the file's version, as an added one does.
   - **Pick:** no, scenario 10. The cluster is short of a control plane, and an upgrade is not expected to run with one dead (not run). With the node back, the upgrade can.
   - **Alternative:** refuse. No node ever joins on a newer version, but someone in an incident has to set the version back first. After a half-done upgrade even that doesn't help, which leaves `cluster tofu`. It also needs a second rule, on the VM's disks: the plan of a lost node changes no `talos_machine`.
4. **Does the refusal have an override flag?**
   - **Pick:** no. Setting the version back lets any change through safely, and `cluster tofu` is there for the rest.
   - **Alternative:** `--allow-version-gap`. It is quicker to use in an emergency, and it is a flag to document whose only use is the danger.
5. **Is the line also in the dry run, and in a sync with nothing to do?**
   - **Pick:** both. The dry run is what people read. A sync with nothing to do otherwise says that the cluster matches its topology while it runs an older Kubernetes.
   - **Cost:** every sync of a bootstrapped cluster now asks each node, which takes up to 20 s when one is down.
   - **Alternative:** only a sync whose plan has changes. Nothing is read when nothing changes, and an adopter who forgot the upgrade is told only once.

**One doubt about the settled design:** refusing an added node on a patch bump is stricter than the danger. Kubernetes' rule on kubelets newer than the API server counts minors (from memory, not checked). I would still refuse: it is one rule for patches and minors, and the way out is one line in the file.

## The smallest version

- **The refusal alone closes the danger:** scenarios 1 to 5 and 9 to 13. The notice, 6 to 8, closes the silence after a bump. It uses the same read, so I would build both in one pull request. If one goes, it is scenario 7.
- **Left out, for a later iteration or for good:**
  - the version of each component on each node, in the messages: iteration 5;
  - `cluster upgrade` ending without a question when nothing is left to upgrade;
  - a guard in `cluster tofu`.

## What the pages say

- **[The procedure](../../../../docs/procedures/upgrade-kubernetes.md):** the warning at step 1 becomes what sync does: it refuses another machine config change or a new node until the upgrade is done, and names both ways out. "No other change waiting for a sync" leaves `Needs`. "When it stops" says that a half-upgraded cluster which can't finish has `cluster tofu <cluster> -- apply`, and what that does to the nodes.
- **[Upgrading Talos](../../../../docs/procedures/upgrade-talos.md):** `Needs` gains that no Kubernetes upgrade is open. That page applies with `cluster tofu`, which has no guard, and a new Talos version changes the machine config's install image.
- **[The design page](../../../kubernetes-upgrades.md):** the rule, why the nodes are read, and the answers to the open questions.
- **`cluster sync --help`:** one sentence each for the refusal and the line.
- **The release note:** the unreleased `cluster-sync-no-kubernetes-upgrade.yaml` is `Changed` and gains one sentence: until the upgrade is done, sync says so, and refuses a plan that changes a machine config or adds a node. Its `custom.Action` stays. If a release ships that note first, this gets a `Changed` note of its own, with the `Action`: finish the upgrade, then sync.

## The live proof

On `barn`, on the installed dev platform.

**`tests/e2e/run upgrade`, extended.** It needs what it needs today: no VM is added.

| Judgement | New or extended | What passes                                                                                                                                                                     | What `--break` changes                                                 |
| --------- | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `sync`    | extended        | The bump alone goes through with the line, and so does a second sync, with nothing to do.                                                                                       | As today.                                                              |
| `config`  | new             | With a sysctl patch added, `sync --apply` is refused with the message, every node stays on v1.37.3 and no component restarts. With the file set back, a dry run is not refused. | Sets the file back first, so the sync applies and isn't refused.       |
| `node`    | new             | With a second worker in the file, a dry run is refused and names it.                                                                                                            | Sets the file back first, so the dry run isn't refused. No VM is made. |
| `settled` | extended        | After the upgrade, a sync changes nothing and the line is absent.                                                                                                               | As today.                                                              |
| `after`   | new             | The sysctl patch then applies, the nodes have it, and every component stays on v1.37.4.                                                                                         | Leaves the patch out, so the nodes don't have it.                      |

`config` and `node` run between `sync` and `dryrun`, and leave the file as they found it. Each new judgement must be seen failing with its break. The danger itself, without the guard, is [already recorded](../findings.md#a-bump-with-another-machine-config-change) and is not repeated.

**The recoveries are not blocked:** `tests/e2e/run lost3`, where one control plane of three is made again, and `tests/e2e/run lost`, where the only one is and nothing answers. Both exist and pass or fail as they are.

I read the stages and ran none. The second worker needs a size and a host that pass the topology's memory check, which the builder has to find.

## Not covered

- **A lost control plane made again with the gap open,** and a cluster that can neither finish its upgrade nor be set back: Go tests at most, not run live.
- **A minor upgrade's gap:** iteration 7.
- **An adopter's own Talos patch that pins a component's image** to another version than the file: the gap would never close. No page describes such a patch; I found none in `docs/project/`, the reference project or the fixtures.
- **Two people at once,** such as a sync applied while another's upgrade starts after the read.

## How they are shown

No separate acceptance test: each outcome fits in a line, and the builder's tests and the live judgements state it. Review reads them against this page. Read scenarios 1, 2, 10 and 13 one by one: they are where a mistake harms a cluster or blocks a recovery.
