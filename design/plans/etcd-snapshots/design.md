# Design

Status: approved 2026-12-30 as the general plan. On hold.

What is wanted and why is in [outline.md](outline.md), and what was decided in [decisions.md](decisions.md).

**On hold** until the YAML layer and the facade ([its plan](../cli-project-rules/yaml-writes.md), [#1834](https://github.com/a-h-i/autark8s/issues/1834)) are complete, the last pull request included. Then the code is read again, this page corrected and reviewed, and the maintainer approves it before iteration 1 gets its scenarios.

## Goals

- A cluster with a bucket gets snapshots on a schedule, and someone is told when they stop.
- A snapshot opens and restores the same way however it was taken.
- A damaged snapshot is found when it is opened, before a restore depends on it.
- A person takes one with one command, before risky work.

## Architecture

- **The facade owns the settings.** `etcd.backups` is a part of `Cluster`, read and checked through `cli/internal/model`. There is no reader and no YAML code of our own.
- **One new package owns a snapshot file:** its name, compression, age and checksum. `take` and `decrypt` are thin commands over it.
- **`take`** runs `talosctl` through the hosts' API proxy, or on a node that is named, into a temporary file only its owner can read. It then compares the SHA-256, compresses, encrypts and renames.
- **`cluster sync`** derives the job's files from `etcd.backups`, through `Resolve`, as it does the other generated files.
- **The schedule** is `talos-backup` in a namespace of its own. It needs `kubernetesTalosAPIAccess` in the control planes' machine config, only while a schedule is set.

## The iterations

Each is one pull request. Iterations 1 to 3 update their own runbooks and release notes.

1. **Take and decrypt a local file.**
   - **Shown by:** a restore on the dev platform from a file that `take` made.
   - **Brings** the project's `.gitignore` line, and the snapshot procedure's new steps.
   - **Watch:** `talosctl` can leave a bad file at the final path and exit non-zero ([findings](findings.md#talosctl-etcd-snapshot)).
2. **The bucket.** `etcd.backups` holds the recipients, the bucket and its credential, and `take` uploads there.
   - **Shown by:** a restore from a downloaded object.
3. **The schedule and its alert.**
   - **Shown by:** scheduled snapshots arrive, one is restored, and the alert fires when the job is broken.
   - **Watch:** [the spike](#a-spike-before-iteration-3) comes first.
4. **Walk the runbooks as an adopter.**
   - **Shown by:** someone who built none of it takes, finds, decrypts and restores a snapshot on the dev platform from the published pages alone, for each runbook that uses one.
   - **The walk** checks that the pages agree with each other, and notes every step that is copied by hand, looked up elsewhere or easy to get wrong.
   - **The commands are then reworked or added to** where the walk shows a need. Candidates: listing the bucket's snapshots, `decrypt` fetching the latest one, and a wrapper over `talosctl bootstrap --recover-from`.
   - **Before v0.3 is tagged,** while names and flags can still change without breaking an adopter. A large rework is a pull request of its own.

## A spike before iteration 3

**Can the job's pod reach the Talos API?** The nodes' firewall opens port 50000 to the node network and the way-out address, and not to pods (the rule `apid` in `tofu/modules/talos-config/patches/controlplane.yaml.tftpl`), so it may need a new rule. Every pod that the network policies let through could then try the port, still behind mutual TLS.

## Settled when the hold ends

- **The shape of `etcd.backups`:** adopters' files keep these names, so the maintainer chooses from two or three options.
- **Where the bucket's credential lives:** one SOPS file that Flux and the CLI both read.
- **How the CLI uploads:** a Go S3 library, or `rclone` as a tool each project pins.
- **How the CLI compresses:** a Go zstd library is proposed, since a project does not pin `zstd` today.
- **A scheduled snapshot that is damaged:** `talos-backup` checks only the size. Either `decrypt` finding it is enough, or the check goes upstream.
