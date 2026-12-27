# Decisions

### The guard of the recorded output is a container test

- **Decided (maintainer, 2026-12-26):** iteration 1b is one test. It runs `autark8s cluster upgrade small` on three control planes and a worker of `images/talos-test-node` in rootless podman, checks every component's version, and compares `talosctl`'s step lines with the Go tests' recording. It is a pull request of its own, after the command's.
  - **It may depend on the network,** because the nodes pull their images. The [test-writing guide](../../../docs/contributing/test-writing-guide.md) states it as an exception, in the test's pull request. Its cost: a registry outage fails the run.
  - **It reruns on any change under `cli/`, `adi/` or `go.work`,** because it runs the built binary and no narrower source list is correct (maintainer, by merging #1493 on 2026-12-26), and on a change of the tool pins, the recording, the node image, the fixture or the test. A run takes about 8 minutes on the workstation, up to 10 on a runner.
  - **The starting version is pinned in the test,** one patch below the fixture's, and is bumped by hand at a new minor.
    - **Decided (line lead, 2026-12-26):** the pin is an earlier patch of the fixture's minor. It may fall further behind when Renovate moves the fixture: that is still an upgrade inside the minor, so nobody has to follow it.
    - **At a new minor the test fails,** with a message that says to move the pin to the last patch of the previous minor. That run is then a minor upgrade, which iteration 7 proves live first. Kubernetes 1.38 is on hold, so this doesn't come up before then.
- **Why:** it tests our command and not bare `talosctl`, on three control planes, on a workstation too, and it is not under `.github/`, where only the maintainer merges ([findings](findings.md#cluster-upgrade-on-talos-nodes-in-rootless-containers)).
- **Not in it:** interrupt and resume, the refusals, Cilium and `cluster sync`. So nothing in CI compares the recorded lines of an interrupt or a refusal with a new `talosctl`'s.
- **Rejected:** a CI job on a `talosctl cluster create` docker cluster, the earlier decision. `talosctl cluster create docker` makes only one control plane; adding more by hand was not tried. The job drives `talosctl` itself, needs privileged containers, so it was kept off the workstation, and is under `.github/`. It was estimated about 3 minutes shorter, and never built.

### The change to sync is `Changed`, not `Breaking`

- **Decided (maintainer, 2026-12-26):** two release notes. The command is `Added`. That `cluster sync` no longer upgrades Kubernetes is `Changed`, and its body says what to do instead.
- **Why:** an adopter needs to do nothing to take the release, and upgrading Kubernetes was never documented, tested or offered as something `cluster sync` does. A v0.2 patch can then carry the command.
- **Its cost:** an adopter who relied on a bump and a sync gets a sync that upgrades nothing, without a message until iteration 2, whose sync says to run `autark8s cluster upgrade`. Until then the release note and the procedure page say it.
- **Rejected:** `Breaking`. No page documented the behaviour, so taking it away is not [breaking](../../../docs/contributing/changes.md#what-it-says-about-itself). It would also keep the command out of the v0.2 patches and end releasing them from `main`.

## Sync guards the gap

Built: the rule and why are in [the design page](../../kubernetes-upgrades.md#sync-guards-the-gap).

### The guard is built now, not before minor upgrades

- **Decided (maintainer, 2026-12-26):** iteration 2 is built now, as its scenarios specify.
- **Why:** the deferred Talos upgrade matters more, and this guard is already on its way.
- **Rejected:** deferring it to just before minor upgrades (line lead). A queued machine config change reaches every node at once anyway, so for a patch bump the guard prevents only the extra restarts of the control-plane components, the lost image pre-pull and the skipped checks.

### A node that does not answer is not checked

Built: [the design page](../../kubernetes-upgrades.md#sync-guards-the-gap) holds it.

### No node answers: sync goes on

- **Decided (maintainer, 2026-12-26):** with no control plane answering, sync never refuses. It says it could not read which Kubernetes version the cluster runs, and goes on, whatever the plan changes.
- **Refined (line lead, 2026-12-27):** it goes on only when no node answers. A worker that answers is reached through a control plane, so neither of the reasons below holds: the nodes that answered decide, also when all are workers.
- **Why:** the guard keeps new images from a running cluster. With nothing answering, the cluster is down and there is nothing to protect, or the nodes can't be reached and OpenTofu can't apply a machine config to them either. The recovery of every control plane on another host changes machine configs and must go through sync.
- **Said before the question (line lead, 2026-12-27):** the line stands in for a refusal, so it is read before the yes, and also when the apply fails.
- **Given up, knowingly:** a cluster that is up, whose nodes all miss the 20 second read, is not checked. The window is more than a race: OpenTofu's provider retries each machine config for 10 minutes, so a node that was only restarting still gets it.
- **Rejected:** refusing a plan that changes a machine config or adds a node, the earlier decision. It rested on "no recovery runbook has such a plan", which is false, and on "it would fail anyway", which left that recovery no way through.
- **Rejected:** going on only when the plan creates the VM of every control plane. It reads more of the plan for a case the rule above already covers.

### Each message has one text

Built: [the design page](../../kubernetes-upgrades.md#sync-guards-the-gap) holds it.

## Scope

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
