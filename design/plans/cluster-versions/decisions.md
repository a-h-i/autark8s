# Decisions

### The CI guard is its own pull request

- **Decided (maintainer, 2026-12-26):** the CI job that compares the pinned `talosctl`'s output with the Go tests' recording comes right after the command, as iteration 1b.
- **Why:** the recording exists only once the command's Go tests do. The job needs its own proof that it goes red when `talosctl`'s lines change. Only the maintainer merges a change under `.github/`.
- **Rejected:** inside iteration 1's pull request. The command would not land without its guard, at the cost of a larger review.

### The change to sync is `Changed`, not `Breaking`

- **Decided (maintainer, 2026-12-26):** two release notes. The command is `Added`. That `cluster sync` no longer upgrades Kubernetes is `Changed`, and its body says what to do instead.
- **Why:** an adopter needs to do nothing to take the release, and upgrading Kubernetes was never documented, tested or offered as something `cluster sync` does. A v0.2 patch can then carry the command.
- **Its cost:** an adopter who relied on a bump and a sync gets a sync that upgrades nothing, without a message until iteration 2, whose sync says to run `autark8s cluster upgrade`. Until then the release note and the procedure page say it.
- **Rejected:** `Breaking`. No page documented the behaviour, so taking it away is not [breaking](../../../docs/contributing/changes.md#what-it-says-about-itself). It would also keep the command out of the v0.2 patches and end releasing them from `main`.

## Sync guards the gap

The gap is the time between a change of `kubernetes_version` and the end of `autark8s cluster upgrade`. What sync does in it is in [the scenarios](iterations/2-sync-guards-the-gap-scenarios.md).

### The guard is built now, not before minor upgrades

- **Decided (maintainer, 2026-12-26):** iteration 2 is built now, as its scenarios specify.
- **Why:** the deferred Talos upgrade matters more, and this guard is already on its way.
- **Rejected:** deferring it to just before minor upgrades (line lead). A queued machine config change reaches every node at once anyway, so for a patch bump the guard prevents only the extra restarts of the control-plane components, the lost image pre-pull and the skipped checks.

### The running version is read from each node's machine config

- **Decided (maintainer, 2026-12-26):** sync reads the images in each node's machine config, through `talosctl`.
- **Why:** it is what a sync would overwrite, it shows a half-done upgrade, and it took under 0.15 s for one node ([findings](findings.md#what-a-guard-can-read)).
- **Rejected:** `kubectl get nodes`. It is one request, but shows kubelets only, so it misses an upgrade that stopped before them, and it needs the Kubernetes API.

### No control plane answers: only a dangerous plan is refused

- **Decided (maintainer, 2026-12-26):** when no control plane answers, sync refuses a plan that changes a machine config beyond the version or adds a node, and lets one that carries only the bump through. Any other plan asks no node.
- **Why:** refusing costs little. OpenTofu applies a machine config through the same Talos API, so that sync would fail anyway, and no recovery runbook has such a plan.
- **Rejected:** warning and going on. An API that comes back between the read and the apply would let the danger through.

### A lost node made again is not refused

- **Decided (maintainer, 2026-12-26):** in the gap, sync makes a lost node again on the file's version.
- **Why:** the cluster is short of a node, and an upgrade is not expected to run with a control plane dead (not run). With the node back, it can.
- **Rejected:** refusing it as an added node. Someone in an incident would have to set the version back first, and after a half-done upgrade even that doesn't help.

### The refusal has no override flag

- **Decided (maintainer, 2026-12-26):** no flag.
- **Why:** setting `kubernetes_version` back lets a change through safely, and `autark8s cluster tofu <cluster> -- apply` is there for the rest, as it is for DNS.
- **Rejected:** `--allow-version-gap`, a flag to document whose only use is the danger.

### The nodes are read only when the plan touches a machine config or a node

- **Decided (maintainer, 2026-12-26):** sync reads the nodes, and prints the line that says to run the upgrade, only when the plan touches a machine config or a node, in the dry run too.
- **Why:** a plain sync stays as fast as today and does not depend on the nodes answering. A forgotten upgrade is still caught by the refusal at the next machine config change.
- **Rejected:** the notice on every sync while the gap is open. Every sync would read every node, up to 20 s when one is down. The reminder on a sync with nothing to do belongs to the view of each node's version, iteration 5.

### A plan that changes only a node's VM reads no node

- **Decided (line lead, 2026-12-26):** the nodes are read when the plan creates or updates a `talos_machine`, and not when it changes only a node's VM, such as a lost node made again or a worker with more memory.
- **Why:** sync reads as little as the refusal needs, and no such plan is refused. A recovery doesn't wait up to 20 s for nodes that are down.
- **Its cost:** once a sync has carried the bump, a lost node made again in the gap joins on the new version, and sync doesn't say so.
- **Rejected:** reading the nodes for a change of a VM too, which needs a second rule on the VMs' changes. Reopen when the maintainer wants that notice, or with minor upgrades (iteration 7), where a node that joins on a newer minor than the API server is no longer harmless.

### A node that does not answer is not checked

- **Decided (line lead, 2026-12-26):** as long as one control plane answers, the nodes that answered decide. One that didn't is named and not checked.
- **Why:** a dead worker doesn't hold up a change of the others, and OpenTofu can't apply a config to a node that doesn't answer.
- **Its cost:** a node that comes back between the read and the apply can get the change, with the new images. Reopen at minor upgrades (iteration 7).
- **Rejected:** refusing while any node doesn't answer.

### The line is printed once, after OpenTofu's output

- **Decided (line lead, 2026-12-26):** at the end of a dry run, after a no, or after the apply. Not after an apply that failed.
- **Why:** it is what to do next, and OpenTofu's output would bury it anywhere else. After a failed apply, the error comes last.
- **Rejected:** before the question and again after the apply.

### A new cluster is not guarded

- **Decided (line lead, 2026-12-26):** when the plan only creates `talos_cluster.this`, sync reads no node and refuses nothing.
- **Why:** nothing runs yet that the file's version could differ from.
- **Rejected:** reading the nodes of a new cluster too, up to 20 s on every first sync.

### Each message has one text

- **Decided (line lead, 2026-12-26):** the refusal and the line each have one text that is true whichever side is newer. It names the versions the nodes run and the file's, and both ways out.
- **Why:** the adopter sees both versions and knows which one is meant.
- **Rejected:** a text per direction, which was wrong for an added node and for several versions.

## Scope

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
