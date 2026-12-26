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

- **Decided (maintainer, 2026-12-26):** when no control plane answers, sync refuses a plan that changes a machine config or adds a node, and lets any other through.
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

### A sync with nothing to do says it too

- **Decided (maintainer, 2026-12-26):** the line that says to run the upgrade is also in the dry run, and in a sync with nothing to do.
- **Why:** the dry run is what people read. Without the line, a sync with nothing to do says that the cluster matches its topology while it runs an older Kubernetes.
- **Rejected:** print it only when the plan touches a machine config or a node (line lead): every sync would then skip the read of the nodes, up to 20 s when one is down. Reopen when syncs are found slow in practice.

## Scope

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
