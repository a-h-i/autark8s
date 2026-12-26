# Decisions

## The upgrade command

### The CLI drives `talosctl upgrade-k8s`

- **Decided (maintainer, 2026-12-25):** `autark8s cluster upgrade <cluster>` runs `talosctl upgrade-k8s`, a dry run first.
- **Why:** it has a real dry run, where an OpenTofu plan shows only the version's change. It leaves room for our own checks and an etcd snapshot. Talos upgrades need the CLI to drive the nodes anyway, so one command serves both.
- **Rejected:** `cluster sync` upgrades through the provider's `talos_cluster`, as it does today. It calls the same library, so the order, the waits and the missing health check are the same; it has no dry run of the upgrade.

### The dry run is `talosctl`'s, with its image pre-pull

- **Decided (maintainer, 2026-12-25):** the dry run runs `talosctl upgrade-k8s --dry-run` as it is, pre-pull included.
- **Why:** it gives upstream's checks and the change of each component on each node, shows that every image can be pulled, and leaves the images ready for the upgrade.
- **Rejected:** `--pre-pull-images=false`, which keeps the dry run to half a second and off the nodes' disks, but finds an image that can't be pulled only when the upgrade starts.
- **Rejected:** a dry run of our own that only reads each node's version. It writes nothing, and loses upstream's checks until the upgrade.

### OpenTofu never upgrades Kubernetes

- **Decided (maintainer, 2026-12-25):** `lifecycle { ignore_changes = [kubernetes_version] }` on `talos_cluster`.
- **Why:** `kubernetes_version` is required there and a change runs the provider's upgrade, so without it a bump and a sync upgrade with no dry run.
- **Rejected:** keeping the provider as a second path. Two ways to upgrade, and the unguarded one is the easier to reach by accident.
- **Reopen when:** a spike shows `ignore_changes` breaks a control plane's recovery. A new cluster's bootstrap passed with it.

### The file states the version

- **Decided (maintainer, 2026-12-25):** the command takes the version from `kubernetes_version` in the cluster's file, and has no `--to` flag.
- **Why:** a flag would let the file and the cluster disagree.

### The command refuses only the versions `talosctl` refuses

- **Decided (maintainer, 2026-12-26):** a lower patch and the next minor go through, 1.38 included.
- **Why:** the version is the operator's choice, and the dry run shows it before anything changes. A warning for a version the CLI doesn't support is a later iteration.
- **Rejected:** refusing any other minor until one is proven. It takes the choice from the operator, and needs the running version, which iteration 1 doesn't read.

### The limit is per node and step

- **Decided (maintainer, 2026-12-26):** the deadline is per node. The command reports on each node, and the next upgrade carries on from there.
- **How:** `talosctl` goes component by component and comes back to each node, so the clock starts again at each `"<node>": starting update` line. A step has 10 minutes. So have the start, each image pull and the manifests, in the dry run too.
- **Why:** the size of the cluster no longer matters, and a stop names the node and what it waited for.
- **Why 10 minutes:** `talosctl` ends its own pod wait after 5 and gives the reason, so the limit must be longer. A normal step took up to about 75 s in the spikes (`33-clean-run-samples.txt`).
- **Its cost:** it reads `talosctl`'s output.
- **Rejected:** one deadline for the run, 10 minutes and 5 per node. It waits over two hours for a dead kubelet on 25 nodes.
- **Rejected:** stopping after 10 minutes without output. It depends on how often `talosctl` prints while it waits, and doesn't say which node is done.

### A `talosctl` the command can't read stops it

- **Decided (maintainer, 2026-12-26):** when the dry run succeeds but shows no step the command knows, the command stops before it asks or upgrades.
- **Why:** the limit reads those steps. Without them it would cut a healthy upgrade halfway.
- **Its cost:** an adopter who pinned a `talosctl` with other output can't use the command.
- **Rejected:** a warning, and an upgrade with no limit. A kubelet that does not come back then makes it wait forever.

### The CI guard is its own pull request

- **Decided (maintainer, 2026-12-26):** the CI job that compares the pinned `talosctl`'s output with the Go tests' recording comes right after the command, as iteration 1b.
- **Why:** the recording exists only once the command's Go tests do. The job needs its own proof that it goes red when `talosctl`'s lines change. Only the maintainer merges a change under `.github/`.
- **Rejected:** inside iteration 1's pull request. The command would not land without its guard, at the cost of a larger review.

### The change to sync is `Changed`, not `Breaking`

- **Decided (maintainer, 2026-12-26):** two release notes. The command is `Added`. That `cluster sync` no longer upgrades Kubernetes is `Changed`, and its body says what to do instead.
- **Why:** an adopter needs to do nothing to take the release, and upgrading Kubernetes was never documented, tested or offered as something `cluster sync` does. A v0.2 patch can then carry the command.
- **Its cost:** an adopter who relied on a bump and a sync gets a sync that upgrades nothing, without a message until iteration 2, whose sync says to run `autark8s cluster upgrade`. Until then the release note and the procedure page say it.
- **Rejected:** `Breaking`, which [changes.md](../../../docs/contributing/changes.md#what-it-says-about-itself) reads towards, since clusters behave differently after the release. It would keep the command out of the v0.2 patches and end releasing them from `main`.

### The page has no repair of a dead kubelet

- **Decided (maintainer, 2026-12-26):** the procedure page says only how to look at the kubelet, and to ask for help.
- **Why:** the spike broke the kubelet with an image that doesn't exist, through a `talosctl` flag the command doesn't pass, and the pre-pull fails on such an image before any node changes. The repair cures only that fault.
- **Rejected:** breaking a kubelet the same way in the live proof and writing the repair from it. It costs a longer proof and page.
- **Reopen when:** a kubelet is seen not to come back for another reason.

## Scope

### The first version has no snapshot and no verification

- **Decided (maintainer, 2026-12-25):** iteration 1 is the dry run and the upgrade. The snapshot, the checks and the verification are later iterations.
- **Why:** small iterations are each proven live; taking and restoring an etcd snapshot deserve their own commands and procedures.

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
