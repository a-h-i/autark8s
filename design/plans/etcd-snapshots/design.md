# Design

Status: approved 2026-12-31

What is wanted and why is in [outline.md](outline.md), and what was decided in [decisions.md](decisions.md).

**Iterations 1 to 3 can start.** The facade ([its plan](../cli-project-rules/yaml-writes.md), [#1834](https://github.com/a-h-i/autark8s/issues/1834)) that they rest on is merged. 3 is built beside 1: they share only the file format and the snapshot procedure, and 3 is shown last, since its proof uses `verify`.

## Goals

- A cluster with a bucket gets snapshots on a schedule, and someone is told when they stop.
- A snapshot opens and restores the same way however it was taken.
- A damaged snapshot, or another cluster's, is refused before etcd sees it.
- After a restore, what kept running (kubelets, Cilium, controllers) follows the cluster again without a restart by hand.
- A person takes one with one command, before risky work.

## Architecture

- **The facade owns the settings.** `etcd.backups` is a part of `Cluster`, read and checked through `cli/internal/model`. There is no reader and no YAML code of our own.
- **One new package owns a snapshot file:** its name, compression, age, checksum, whose it is, and its revision. `take`, `decrypt`, `verify` and `restore` are thin commands over it. It knows nothing of Talos.
- **It uses etcd's own Go library,** `go.etcd.io/etcd/etcdutl/v3`, of the same minor version as Talos restores with. There is no code of ours that writes etcd's format, but for the SHA-256 at the end.
- **`take`** runs `talosctl` through the hosts' API proxy, or on a node that is named, into a temporary file only its owner can read. Through the proxy the member has to name a leader, since one without can hold old state; on a named node it says so and goes on. It has a time limit, and prints which node the snapshot is from. It then compares the SHA-256, compresses, encrypts and renames.
- **`verify` and `restore`** are below.
- **`cluster sync`** derives the job's files from `etcd.backups`, through `Resolve`, as it does the other generated files.
- **The schedule** is `talos-backup` in a namespace of its own. The module renders a `KubeTalosAPIAccessConfig` on the control planes, with the role `os:etcd:backup` and that namespace, only while a schedule is set.

## What `verify` does

`autark8s cluster snapshot verify <cluster> <file>` asks no node, and changes nothing. The runbooks run it before the step that can't be undone: the wipe of etcd's data, or new VMs. `restore` does the same checks again.

1. **Opens the file,** encrypted or not, and compares its SHA-256. A copy of etcd's own database file has none, and is named as such.
2. **Checks whose it is:** a Secret in the snapshot has to open with the encryption key in `talos/<cluster>/secrets.sops.yaml`. Without that key a restore is worth nothing, and a rotated CA does not matter. If none opens, or there is none, it refuses, and says the cluster's name and ID that Cilium's config map gives.
3. **Shows** the cluster, the revision and when it was taken: from the file's name if `take` or the schedule gave it, otherwise `unknown`.

## What `restore` does

`autark8s cluster snapshot restore <cluster> <file>` starts etcd from a snapshot on a control plane whose etcd waits. The runbooks bring the control plane to that point: `restore` wipes nothing and makes no VM.

1. **Verifies the file,** as above.
2. **Finds the node:** the one control plane that waits, or the first by name if all do. `--node` names another.
3. **Checks every control plane.** The node has to wait for a bootstrap, with its machine stage `running`. Any other has to wait too, or be named with `--gone`, which the runbooks allow only after their checks on the hosts. An etcd that runs without a leader, or keeps crashing, counts as one with data, and so does a control plane that does not answer: `restore` refuses.
4. **Shows** the cluster, the node, the snapshot and what is lost, and asks. Then it does step 3 again.
5. **Raises the revision** in a temporary copy, to the node's time in milliseconds, marks it compacted, and puts a new SHA-256 at its end. The copy is on disk, in a folder only its owner can read, and is removed on a signal too. The file given is never changed.
6. **Recovers** with `talosctl bootstrap --recover-from`, without `--recover-skip-hash-check`, and submits it once.
7. **Reads the outcome from etcd,** not from the exit code: `talosctl` exits 0 for a file that etcd refuses. It ends in one of four ways, each with its own message:
   - **not submitted:** nothing changed;
   - **etcd runs;**
   - **etcd refused the file:** the error, and that the node waits again;
   - **unknown,** when the connection is lost: don't recover or wipe again, and which commands only look.

**Why the time, and not a fixed step:** each restore has to end above every revision the cluster ever reached, also when an older snapshot is restored after a newer one. The time does that with nothing to remember, as long as the cluster writes fewer than 1,000 revisions a second on average. It is the node's time, which Talos has synchronized before it takes a bootstrap, not that of the operator's machine. If it is not above the snapshot's revision, `restore` refuses.

**Talos 1.15 or newer.** On 1.14 `restore` refuses, and the pages keep their steps by hand: that version has no `etcdmembershipstatus`, and a refused file leaves data that has to be wiped.

## The iterations

Each is one pull request. Iterations 1 to 3 update their own runbooks and release notes.

1. **Take, decrypt and verify a local file.**
   - **Shown by:** a restore on the dev platform from a file that `take` made; a file cut short and another cluster's snapshot are refused before the wipe.
   - **Brings** the snapshot procedure's new steps, `verify` and `decrypt` in the five pages that look for `etcd.snapshot`, and the `.gitignore` line, which existing projects get from a step of `autark8s update`.
   - **Watch:** `talosctl` can leave a bad file at the final path and exit non-zero ([findings](findings.md#talosctl-etcd-snapshot)). `decrypt` keeps the cluster and the time in the name of the file it writes, so that a snapshot still says whose it is, and never changes the snapshot.
2. **Restore a local file.**
   - **Shown by:** on the dev platform, a cluster that wrote thousands of revisions after its snapshot is restored twice from the same file. After each, with nothing restarted, a new pod starts on the worker, and Flux and cert-manager work again.
   - **Also shown:** Talos refuses a file, and the good one restored after it is not reported with the old error; and the live tests `survivor`, `lost --three` and `lost --three --one-left broken` pass on the new command.
   - **Replaces** the recovery command in the three pages that restore, and, once the maintainer approves it on what this iteration's runs show, their restarts of the kubelet and Cilium. The check that a new pod starts stays.
   - **Watch:** a revision this high has not run on a cluster yet: the live runs stayed at 2,000,000,000, which still fits in 32 bits ([findings](findings.md#raising-the-revision)). Several control planes have not run either: the others join the raised one. `EtcdHealth` can't tell an etcd without a leader from none, so step 3 needs its own reading; the live tests' `e2e_etcd_waits` has it.
3. **The schedule and its alert.** `etcd.backups` holds the schedule, the recipients, the bucket and its credential.
   - **Shown by:** scheduled snapshots arrive, one is downloaded and restored, and the alert fires when the job is broken.
   - **Brings** a step for a snapshot off the hosts before risky work: the scheduled job, run by hand.
   - **Watch:** the job [stays off the control planes](#how-the-job-reaches-the-talos-api).
   - **Tests it brings:** cases for `promtool` on the alert (by the hour, by the week, never succeeded, overdue, no metrics); a live stage `schedule` with a run every few minutes, once with a post-quantum key; and the alert's expression asked in the stage `full`, the only one with a metrics store.
   - **Watch:** a snapshot holds its own Job as still running, so a restore may bring that Job back.
   - **In CI,** [a restore on Talos in containers](iterations/ci-snapshot-containers-scenarios.md) keeps `talos-backup` and our commands together. It lands in parts, from iteration 1 on.
   - **Closed by** [the scenarios across iterations 1 to 3](iterations/across-1-to-3-scenarios.md): a snapshot of `talos-backup` goes through `verify`, `decrypt` and `restore`. They run once all three are merged, and stay as a live test.
4. **Walk the runbooks as an adopter.**
   - **Shown by:** someone who built none of it takes, finds, decrypts and restores a snapshot on the dev platform from the published pages alone, for each runbook that uses one.
   - **The walk** checks that the pages agree with each other, and notes every step that is copied by hand, looked up elsewhere or easy to get wrong.
   - **The commands are then reworked or added to** where the walk shows a need. Candidates: listing the bucket's snapshots, and `decrypt` or `restore` fetching the latest one.
   - **What no run has shown yet** about a restore, to be covered on the way where it is cheap: more than one worker; a TopoLVM volume that is bound again; a recovery on another host while the old one lives.
   - **Before v0.3 is tagged,** while names and flags can still change without breaking an adopter. A large rework is a pull request of its own.

## The schedule

A cluster gets one by stating it in its topology file:

```yaml
etcd:
  backups:
    schedule: "17 2 * * *"
    s3:
      bucket: production-etcd-snapshots
      endpoint: https://s3.region-1.example.com
      region: region-1
    recipients: [age1...] # optional; the project's admins when it is left out
```

- **A Flux Kustomization of its own,** `etcd-backup`, after the controllers. It holds the namespace, the Talos ServiceAccount, the CronJob, its egress and the alert. Talos makes the ServiceAccount's CRD only once the Talos document is applied, and the alert's CRD comes from the controllers: with either missing in a shared layer, Flux would stop that layer and all that wait for it. Here only the backup waits. The checks that build a cluster's layers build this one too.
- **OpenTofu reads `etcd.backups` from the topology file itself,** and renders the Talos document while it is there. A generated Talos patch would be one sync late, since sync plans before it writes.
- **`cluster sync` derives** the Kustomization and the job's settings, and takes them away when the section goes. It refuses a schedule beside a patch of the project's own that opens the Talos API to Kubernetes, since Talos would merge both.
- **The credential** is a SOPS file of the project, `kubernetes/<cluster>/etcd-backup/etcd-backup-s3.sops.yaml`, with the keys `access-key-id` and `secret-access-key` as OpenBao's has. Without it, or without one of the keys, sync says which file to make and writes nothing. The Secret is `etcd-backup-s3`. The check `sops-placement` allows this folder of a cluster too, and no other new one.
- **The object** is `etcd/<cluster>-<time>.snap.zst.age`, so clusters can share a bucket.
- **The way to the store** follows from the endpoint: its host, also with the bucket in front, and its port. The job trusts the project's own roots, as OpenBao's does.
- **The recipients** are read when sync runs. After `admin add` or `admin remove`, the job goes on with the old ones until the next sync, and `autark8s check` says so.
- **One kind of age key.** `talos-backup` refuses a mix of classic and post-quantum recipients ([findings](findings.md#age-with-both-kinds-of-key)), so sync refuses it first, and names the admins of each kind and the two ways on: `recipients`, or new keys.
- **`schedule`** has the five fields of cron, in UTC. A short form such as `@daily`, and a date that never comes, are refused, and so is a recipient that is no age key.
- **The job** runs on a worker without a taint, and sync refuses a cluster that has none. It has a deadline, since `talos-backup` has no time limit and a run that hangs would hold up every later one. The manifest states that it is not suspended, so Flux undoes a suspension.
- **The alert** holds for any schedule. It fires when one of these has been true for two hours: the last scheduled run is newer than the last success, or a run was due and there was never a success; the next run is overdue; or the metrics of the CronJob are gone. Counting two hours from the last scheduled run would never fire for a job that fails every hour. It reaches someone only where the cluster sends metrics to an ingest with alerts, which the page says.
- **After it is turned off,** a credential that Talos already gave the job stays valid for up to six hours, and Talos leaves the CRD and the Service `talos` in place. The page says so.

## How the job reaches the Talos API

Run on the dev platform on 2026-12-30 ([findings](findings.md#the-job-on-the-platform)). It needs no new firewall rule:

- **The Talos document** `KubeTalosAPIAccessConfig`, which applies without a reboot.
- **An egress policy** in the job's namespace, to Cilium's entity `kube-apiserver` on port 50000, and one to the object store.
- **A worker to run on.** The job tolerates no control-plane taint: from there the firewall drops its connection.

## Calls made without the maintainer

1. **`verify` is a command of its own,** not a flag of `restore`: the runbooks need it before the wipe, when `restore` would have to refuse.
2. **The encryption key decides whose a snapshot is.** Cilium's name and ID only say it in words: two projects can share them. The Kubernetes CA was considered, but a cluster whose CA was rotated would be refused its own older snapshots.
3. **A control plane that does not answer stops a restore** unless it is named as gone: it may still run etcd, and a second cluster can't be undone.
4. **No restore on Talos 1.14** through the command.
5. **`verify` and `restore` take the encrypted file too,** so neither needs `decrypt` first.
6. **etcd's library, not `etcdutl` as a tool each project pins.** The tool could raise the revision, but not say whose the snapshot is. It adds 4.3 MB to a CLI of 22.7 MB, and 37 modules to keep up to date.
7. **A Go zstd library:** a project does not pin `zstd`.
8. **`schedule` has no default,** so that a file says what runs.
9. **A damaged scheduled snapshot is found by `verify`,** not by the job: `talos-backup` checks only the size.
10. **A refusal of mixed keys,** not a fork or a wrapper of `talos-backup`.

## Left to the builder

The new package's name and interface, and the wording.
