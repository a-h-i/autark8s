# Decisions

### The CI guard is its own pull request

- **Decided (maintainer, 2026-12-26):** the CI job that compares the pinned `talosctl`'s output with the Go tests' recording comes right after the command, as iteration 1b.
- **Why:** the recording exists only once the command's Go tests do. The job needs its own proof that it goes red when `talosctl`'s lines change. Only the maintainer merges a change under `.github/`.
- **Rejected:** inside iteration 1's pull request. The command would not land without its guard, at the cost of a larger review.

### The change to sync is `Changed`, not `Breaking`

- **Decided (maintainer, 2026-12-26):** two release notes. The command is `Added`. That `cluster sync` no longer upgrades Kubernetes is `Changed`, and its body says what to do instead.
- **Why:** an adopter needs to do nothing to take the release, and upgrading Kubernetes was never documented, tested or offered as something `cluster sync` does. A v0.2 patch can then carry the command.
- **Its cost:** an adopter who relied on a bump and a sync gets a sync that upgrades nothing, without a message until iteration 2, whose sync says to run `autark8s cluster upgrade`. Until then the release note and the procedure page say it.
- **Rejected:** `Breaking`, which [changes.md](../../../docs/contributing/changes.md#what-it-says-about-itself) reads towards, since clusters behave differently after the release. It would keep the command out of the v0.2 patches and end releasing them from `main`.

## Scope

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
