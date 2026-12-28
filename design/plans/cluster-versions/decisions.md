# Decisions

### The upgrade command's own checks and messages

- **Decided (maintainer, 2026-12-28):** the command's messages and the procedure don't depend on the wording of `talosctl`'s errors, and the platform gives its own checks and messages.
  - **The last line of a failed run repeats none of `talosctl`'s words.** It says that `talosctl` failed and that what it said is above.
  - **Iteration 3 is a check of our own:** etcd healthy on every control plane and every node `Ready`. It reports what it finds and does not refuse: in a terminal the question still follows, and with `--apply` the upgrade goes on.
- **Decided (line lead, 2026-12-28):** the check reads structured output, never text made for people, and runs again when `talosctl` fails, so that the command says what is wrong itself.
- **Why:** `talosctl`'s wording can change with any release, and its last line may be one reason of several; a stopped upgrade ended in only `timeout` ([findings](findings.md#what-the-upgrades-dry-run-catches-on-an-unhealthy-cluster)).
- **Rejected:** joining the reasons `talosctl` indents under its message into the last line, built first in #1632: it reads another tool's layout as structure. No check at all, with a line in the procedure, chosen first and then given up for the reason above. A check that refuses: the command refuses nothing `talosctl` does not.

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
