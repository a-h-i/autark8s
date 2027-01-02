# Scheduled etcd snapshots

How a cluster takes etcd snapshots on a schedule, and why it is built this way. How to turn it on is in [the procedure](../docs/procedures/schedule-etcd-snapshots.md), and what `talos-backup` does in [its research page](research/talos-backup.md).

A cluster has a schedule while `etcd.backups` is in its topology file, and nothing of one otherwise.

## The parts

| Part                                                                                       | Made by                                             |
| ------------------------------------------------------------------------------------------ | --------------------------------------------------- |
| `KubeTalosAPIAccessConfig` on the control planes: the role `os:etcd:backup`, one namespace | `tofu/modules/talos-config`, from the topology file |
| `kubernetes/<cluster>/etcd-backup.yaml`, a Flux Kustomization, and the folder beside it    | `cluster sync`                                      |
| The namespace, the CronJob of `talos-backup`, its Talos ServiceAccount, the alert          | the platform's `kubernetes/etcd-backup/`            |
| The credential, `etcd-backup-s3.sops.yaml`                                                 | the operator                                        |

## The rules

| Rule                                                                         | Enforced by                                                                                 |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| The job takes a snapshot of etcd and does nothing else on the Talos API      | Talos: the role `os:etcd:backup`                                                            |
| No other namespace gets a credential for the Talos API                       | Talos: `allowedKubernetesNamespaces`, while no patch of the project lists another           |
| The job reaches the Talos API and the object store, and nothing else outside | Its Cilium policies, under default deny                                                     |
| A schedule without its credential is not written                             | `cluster sync`, which names the file to make                                                |
| The recipients are all classic or all post-quantum keys                      | `autark8s check` and `cluster sync`: `talos-backup` can't encrypt to both                   |
| A project's secret is in this folder only for this job                       | The check `sops-placement`, which allows the folder `etcd-backup` of a cluster and no other |

## Choices

- **A Flux Kustomization of its own, after the controllers.** Talos makes the ServiceAccount's CRD only once its document is applied, and the alert's CRD comes from the controllers. With either missing in a shared layer, Flux would stop that layer and all that wait for it. Here only the snapshots wait.
- **OpenTofu reads the topology file itself.** Sync plans before it writes files, so a generated Talos patch would be one sync late.
- **The setting is in the cluster's topology file, with its store.** The store once in `autark8s.yaml` would split one setting over two files. A component like OpenBao's would leave the Talos document to be kept in step by hand.
- **The job runs on a worker.** The nodes' firewall drops a connection to the Talos API from a pod on a control plane, so sync refuses a cluster without a worker that is free of taints.
- **A patch of the project that opens the Talos API too is merged, not refused.** Every namespace then gets every role, and the procedure says so; a refusal would keep a project from having both the schedule and a tool of its own on that API.
- **The recipients are fixed when sync runs.** The job can't read `autark8s.yaml`, so a change of admins needs a sync, and `autark8s check` fails until then.
- **The job has a deadline of an hour.** `talos-backup` has no time limit, and a run that hangs would hold up every later one.
- **A run tries seven times, over about ten minutes.** One that came due while the cluster was down starts right after a restore, before pods reach the cluster's DNS: with three tries it gave up within a minute. The next snapshot would then come only with the schedule's next run, or by hand. `JobFailed` reports such a run. If that run fails and no later run succeeds within two hours (as on a nightly schedule), `EtcdSnapshotMissing` fires too, since the catch-up run's schedule time is newer than the restored job's last success.
- **The manifest states that the job is not suspended,** so Flux undoes a suspension.
- **No default schedule,** so that a file says what runs.
- **The bucket decides how long a snapshot is kept.** The job's key then needs no right to delete.
- **A damaged snapshot is not found by the job.** `talos-backup` checks only its size. [`autark8s cluster snapshot verify`](control-plane-recovery.md#a-snapshot-is-checked-before-anything-is-wiped) finds it, and opens the job's files as it does those of `take`.
- **Only the schedule uploads.** It is what takes away the need to remember, and the CLI then needs neither an S3 client nor the bucket's key. For a snapshot off the hosts before risky work, the same job is run by hand.
- **Mixed keys are refused,** rather than a fork or a wrapper of `talos-backup` kept.

## The alert

`EtcdSnapshotMissing` holds for any schedule, because it compares the job's own times. It fires when one of these has been true for two hours:

- the last scheduled run is newer than the last success, or there never was one;
- the next run is overdue;
- the CronJob's metrics are gone, or it is suspended.

**A success in the last three minutes holds it back.** For a job that runs every minute, the next run is under way or due each time the rule looks, so without this the alert would fire for a healthy one. Three minutes is a scrape, one that failed and the time between two looks. A job that fails has no such success, so the alert comes at most that much later.

**Rejected:** counting the two hours from the last scheduled run. For a job that fails every hour that time is always recent, so the alert would never fire.

## After it is turned off

Talos issues the job's credential for six hours at a time and doesn't revoke it, and it leaves the CRD and the Service `talos` it made. The namespace, the job and the Talos document are gone.
