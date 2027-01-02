# Taking etcd snapshots on a schedule

Gives a cluster a job that takes an etcd snapshot, encrypts it and uploads it to an S3-compatible bucket, so that a recent one is off your hosts without anybody remembering. What a snapshot is for: [taking an etcd snapshot](take-an-etcd-snapshot.md).

- **Needs:**
  - a running cluster with a worker that has no taint: the job runs only there;
  - a bucket outside the cluster's own hosts, at an `https` endpoint that takes path-style addresses (`<endpoint>/<bucket>`), and a key that may write to it and not delete. Whoever takes over the cluster has that key;
  - a way of your own to list and read the bucket, such as the provider's console: a restore starts there.
- **Leaves:** snapshots named `etcd/<cluster>-<time>.snap.zst.age` in the bucket, with the time in UTC, and the alert `EtcdSnapshotMissing`.

**The alert reaches someone only if** the cluster sends its metrics to an ingest that has alerts set up ([Observability](../capabilities/observability.md)). Without that, nobody is told when the snapshots stop: look in the bucket yourself.

## Turning it on

Run every command from the project's root.

1. **Decide how long snapshots are kept,** with a lifecycle rule on the bucket. The job deletes nothing.

   - The rule goes by age and also deletes the last snapshot, when no new ones come. Keep them for several times the schedule's interval, and longer than it could take you to notice that they stopped.

2. **State the schedule and the bucket** in `topology/clusters/<cluster>.yaml`:

   ```yaml
   etcd:
     backups:
       schedule: "17 2 * * *"
       s3:
         bucket: production-etcd-snapshots
         endpoint: https://s3.region-1.example.com
         region: region-1
   ```

   - `schedule` has the five fields of cron, in UTC. This one is every night at 02:17.
   - Clusters can share a bucket: each snapshot's name starts with its cluster's. Give each cluster a bucket of its own where one must not reach another's snapshots.
   - If a patch of yours opens the Talos API to pods too, with a `KubeTalosAPIAccessConfig`, Talos merges the two, and every namespace listed gets every role listed: another namespace could take etcd snapshots, and the job gets your roles. With the older field `machine.features.kubernetesTalosAPIAccess`, Talos refuses the config: change your patch to the document first.

3. **Make the credential's file,** then put the bucket's key in it:

   ```sh
   autark8s secret new --k8s-secret etcd-backup/etcd-backup-s3 \
     kubernetes/<cluster>/etcd-backup/etcd-backup-s3.sops.yaml access-key-id secret-access-key
   sops edit kubernetes/<cluster>/etcd-backup/etcd-backup-s3.sops.yaml
   ```

4. **Sync the cluster:**

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: it says that it adds the job, and whose age keys open a snapshot. Under `Machines` it only says `change the config of` the control planes.
   - Answer yes. No node restarts.

5. **Commit and push** what it wrote, with the topology file and the credential's file. Flux then starts the job's part, `etcd-backup`:

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl -n flux-system get kustomization etcd-backup
   ```

   - Expected: `READY` is `True` a few minutes after the push.

6. **Take the first snapshot now,** as in the next section. Download it from the bucket, keep its name, and check it:

   ```sh
   autark8s cluster snapshot verify <cluster> <file>
   ```

   - Expected: the snapshot is whole, and a Secret in it opens with the cluster's key.
   - Neither the job nor the alert shows that a snapshot can be restored, so check one again now and then.

## Before risky work

Run the scheduled job by hand for a snapshot off your hosts, such as before you upgrade a control plane. `<name>` is a name of your own:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl -n etcd-backup create job --from=cronjob/etcd-backup <name> &&
  kubectl -n etcd-backup wait --for=condition=Complete job/<name> --timeout=10m
```

- Expected: `condition met`. `already exists` means that the name was used before, and no snapshot was taken: choose another.
- **If it times out, the snapshot is not confirmed:** the job may run for up to an hour. Don't start the work you wanted it for. `kubectl -n etcd-backup logs job/<name>` says what it does, or, when it has no log, look at [its events](#when-the-snapshots-stop).

## Who can open one

Every admin with an age key in `autark8s.yaml` can. For other keys, list them under `etcd.backups.recipients`: then only those open a snapshot.

- **After you add or remove an admin, sync each cluster that has a schedule, and push.** Until then the job encrypts to the old keys, and `autark8s check` says so. A snapshot already taken still opens with the keys it was taken for.
- **All the keys are of one kind,** classic (`age1...`) or post-quantum (`age1pq1...`). Sync refuses a mix, and names who has which.
- **A restore needs more than the snapshot:** also `talos/<cluster>/secrets.sops.yaml` from the project, and an age key that opens both. Keep a copy of both away from the bucket.

## When the snapshots stop

`EtcdSnapshotMissing` fires when, for two hours, the last run that was due has not succeeded, or none was started, or the cluster's metrics don't arrive, or the CronJob is suspended. Look at the last runs and what they printed:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl -n etcd-backup get cronjob,jobs,pods
kubectl -n etcd-backup logs -l app.kubernetes.io/name=etcd-backup --tail=20
```

- **For a job without a pod or a log,** [run it by hand](#before-risky-work), and while it waits, read the events in a second shell. The job's also show a pod that was refused:

  ```sh
  eval "$(autark8s cluster kubeconfig <cluster>)"
  kubectl -n etcd-backup describe job <name>
  kubectl -n etcd-backup describe pods -l job-name=<name>
  ```

- **When `SUSPEND` is `True`,** no snapshots are taken. Flux normally sets it back to `False`, so check that the Kustomization `etcd-backup` is applied.
- **When the last runs succeeded and none is overdue,** the snapshots are fine and the cluster's metrics don't arrive: see [Observability](../capabilities/observability.md).

After the fix, run the job by hand. If the last scheduled run had failed, one that succeeds by hand ends the alert. If none had been started, the alert ends once the schedule runs again.

## Turning it off

1. **Take `etcd.backups` out of the topology file,** then sync, commit and push:

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: it says that it removes the job and its access to the Talos API.

2. **Delete what you no longer want:** the snapshots in the bucket and the credential's file stay until you do.

What is left on the cluster:

- **A credential the job already had** can take a snapshot for up to six hours more.
- **The CRD `serviceaccounts.talos.dev` and the Service `talos`** in the namespace `default` stay. Talos made them, and they give no access.
