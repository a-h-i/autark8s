# Design

Status: approved 2026-12-31

What is wanted and why is in [outline.md](outline.md), and what was decided in [decisions.md](decisions.md).

**Iterations 1 to 3 are built, and 4 can start.** The facade ([its plan](../cli-project-rules/yaml-writes.md), [#1834](https://github.com/a-h-i/autark8s/issues/1834)) that they rest on is merged.

## Goals

- A cluster with a bucket gets snapshots on a schedule, and someone is told when they stop.
- A snapshot opens and restores the same way however it was taken.
- A damaged snapshot, or another cluster's, is refused before etcd sees it.
- After a restore, what kept running (kubelets, Cilium, controllers) follows the cluster again without a restart by hand.
- A person takes one with one command, before risky work.

## Architecture

- **The facade owns the settings.** `etcd.backups` is a part of `Cluster`, read and checked through `cli/internal/model`. There is no reader and no YAML code of our own.
- **`take`, `decrypt`, `verify` and `restore` are built:** [how a snapshot is checked](../../control-plane-recovery.md#a-snapshot-is-checked-before-anything-is-wiped), and [how a restore ends](../../control-plane-recovery.md#a-restore-says-how-it-ended).
- **The schedule** is built: [scheduled etcd snapshots](../../etcd-snapshots.md).

## The iterations

Each is one pull request.

1. **Take, decrypt and verify a local file:** built (#2091).
2. **Restore a local file:** built (#2163). The pages keep the restarts of the kubelet and Cilium until the maintainer has judged its live runs. The check that a new pod starts stays.
3. **The schedule and its alert** are [built](../../etcd-snapshots.md).
4. **Walk the runbooks as an adopter.**
   - **Shown by:** someone who built none of it takes, finds, decrypts and restores a snapshot on the dev platform from the published pages alone, for each runbook that uses one.
   - **The walk** checks that the pages agree with each other, and notes every step that is copied by hand, looked up elsewhere or easy to get wrong.
   - **The commands are then reworked or added to** where the walk shows a need. Candidates: listing the bucket's snapshots, and `decrypt` or `restore` fetching the latest one.
   - **What no run has shown yet** about a restore, to be covered on the way where it is cheap: more than one worker; a TopoLVM volume that is bound again; a recovery on another host while the old one lives.
   - **Before v0.3 is tagged,** while names and flags can still change without breaking an adopter. A large rework is a pull request of its own.

Beside them:

- **In CI,** [a restore on Talos in containers](iterations/ci-snapshot-containers-scenarios.md) keeps `talos-backup` and our commands together. It lands in parts.
- **On the dev platform,** [the scenarios across iterations 1 to 3](iterations/across-1-to-3-scenarios.md): a snapshot of `talos-backup` goes through `verify`, `decrypt` and `restore`. They run once all three are merged, and stay as a live test.
