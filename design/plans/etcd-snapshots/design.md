# Design

Status: approved 2026-12-31

What is wanted and why is in [outline.md](outline.md), and what was decided in [decisions.md](decisions.md).

**Iterations 1 and 2 are built, and 3 can start.** The facade ([its plan](../cli-project-rules/yaml-writes.md), [#1834](https://github.com/a-h-i/autark8s/issues/1834)) that they rest on is merged. 3 shares only the file format and the snapshot procedure with 1, and its proof uses `verify`.

## Goals

- A cluster with a bucket gets snapshots on a schedule, and someone is told when they stop.
- A snapshot opens and restores the same way however it was taken.
- A damaged snapshot, or another cluster's, is refused before etcd sees it.
- After a restore, what kept running (kubelets, Cilium, controllers) follows the cluster again without a restart by hand.
- A person takes one with one command, before risky work.

## Architecture

- **The facade owns the settings.** `etcd.backups` is a part of `Cluster`, read and checked through `cli/internal/model`. There is no reader and no YAML code of our own.
- **`take`, `decrypt`, `verify` and `restore` are built:** [how a snapshot is checked](../../control-plane-recovery.md#a-snapshot-is-checked-before-anything-is-wiped), and [how a restore ends](../../control-plane-recovery.md#a-restore-says-how-it-ended).
- **`cluster sync`** derives the job's files from `etcd.backups`, through `Resolve`, as it does the other generated files.
- **The schedule** is `talos-backup` in a namespace of its own. The module renders a `KubeTalosAPIAccessConfig` on the control planes, with the role `os:etcd:backup` and that namespace, only while a schedule is set.

## The iterations

Each is one pull request. Iterations 2 and 3 update their own runbooks and release notes.

1. **Take, decrypt and verify a local file:** built (#2091).
2. **Restore a local file:** built (#2163). The pages keep the restarts of the kubelet and Cilium until the maintainer has judged its live runs.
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
- **The credential** is a SOPS file of the project, `kubernetes/<cluster>/etcd-backup/etcd-backup-s3.sops.yaml`, with the keys `access-key-id` and `secret-access-key` as OpenBao's has. Without it sync says which file to make and writes nothing.
- **The object** is `etcd/<cluster>-<time>.snap.zst.age`, so clusters can share a bucket.
- **The way to the store** follows from the endpoint: its host, also with the bucket in front, and its port. The job trusts the project's own roots, as OpenBao's does.
- **The recipients** are read when sync runs. After `admin add` or `admin remove`, the job goes on with the old ones until the next sync, and `autark8s check` says so.
- **One kind of age key.** `talos-backup` refuses a mix of classic and post-quantum recipients ([findings](findings.md#age-with-both-kinds-of-key)), so sync refuses it first, and names the admins of each kind and the two ways on: `recipients`, or new keys.
- **`schedule`** has the five fields of cron, in UTC.
- **The job** runs on a worker without a taint, and sync refuses a cluster that has none. It has a deadline, since `talos-backup` has no time limit and a run that hangs would hold up every later one. The manifest states that it is not suspended, so Flux undoes a suspension.
- **The alert** holds for any schedule. It fires when one of these has been true for two hours: the last scheduled run is newer than the last success, or there was never a success; the next run is overdue; or the metrics of the CronJob are gone. Counting two hours from the last scheduled run would never fire for a job that fails every hour. It reaches someone only where the cluster sends metrics to an ingest with alerts, which the page says.
- **After it is turned off,** a credential that Talos already gave the job stays valid for up to six hours, and Talos leaves the CRD and the Service `talos` in place. The page says so.

## How the job reaches the Talos API

Run on the dev platform on 2026-12-30 ([findings](findings.md#the-job-on-the-platform)). It needs no new firewall rule:

- **The Talos document** `KubeTalosAPIAccessConfig`, which applies without a reboot.
- **An egress policy** in the job's namespace, to Cilium's entity `kube-apiserver` on port 50000, and one to the object store.
- **A worker to run on.** The job tolerates no control-plane taint: from there the firewall drops its connection.

## Calls made without the maintainer

1. **`schedule` has no default,** so that a file says what runs.
2. **A damaged scheduled snapshot is found by `verify`,** not by the job: `talos-backup` checks only the size.
3. **A refusal of mixed keys,** not a fork or a wrapper of `talos-backup`.
