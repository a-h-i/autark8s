# Design

Status: draft, 2026-12-31. The general plan was approved 2026-12-30; the restore command and the new order wait for the maintainer's yes to this page.

What is wanted and why is in [outline.md](outline.md), and what was decided in [decisions.md](decisions.md).

**Iterations 1 and 2 can start.** They use only what the facade ([its plan](../cli-project-rules/yaml-writes.md), [#1834](https://github.com/a-h-i/autark8s/issues/1834)) has already: `Settings`, `Cluster` and the credentials of `cli/internal/access`. **3 to 5 are on hold** until #1834 is complete. Then the code is read again and this page corrected before iteration 3 gets its scenarios.

## Goals

- A cluster with a bucket gets snapshots on a schedule, and someone is told when they stop.
- A snapshot opens and restores the same way however it was taken.
- A damaged snapshot, or another cluster's, is refused before etcd sees it.
- After a restore, what kept running (kubelets, Cilium, controllers) follows the cluster again without a restart by hand.
- A person takes one with one command, before risky work.

## Architecture

- **The facade owns the settings.** `etcd.backups` is a part of `Cluster`, read and checked through `cli/internal/model`. There is no reader and no YAML code of our own.
- **One new package owns a snapshot file:** its name, compression, age, checksum, whose it is, and its revision. `take`, `decrypt` and `restore` are thin commands over it. It knows nothing of Talos.
- **It uses etcd's own Go library,** `go.etcd.io/etcd/etcdutl/v3`, at the version Talos restores with. There is no code of ours that writes etcd's format, but for the SHA-256 at the end.
- **`take`** runs `talosctl` through the hosts' API proxy, or on a node that is named, into a temporary file only its owner can read. It then compares the SHA-256, compresses, encrypts and renames.
- **`restore`** is below.
- **`cluster sync`** derives the job's files from `etcd.backups`, through `Resolve`, as it does the other generated files.
- **The schedule** is `talos-backup` in a namespace of its own. The module renders a `KubeTalosAPIAccessConfig` on the control planes, with the role `os:etcd:backup` and that namespace, only while a schedule is set.

## What `restore` does

`autark8s cluster snapshot restore <cluster> <file>` starts etcd from a snapshot on a control plane whose etcd waits. The runbooks bring the control plane to that point: `restore` wipes nothing and makes no VM.

1. **Opens the file,** encrypted or not, and compares its SHA-256. An empty or missing path is an error here, before any node is asked.
2. **Checks whose it is.** The Kubernetes CA in the snapshot has to be the one in `talos/<cluster>/secrets.sops.yaml`. If not, it refuses, and says which cluster the snapshot is from, by the name and ID in Cilium's config map.
3. **Checks the node.** etcd has to wait for a bootstrap there, and run on no other control plane that answers. One that does not answer is named in the question of step 4.
4. **Shows** the cluster, the node, the snapshot's age and revision, and asks, as `cluster bootstrap` does.
5. **Raises the revision** in a temporary copy, to the current time in milliseconds, marks it compacted, and puts a new SHA-256 at its end. The file given is never changed.
6. **Recovers** with `talosctl bootstrap --recover-from`, without `--recover-skip-hash-check`.
7. **Waits for what etcd says,** not for the exit code: `talosctl` exits 0 for a file that etcd refuses. It ends with etcd running, or with the error in `etcdmembershipstatus` and that the node still waits.

**Why the time, and not a fixed step:** each restore has to end above every revision the cluster ever reached, also when an older snapshot is restored after a newer one. The time does that with nothing to remember, as long as the cluster writes fewer than 1,000 revisions a second on average. If the snapshot's own revision is not below it, `restore` refuses, since a clock is wrong.

## The iterations

Each is one pull request. Iterations 1 to 4 update their own runbooks and release notes.

1. **Take and decrypt a local file.**
   - **Shown by:** a restore on the dev platform from a file that `take` made.
   - **Brings** the project's `.gitignore` line, and the snapshot procedure's new steps.
   - **Watch:** `talosctl` can leave a bad file at the final path and exit non-zero ([findings](findings.md#talosctl-etcd-snapshot)). `decrypt` keeps the cluster and the time in the name of the file it writes, so that a snapshot still says whose it is, and never changes the snapshot.
2. **Restore a local file.**
   - **Shown by:** on the dev platform, a cluster that wrote thousands of revisions after its snapshot is restored twice from the same file. After each, with nothing restarted, a new pod starts on the worker, and Flux and cert-manager work again.
   - **Also shown:** a damaged file and another cluster's are refused, and a good one is restored after.
   - **Replaces** the recovery command in the three pages that restore, and, once the maintainer approves it on what this iteration's runs show, their restarts of the kubelet and Cilium. The check that a new pod starts stays.
   - **Watch:** a revision this high has not run on a cluster yet: the live runs stayed at 2,000,000,000, which still fits in 32 bits ([findings](findings.md#raising-the-revision)). Several control planes have not run either: the others join the raised one.
3. **The bucket.** `etcd.backups` holds the recipients, the bucket and its credential, and `take` uploads there.
   - **Shown by:** a restore from a downloaded object.
4. **The schedule and its alert.**
   - **Shown by:** scheduled snapshots arrive, one is restored, and the alert fires when the job is broken.
   - **Watch:** the job [stays off the control planes](#how-the-job-reaches-the-talos-api).
5. **Walk the runbooks as an adopter.**
   - **Shown by:** someone who built none of it takes, finds, decrypts and restores a snapshot on the dev platform from the published pages alone, for each runbook that uses one.
   - **The walk** checks that the pages agree with each other, and notes every step that is copied by hand, looked up elsewhere or easy to get wrong.
   - **The commands are then reworked or added to** where the walk shows a need. Candidates: listing the bucket's snapshots, and `decrypt` or `restore` fetching the latest one.
   - **What no run has shown yet** about a restore, to be covered on the way where it is cheap: more than one worker; a TopoLVM volume that is bound again; a recovery on another host while the old one lives.
   - **Before v0.3 is tagged,** while names and flags can still change without breaking an adopter. A large rework is a pull request of its own.

## How the job reaches the Talos API

Run on the dev platform on 2026-12-30 ([findings](findings.md#the-job-on-the-platform)). It needs no new firewall rule:

- **The Talos document** `KubeTalosAPIAccessConfig`, which applies without a reboot.
- **An egress policy** in the job's namespace, to Cilium's entity `kube-apiserver` on port 50000, and one to the object store.
- **A worker to run on.** The job tolerates no control-plane taint: from there the firewall drops its connection.

## Settled when the hold ends

- **The shape of `etcd.backups`:** adopters' files keep these names, so the maintainer chooses from two or three options.
- **Where the bucket's credential lives:** one SOPS file that Flux and the CLI both read.
- **How the CLI uploads:** a Go S3 library, or `rclone` as a tool each project pins.
- **A scheduled snapshot that is damaged:** `talos-backup` checks only the size. Either `decrypt` finding it is enough, or the check goes upstream.

## Calls made without the maintainer

1. **The CA decides whose a snapshot is,** and Cilium's name and ID only say it in words. Two projects can share a name and an ID, and a cluster that was made again keeps both but has new keys, with which the snapshot's Secrets can't be read.
2. **`restore` takes the encrypted file too,** so a restore needs no `decrypt` first.
3. **etcd's library, not `etcdutl` as a tool each project pins.** The tool could raise the revision, but not say whose the snapshot is. It adds 4.3 MB to a CLI of 22.7 MB, and 37 modules to keep up to date.
4. **A Go zstd library,** which comes with it: a project does not pin `zstd`.

## Left to the builder

The new package's name and interface, the flags beside `<cluster>` and `<file>`, the wording, and how the CA is read from the snapshot.
