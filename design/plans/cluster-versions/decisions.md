# Decisions

### Sync's guards follow upstream's version skew policy

- **Decided (maintainer, 2026-12-28):** the guard of the gap in `cluster sync` is removed, and a new one is designed from [upstream's version skew policy](https://kubernetes.io/releases/version-skew-policy/) and its upgrade order. Two iterations: 9 removes the guard, 10 designs and builds the new one.
- **Why:** the guard has rules by case: a new node is refused, a node made again passes, and a patch is treated like a minor. That is stricter than the policy within a minor and blind to it across one, and it stands in the way of a recovery, such as taking a lost control plane out of the file. Adding, making again or destroying a node gets no rule of its own beyond the policy and the order.
- **What we follow** (the policy read on 2026-12-28; it states every rule in minors):
  - API servers in a cluster are within one minor of each other. A kubelet is never newer than the API server and at most three minors older. The controller manager and the scheduler are never newer than the API server and at most one minor older. No minor is skipped.
  - The order: the API server, then the controller manager and the scheduler, then the kubelets of every node, then kube-proxy. `talosctl upgrade-k8s` follows it.
  - **Ours, not the policy's:** Talos and the CNI support the version before anything else. `talosctl` checks Talos; nothing checks the CNI.
  - **Draining (maintainer, 2026-12-28):** the policy says to drain a node before a minor upgrade of its kubelet, and `talosctl upgrade-k8s` neither cordons nor drains. The command offers a way that attempts to drain, for those who want it. It is not the default.
- **The design page cites the policy and the order,** and has a flowchart of what the commands do, kept true as each iteration is built.
- **Removed first, so the new guard starts from nothing.**
- **Rejected:** a line of our own when sync makes a lost node again in the gap, and a refusal of it. Both are rules by case. A refusal would also leave a host lost during an upgrade no way back without steps by hand.

### What the guard from the policy holds in `cluster sync`

- **Decided (maintainer, 2026-12-29):** a sync can do two things to a Kubernetes version, and the guard holds the policy for each. Everything else, a destroyed node included, has no rule.
  - **A node made from the file,** added or made again, joins on the file's version. It is let through unless its kubelet would be a minor newer than an API server. So within a minor it always goes through, and across a minor once every API server runs the file's minor. Added and made again are the same case.
  - **A change of a running node's machine config while the file is ahead** moves that node to the file's version, on every node the plan changes at once.
    - **Within a minor it is allowed,** since the policy has no rule there. Sync says before its question that the plan also moves these nodes to the file's version. The cost: the components restart together, and the API failed for about 9 seconds when it was seen.
    - **Across a minor it is never applied as it is:** sync upgrades first, or refuses where no upgrade can run. Applied, it breaks the order, skips `talosctl`'s checks for what was removed, and lets a skipped minor through.
- **A refusal never names a way on that fails (line lead, 2026-12-29):** where a node is a minor or more ahead of the file, `talosctl` refuses to go back, so the refusal says to set `kubernetes_version` to the newest the nodes run.
- **A made control plane (line lead, 2026-12-29)** is also refused where its API server would be more than one minor from another, the policy's bound between API servers. Where the file is two minors or more ahead, the refusal names the next minor to upgrade to.
- **After the review (line lead, 2026-12-29):** a made control plane is refused while a running kubelet is a minor newer than the file, and a made node's refusal that names an upgrade also says the way on for a lost node.
- **Why not the old guard's rules:** refusing a config change within a minor blocked a recovery, such as taking a lost control plane out of the file, for a rule upstream does not have.
- **Sync runs the upgrade** where only that keeps the cluster from its file, and is built ([how and why](../../kubernetes-upgrades.md#what-sync-does-with-a-version)).
  - **A lost node while the file is a minor ahead (maintainer, 2026-12-30):** such a plan stays refused, with the way on of two syncs that the refusal names: set `kubernetes_version` back, sync, set it forward, sync. A spike ran that way end to end ([findings](findings.md#a-lost-node-made-on-the-version-the-cluster-runs-by-hand)). Iteration 13 is only the fix that lets an upgrade start when the file's first control plane is the lost one.
    - **Rejected:** one sync that makes the lost node on the version the cluster runs. Handing OpenTofu another version than the file states means editing the cluster's file, which loses the bump without a word after a killed sync, or a file of sync's own, which is state that can go stale.
    - **Rejected:** one sync that deletes the lost node's Node object, upgrades the rest and then makes the node. TopoLVM deletes the storage claims of a node whose Node object is deleted ([findings](findings.md#what-deleting-a-lost-nodes-node-object-touches)), so it could cover only nodes without a data disk: a lost control plane. Too little for what it adds. It is in [not doing](../../not-doing.md).

### The platform's own components declare the Kubernetes versions they support

- **Decided (maintainer, 2026-12-28):** beyond upstream's policy, we check the components the platform ships and a cluster can't do without: Cilium, cert-manager, ExternalDNS, TopoLVM and Envoy Gateway. Each declares the Kubernetes versions it supports as a semver range, and the check resolves the ranges against the version asked for, as a package manager resolves declared ranges.
- **Why:** these are core parts of the platform, and one that does not support a Kubernetes version can break a cluster badly. Upstream's policy has no reason to speak of them.
- **Kept simple:** ranges, and nothing else.
- **Advisory only (maintainer, 2026-12-28):** in an upgrade the ranges advise and never refuse. An adopter can always go ahead with a version outside one.
- **The ranges belong to the platform (maintainer, 2026-12-28):** a range is declared beside the component's version in the platform's manifests, so a release carries the ranges of what it ships. A check keeps them fresh: a component's version can't change without its range being looked at.
- **Open:** which version of a component the check reads, the one a platform release ships or the one a cluster runs, and how the check knows a range was looked at.

### A plain sync after a Talos bump stays as it is until the Talos command

- **Decided (maintainer, 2026-12-29):** nothing is built now against a plain `cluster sync` that, after a change of `talos_version`, upgrades every node in one apply. `ignore_changes = [image]` on `talos_machine` ships with the Talos command, which is then the way to upgrade.
- **Why:** adopters know it, and [the procedure](../../../docs/procedures/upgrade-talos.md) tells them to apply one node at a time.
- **Rejected:** a refusal in sync of a plan that changes a running node's Talos image, a rule by case of the kind taken out of sync. And `ignore_changes = [image]` now, by itself (recommended by the line lead and the tech lead): it makes a plain sync harmless, but today's procedure stops working, and it would have to be rewritten to `talosctl upgrade` by hand before the command's checks exist.

### Sync learns of an unfinished upgrade from the cluster, never from a marker

- **Decided (maintainer, 2026-12-30):** `cluster sync` keeps no marker of an upgrade it started. Where it cannot tell today that an upgrade is unfinished (a stop at the last kubelet or at the manifests leaves every machine config on the file's version), it will ask the cluster: the versions the kubelets report, and what else of an upgrade can be read from it. That is built with the Talos upgrade, which needs the same. Until then the message after a stop names `autark8s cluster upgrade`, then `autark8s cluster sync`.
- **For a Talos upgrade, an annotation on the node names its target** (the maintainer, 2026-12-31). It records intent, and progress is still read from the nodes ([the new sync](../cluster-sync/decisions.md#annotations-on-the-nodes-and-no-state-of-syncs-own)).
- **Why:** a tool's state comes apart from what is real, which is the trouble with OpenTofu's. What the cluster answers is always true.
- **Its cost until then:** a job that ignores a failed sync and syncs again with `--apply` applies the plan and exits 0 with a kubelet behind.
- **Rejected:** a comment in the cluster's file as the marker (the maintainer's cheaper form): a job on a fresh checkout does not see it, sync would start writing a tracked file, and `cluster upgrade` would have to write and clear it too. A ConfigMap in the cluster: it can't be read with the API server down, and an upgrade run by hand or an etcd restore leaves it wrong. Two operators syncing the same cluster is not a case to build against.

### The order after iteration 3

- **Decided (maintainer, 2026-12-29):** 9 and 10 (sync's guards), 12 (sync runs the upgrade), 13 (an upgrade starts with the first control plane lost), 7 (minor upgrades), then Talos upgrades, then 5 (the view of versions) and 8 (the supported-versions warning). 11 (draining) is taken into the design for Talos. 6 (the etcd snapshot) comes later.
- **Why:** v0.3 is to be more polished and mature. The command is proven only on patch upgrades, which is its largest gap, and v1.36 to v1.37 can be proven now. A Talos upgrade needs a drain, a snapshot and a wait for each node too, so those are designed once for both.
- **The discovery for Talos starts now,** beside the iterations, as spikes that commit nothing. It answers whether `autark8s` can upgrade a cluster's Talos with one command, as safely as `cluster upgrade` does for Kubernetes, and what that needs. The live runs of 9, 10 and 7 go first on the machine they share; if a spike would hold up 10, 10 wins.
- **v0.3 waits for Talos upgrades (maintainer, 2026-12-29).** It holds 12, 13, 7 and the Talos upgrade command. 5, 8 and the etcd snapshot (6) can come after it.
- **The etcd snapshot (6) is not part of the Talos design (maintainer, 2026-12-29):** it comes later, and can be built beside the other iterations.
- **The drain (11) belongs first to the Talos upgrade (maintainer, 2026-12-29),** since that is the one that restarts nodes. It is optional there: a restart is usually very fast.
  - **Decided (maintainer, 2027-01-02):** no drain by default. [Sync](../cluster-sync/design.md#before-a-node-or-host-goes-down) drains before installation only on request and runs `talosctl upgrade --drain=false`. The [built-in drain](findings.md#a-talos-upgrade-with-talosctl-outside-opentofu) can block after the new version is already the boot default.
- **Until iteration 8 exists,** the procedure for a minor upgrade tells the adopter to check that Cilium and the platform's other components support the new version. It is part of iteration 7.
- **The upgrade work ships with v0.3,** not in a patch of v0.2: #1632 and #1655 are not backported.
- **Before (maintainer, 2026-12-28):** 4, 7, 5, 8, 6, with Talos deferred until after Kubernetes.

### The guard of the recorded output is a container test

- **Decided (maintainer, 2026-12-26):** iteration 1b is one test. It runs `autark8s cluster upgrade small` on three control planes and a worker of `images/talos-test-node` in rootless podman, checks every component's version, and compares `talosctl`'s step lines with the Go tests' recording. It is a pull request of its own, after the command's.
  - **It may depend on the network,** because the nodes pull their images. The [test-writing guide](../../../docs/contributing/test-writing-guide.md) states it as an exception, in the test's pull request. Its cost: a registry outage fails the run.
  - **It reruns on any change under `cli/`, `adi/` or `go.work`,** because it runs the built binary and no narrower source list is correct (maintainer, by merging #1493 on 2026-12-26), and on a change of the tool pins, the recording, the node image, the fixture or the test. A run takes about 18 minutes on a busy workstation.
  - **It upgrades twice:** across a minor, from the last patch of the minor before the fixture's to an earlier patch of the fixture's, then by a patch to the fixture's (maintainer, 2026-12-31). Both starting versions are pinned in the test and bumped by hand at a new minor, when the test fails with a message that says to. Kubernetes 1.38 is on hold, so this doesn't come up before then.
    - **Decided (line lead, 2026-12-26):** the patch upgrade's start may fall further behind when Renovate moves the fixture: that is still an upgrade inside the minor.
- **Why:** it tests our command and not bare `talosctl`, on three control planes, on a workstation too, and it is not under `.github/`, where only the maintainer merges ([findings](findings.md#cluster-upgrade-on-talos-nodes-in-rootless-containers)).
- **Not in it:** interrupt and resume, the refusals, Cilium and `cluster sync`. So nothing in CI compares the recorded lines of an interrupt or a refusal with a new `talosctl`'s.
- **Rejected:** a CI job on a `talosctl cluster create` docker cluster, the earlier decision. `talosctl cluster create docker` makes only one control plane; adding more by hand was not tried. The job drives `talosctl` itself, needs privileged containers, so it was kept off the workstation, and is under `.github/`. It was estimated about 3 minutes shorter, and never built.

### The change to sync is `Changed`, not `Breaking`

- **Decided (maintainer, 2026-12-26):** two release notes. The command is `Added`. That `cluster sync` no longer upgrades Kubernetes is `Changed`, and its body says what to do instead.
- **Why:** an adopter needs to do nothing to take the release, and upgrading Kubernetes was never documented, tested or offered as something `cluster sync` does. A v0.2 patch can then carry the command.
- **Its cost:** an adopter who relied on a bump and a sync gets a sync that upgrades nothing and says to run `autark8s cluster upgrade`.
- **Rejected:** `Breaking`. No page documented the behaviour, so taking it away is not [breaking](../../../docs/contributing/changes.md#what-it-says-about-itself). It would also keep the command out of the v0.2 patches and end releasing them from `main`.

## Scope

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
