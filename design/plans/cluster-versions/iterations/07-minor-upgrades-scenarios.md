Status: approved 2026-12-31

# Minor upgrades: scenarios

Iteration 7 of [the plan](../design.md#iterations). It is small: a minor upgrade from v1.36 to v1.37 [works](../findings.md#a-minor-upgrade-from-v136-to-v137) with the commands as they are.

- **The outcome:** an adopter can trust `autark8s cluster sync` and `autark8s cluster upgrade` with a minor upgrade. CI notices when `talosctl` prints a minor upgrade differently, a removed setting doesn't leave the adopter stuck, and the procedure says what to check first.
- **What the adopter types does not change.**

## What holds already

| What                                                                                                    | Held by                                                                                                                                              |
| ------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| A sync takes a cluster from v1.36.8 to v1.37.3 on VMs, with an interrupt after the first API server     | The dev platform's [`upgrade` stage](../../../../docs/contributing/dev-platform-tests.md#the-upgrade-stage), steps `preview`, `cutoff` and `carried` |
| `cluster upgrade` does the same minor in one run on VMs                                                 | Run once by hand, with [a plan saved before it](../findings.md#a-plan-saved-before-an-upgrade-applied-after-it)                                      |
| Sync decides across a minor by the version skew policy                                                  | Go tests                                                                                                                                             |
| A dry run that fails ends either command with no version changed, no question, and what `talosctl` said | Go tests                                                                                                                                             |

CI has no minor upgrade: its container test goes from v1.37.3 to v1.37.4, and so does the recording that the Go tests replay.

## The gap a removed setting opens

Each Kubernetes minor removes feature gates, flags and API versions. `talosctl`'s dry run looks for them in what the nodes run, and fails when it finds one. From v1.36 to v1.37 it looks for five feature gates, a list of kubelet flags and two API versions. The platform sets none of the gates or flags. An adopter can, in a [patch of their own](../../../../docs/project/talos.md#clusterpatches-the-clusters-own-patches).

The adopter's natural fix is to take the setting out of the patch and sync again. That can't work while the file is a minor ahead:

- the plan now changes a machine config, so sync upgrades first;
- the nodes still run the old setting, so the dry run fails again;
- the fix is in the plan, and the plan waits for the upgrade.

The way out is to set `kubernetes_version` back, sync the fix, then set it forward. Today neither sync nor the procedure says so for this case.

## Scenarios

The cluster is `small`: three control planes and a worker.

### CI runs a minor upgrade, then the patch upgrade it runs today

**1. The container test upgrades across a minor, then by a patch**

- **Given** the container cluster runs v1.36.8
- **When** the test sets the file to v1.37.3, runs `autark8s cluster upgrade small` and answers `y`
- **Then** the command exits 0, and every component of every node runs v1.37.3
- **When** it then sets the file to v1.37.4 and runs the command again, as the test does today
- **Then** the command exits 0, and every component of every node runs v1.37.4
- **And** the check still names the frozen etcd and the worker that is not `Ready`, as today
- **Level:** the container test in CI

**2. A minor upgrade that `talosctl` prints differently fails CI**

- **Given** a dry run and an upgrade recorded from a minor upgrade, beside the patch recordings the Go tests replay today. They hold the two lines a patch upgrade does not print:

  ```text
  checking for removed Kubernetes component flags
  checking for removed Kubernetes API resource versions
  ```

- **When** the pinned `talosctl` prints other step lines than the recording, for the minor or for the patch
- **Then** the container test fails and shows the lines that differ
- **Level:** the container test in CI. The spike showed that it can fail: against today's recording, a minor upgrade failed on exactly these two lines

### A removed setting does not leave the adopter stuck

**3. The fix is in the plan that waits: sync names the way on**

- **Given** the nodes run v1.36.8 with a feature gate that v1.37 removed, the file says v1.37.4, and I took the gate out of my patch
- **When** I run `autark8s cluster sync small`, with or without `--apply`, and the dry run fails
- **Then** sync passes on what `talosctl` said, and says on standard error:

  ```text
  this plan's machine config changes wait for the upgrade. If one of them fixes what talosctl said, set kubernetes_version back to v1.36.8 and sync, then set it forward and sync again
  ```

- **And** it ends as today, asks nothing and exits 1:

  ```text
  talosctl upgrade-k8s failed with exit status 1: what it said is above; no version changed, and none of the plan's changes are made
  ```

- **And** the line rests on the plan and the versions the nodes run, never on `talosctl`'s words. So it also shows when the dry run failed for another reason, which is why it says "if"
- **Level:** a Go test; once by hand on VMs

**4. The line is left out where it would mislead**

- **Given** scenario 3, but one of these holds:
  - the plan changes no machine config beyond the version: there is no fix in it to bring forward;
  - the nodes that answer run more than one version, as after a stopped upgrade: with the file set back, a sync refuses the change;
  - I pressed Ctrl-C during the dry run
- **Then** sync ends as it does today, without the line
- **Level:** Go tests

**5. The way on ends on the new version**

- **Given** scenario 3
- **When** I set `kubernetes_version` back to v1.36.8 and sync, then set it to v1.37.4 and sync
- **Then** the first sync upgrades nothing and takes the gate off every node
- **And** the second upgrades, and every node is `Ready` on v1.37.4
- **Level:** once by hand on VMs

## What the pages say

No test holds these. The reviewer reads them against this list.

- **[The procedure](../../../../docs/procedures/upgrade-kubernetes.md):**
  - Before a new minor, check that Cilium and the platform's other components support it. No command checks that. This is [decided](../decisions.md#the-order-after-iteration-3) and not on the page.
  - `talosctl`'s dry run fails on a removed feature gate, flag, admission plugin or API version. It prints a table with the node's address, the component and the setting, or the API version and how many objects use it. Nothing has changed at that point.
  - A setting from a patch is fixed as in scenario 5. Objects of a removed API version are moved to a newer one, and the sync is run again.
  - `Tested with` keeps "from 1.36 to 1.37", which is true. It adds that this was on three control planes and a worker, and that a single control plane and apps serving during the upgrade were not tried.
- **[The design page](../../../kubernetes-upgrades.md):**
  - The line of scenario 3, and why.
  - The dry run can miss a removed setting on a second run. `talosctl` reads the version it starts from off the control planes, never the kubelets. Once the control planes are on the new minor it checks nothing, though kubelets are still on the old one. A setting added after the first dry run is then found only when a kubelet does not come back.
- **[What the tests show](../../../../docs/contributing/testing.md):** the container test upgrades across a minor and then by a patch. [The decision on its starting version](../decisions.md#the-guard-of-the-recorded-output-is-a-container-test) changes with it.

## Not in this iteration

- **Nodes named by name in `talosctl`'s table.** We would have to read the table, and our messages do not depend on `talosctl`'s wording. The address is in the cluster's file.
- **A new line in `cluster upgrade` for a removed setting.** It has no plan that waits, so it can't know that a fix does. The procedure covers it.
- **A check of our own for removed settings.** `talosctl` has the list for each minor.
- **A guard for the second run that checks nothing.** It needs a removed setting put on the nodes in the middle of an upgrade.
- **New recordings of an interrupt or a refusal.** They stay from a patch upgrade, and nothing in CI compares them today either.
- **Dropping the patch upgrade from CI.** The maintainer keeps it: the container test does both, the minor first.
- **A new step in the `upgrade` stage.** It takes about an hour, and scenario 5 is a proof to run once.
- **Kubernetes v1.38,** which is on hold, and the warning for unsupported versions (iteration 8).

## For the builder to verify first

- **That the container cluster starts on v1.36.8.** Its kubelet needs the feature gate `KubeletInUserNamespace` in the test's machine configs, because the containers are rootless. The spike ran it so. The gate is on by default from v1.37.
- **What the second upgrade adds to the container test's time in CI.** It took about 10 minutes with one. Say what it takes with two; if it is much more than twice, stop and say so.
- **Which tests read the versions in the recording.** At least the Go tests of the dry run and the test of the `upgrade` stage's judgements expect v1.37.3.
- **That a patch in the project sets the gate on v1.36.8 nodes,** and that taking it out removes it from them. The spike set it with `talosctl`, not through a sync.

## The live proof

- **On the dev platform's VMs, once by hand:** three control planes and a worker at v1.36.8, with the feature gate `AnyVolumeDataSource` set in a patch.
  1. Set the file to v1.37.4 and sync: the dry run fails and names the gate. Only the version changed, so the line of scenario 3 is not there.
  2. Take the gate out of the patch and sync: it fails again, with the line.
  3. Do what the line says: every node is `Ready` on v1.37.4, and the next sync says `small matches its topology: nothing changed`.
- **The container test,** in CI on the pull request.
- **Not shown live:** a removed flag, admission plugin or API version, a single control plane, and apps serving during the upgrade.
- **Release note:** `Changed`: where a minor upgrade's dry run fails, sync says how to apply a fix that is in the same plan.
