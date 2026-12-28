# Decisions

### The order after iteration 3

- **Decided (maintainer, 2026-12-28):** 4 (verification after), 7 (minor upgrades), 5 (the view of versions), 8 (the supported-versions warning), 6 (the etcd snapshot).
- **Why:** v0.3 is to be more polished and mature. The command is proven only on patch upgrades, which is its largest gap, and v1.36 to v1.37 can be proven now. The snapshot waits until taking and restoring one are commands.
- **The upgrade work ships with v0.3,** not in a patch of v0.2: #1632 and #1655 are not backported.

### The check returns a state, and one serializer prints it

- **Decided (maintainer, 2026-12-28):** the check of etcd and the nodes returns a state type: each control plane's etcd health, each node's `Ready` and kubelet version, and what could not be read. It builds no lines. One serializer turns a state into the lines, and every place the command runs the check uses it, so the output is consistent.
- **Why:** the check runs at four points. Lines built where the reads happen can't answer a question such as "is a kubelet behind?", and wording written at each point drifts.
- **It is one check in the code,** called from each point, never copied.
- **No interface for the serializer** while text is its only format. A second format, such as JSON for the view of versions, adds one then.
- **It lands as a refactor of its own,** which keeps the output line for line, before iteration 4 adds the kubelet version and the call after a success.

### What verification after an upgrade does to the exit code

- **Decided (maintainer, 2026-12-28):** after an upgrade `talosctl` reported as done, a kubelet on another version is exit 1, and the command does not say `upgraded`. A node that is not `Ready`, an etcd member that is not healthy and a read that failed are reported with exit 0.
- **Why:** with a kubelet left behind, `upgraded` would be false, and a script that chains the upgrade and `cluster sync` would go on. The cluster's health after an upgrade that happened is reported and not judged, as before the upgrade.
- **Rejected:** always exit 0, the rule of the check before the upgrade. Simpler, but it reports an outcome that did not happen as a success.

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
- **Its cost:** an adopter who relied on a bump and a sync gets a sync that upgrades nothing and says to run `autark8s cluster upgrade`.
- **Rejected:** `Breaking`. No page documented the behaviour, so taking it away is not [breaking](../../../docs/contributing/changes.md#what-it-says-about-itself). It would also keep the command out of the v0.2 patches and end releasing them from `main`.

## Scope

### Kubernetes before Talos

- **Decided (maintainer, 2026-12-25):** Kubernetes upgrades are built first; Talos upgrades are deferred, not dropped.
- **Why:** a Kubernetes upgrade reboots and drains nothing, and running clusters have no path to a patch (#527).
