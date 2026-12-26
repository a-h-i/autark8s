Status: approved 2026-12-26

# `autark8s cluster upgrade`: scenarios

Iteration 1 of [the plan](../design.md#iterations): the dry run, then the upgrade.

## What the adopter types

`autark8s cluster upgrade <cluster>`, with the same rules as `cluster sync`:

- **In a terminal** it shows the dry run, asks, and upgrades on a yes.
- **Elsewhere** it shows the dry run and ends. With `--apply` it shows the dry run and upgrades without asking.
- **The version is `kubernetes_version` in the cluster's file.** No flag takes one.

## Scenarios

### The upgrade

**The dry run shows the upgrade and leaves the versions alone**

- **Given** a cluster on v1.37.3 whose file says v1.37.4
- **When** I run `autark8s cluster upgrade <cluster>` and answer no, or run it outside a terminal
- **Then** I see each component's change on each node, such as `update kubelet: 1.37.3 -> 1.37.4`, and that the cluster's version is unchanged. Outside a terminal it also names `--apply`. Every node still runs v1.37.3
- **Level:** live for what is shown and what stays; a Go test for the question, the no and the missing terminal

**The upgrade brings every node to the file's version**

- **Given** the same cluster
- **When** I answer yes, or pass `--apply`
- **Then** I see the dry run, then the upgrade's progress as it happens. The command succeeds, and tells me to run `autark8s cluster sync <cluster>` next. The API server, controller manager, scheduler and kubelet of every node run v1.37.4
- **Level:** live for the versions; a Go test for the order of the two runs, the file's version reaching both, and the last line

**A cluster already on the file's version**

- **Given** a cluster on v1.37.4 whose file says v1.37.4
- **When** I run the upgrade with `--apply`
- **Then** the dry run goes through every node's steps with no `update ...: 1.37.3 -> 1.37.4` line, the command succeeds, and no Kubernetes component restarts on any node
- **Level:** live. It still asks in a terminal: knowing that nothing is left means reading every node's version, which comes with iteration 2

### What it refuses

Only the versions `talosctl` refuses ([decision](../decisions.md#the-command-refuses-only-the-versions-talosctl-refuses)). A lower patch and the next minor go through, and the dry run shows them first.

**A version Kubernetes can't be upgraded to**

- **Given** a cluster on v1.37.3 whose file skips a minor (v1.39.0) or names a lower one (v1.36.0)
- **When** I run the upgrade, with or without `--apply`
- **Then** it fails with the reason, `unsupported upgrade path 1.37->1.39`, asks nothing and changes nothing
- **Level:** a Go test in which the dry run fails: the reason is shown and no upgrade starts. The refusal itself is `talosctl`'s, seen live for both ([findings](../findings.md#what-it-shows-like-the-vms-and-what-it-doesnt)); the lower minor was run without `--dry-run` only

### When it stops halfway

A step is one component on one node, such as the kubelet of `small-cp-2`. The upgrade goes component by component, so a node is done only after its last step, the kubelet's. The command names a node by its name in the cluster's file and the address `talosctl` prints, as in `small-cp-2 (10.32.1.12)`.

When the command ends, by itself, on Ctrl-C, on SIGTERM or on a closed terminal, no `talosctl` is left running: one that lived on would go on to the next node after the command has reported.

On a step that was already done, `talosctl` still prints `starting update` and `successfully updated`, but no `update kubelet: 1.37.3 -> 1.37.4` line. So a run that carries on starts the clock on those steps too, and counts them as done.

kube-proxy is the exception. `talosctl` prints `starting update` for it on each control plane and nothing when it is done, so its step ends at the next step's line. It has the limit, and the list of what is done leaves it out: the platform's clusters run no kube-proxy.

**A step that doesn't end is stopped**

- **Given** a node whose kubelet never comes back during the upgrade
- **When** that step has taken 10 minutes, however long the steps before it took
- **Then** the command stops and fails. It names the node, the component and what it was waiting for, and no `talosctl` is left running
- **And** it lists every node of the cluster with the components that are done on it, and says that running it again carries on from there once that node is healthy
- **Level:** Go tests with a short limit and a `talosctl` that replays recorded output: one stops at a kubelet, and one takes longer than the limit in all while no step does, and succeeds. The first also checks that the `talosctl` it started is gone

**The limit also holds outside the nodes' steps**

- **Given** a dry run or an upgrade that hangs before the first node, while pulling an image, or while updating the manifests
- **When** 10 minutes pass on the start, on one image on one node, or on the manifests
- **Then** the command stops, fails and says which it was, and no `talosctl` is left running. After a dry run it also says that no version changed
- **Level:** a Go test for each, which also checks that the `talosctl` is gone

**A `talosctl` whose steps the command can't read**

- **Given** a `talosctl` whose dry run succeeds without printing a step the command knows, such as one the adopter pinned
- **When** I run the upgrade, with or without `--apply`
- **Then** it shows the dry run, says it can't follow this `talosctl`'s steps, and fails before it asks or upgrades ([decision](../decisions.md#a-talosctl-the-command-cant-read-stops-it))
- **Level:** a Go test. The output of the pinned `talosctl` is recorded once from the live run and kept as test data. The `upgrade` stage runs the pinned one itself, so a bump that changes the lines fails there. The recording alone can't show that

**An interrupted upgrade carries on when run again**

- **Given** an upgrade I interrupt once the first control plane's API server is on the new version
- **When** I run the same command again
- **Then** it finishes, and every node runs the file's version
- **And** the interrupted run failed with the same list of nodes and the same words on running it again, and left no `talosctl` running. A node in the middle of a step may still finish it by itself
- **Level:** live for the second run and for the list; a Go test for the words, also when `talosctl` fails by itself, and for the `talosctl` being gone when only the command gets the signal

### OpenTofu

**Sync no longer upgrades Kubernetes**

- **Given** a cluster on v1.37.3 whose file now says v1.37.4, and no other change
- **When** I run `autark8s cluster sync <cluster> --apply`
- **Then** it succeeds, every node still runs v1.37.3 and no Kubernetes component restarts
- **Level:** live

**A sync after the upgrade settles the cluster**

- **Given** a cluster just upgraded, in the page's order: bump, upgrade, sync
- **When** I run `autark8s cluster sync <cluster> --apply`
- **Then** its plan updates each node's `talos_machine` and replaces each config ISO, and nothing else. No Kubernetes component restarts, and the next sync changes nothing
- **Level:** live, in the run by hand, which has the page's order. The `upgrade` stage syncs before the upgrade, so its last sync has nothing left to write

## What the pages say

Read in review, against the live run.

**The procedure page,** `docs/procedures/upgrade-kubernetes.md`, listed where [Upgrading Talos](../../../../docs/procedures/upgrade-talos.md) is, which links to it:

- **The order:** change `kubernetes_version`, upgrade, sync, then check with `kubectl get nodes`.
- **The warning:** run the upgrade right after the bump. A sync in between that carries another machine config change gives every node the new images at once, and a node added then runs a kubelet newer than the API server.
- **The dry run is not free of effects:** it pulls the new images onto every node and applies each control plane's machine config again.
- **What was run:** patch upgrades within 1.37. Another minor was not run, and several components the platform ships don't list 1.38 yet. The version is the operator's choice.
- **With one control plane** the API doesn't answer while its API server restarts.
- **When it stops:** run it again. When the dry run then says `kubelet is not healthy` for a node ([`kubelet.go#L90`](https://github.com/siderolabs/talos/blob/v1.15.0/pkg/cluster/kubernetes/kubelet.go#L90), source read, not run), how to look at that kubelet, and to ask for help. It has no repair ([decision](../decisions.md#the-page-has-no-repair-of-a-dead-kubelet)).

**The release notes** are two ([decision](../decisions.md#the-change-to-sync-is-changed-not-breaking)):

- **`Changed`:** `cluster sync` no longer upgrades Kubernetes when `kubernetes_version` changes. Its body says what to do instead: after a change of `kubernetes_version`, run `autark8s cluster upgrade <cluster>`, then `cluster sync`.
- **`Added`:** `autark8s cluster upgrade`, with a link to the page. A cluster on v1.37.3 can now move to v1.37.4.

## The live proof

On `barn`, on the installed dev platform:

1. **A new stage, `tests/e2e/run upgrade`,** starts from what `tests/e2e/run cluster-3-cp` builds, three control planes and a worker, here at v1.37.3. That stage comes in a pull request of its own, ahead of this one. `upgrade` bumps the file to v1.37.4, then judges in turn: sync doesn't upgrade; the dry run; the upgrade, interrupted once and run again; a run with nothing left to do; a last sync that changes nothing. Each judgement gets a `--break`, or the stage's section in [dev-platform-tests.md](../../../../docs/contributing/dev-platform-tests.md) says that it has none. It is in this iteration's pull request, as [live proofs](../../../../docs/contributing/live-proofs.md#2-which-run-proves-what) asks when no run proves a change. No stage changes a version today, and later iterations add to this one. It needs about 34 GiB of memory, as `lost3` does.
2. **One run by hand on one control plane and a worker,** from the page: `tests/e2e/run cluster --keep`, the file set to v1.37.3 and upgraded to it, then bumped to v1.37.4, upgraded and synced in the page's order. It reads that sync's plan against the scenario, and runs a second sync, which changes nothing. One control plane is what a first cluster has, and its upgrade was only run in containers, with `talosctl` itself. It also shows a lower patch.

## How they are shown

Each outcome fits in a line, so no separate acceptance test is written. The builder's tests and the live run state it, and review reads them against the scenarios.

The Go tests keep their recording of the pinned `talosctl`'s output, the refusals and the interrupt included, in one file that iteration 1b's guard can read and compare against.

## Not covered

- **etcd's and the nodes' health, a snapshot, the check after, and a sync that refuses:** iterations 2 to 6.
- **A CI job that notices when the pinned `talosctl` prints other lines:** iteration 1b.
- **Minor upgrades:** iteration 7.
- **A cluster the project doesn't have:** reading the cluster's file already refuses it and names the file, with a test of its own.
- **A real kubelet that doesn't come back, up to the limit:** the spike saw the wait, and the test has the limit.
- **A warning for a version the platform doesn't support:** iteration 8.
- **A large cluster, and a control plane recovered or replaced between the bump and the upgrade:** not run.
