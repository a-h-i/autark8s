# Restoring a Postgres database to an earlier moment

Brings a database back to a moment before its data went wrong, in a new cluster beside the old one. The commands are Forgejo's: `db-postgres` is restored as `db-postgres-r1`.

**Run once:** a dropped table, on a single-node kind cluster, one small instance and an S3 server beside it; Forgejo checked through its API. Not run: a project read from Git, a real object store, a large database, several instances, a lost old cluster, another app, an image rollback, a browser sign-in or an OpenBao/`PushSecret` setup (as in `examples/reference`).

- **Needs:**
  - the time to go back to, in UTC, such as `2026-01-31T14:04:00Z`;
  - the old database running, and its store holding its backups;
  - the app's folder of your project, and the cluster's kubeconfig (`eval "$(autark8s cluster kubeconfig <cluster>)"`).
- **Leaves:** the app on the restored database, and the old one until step 7.
- **You lose:** what was written to the database after that time. The repositories on Forgejo's volume are not rolled back.
- **Access you took away after that time comes back:** in Forgejo, revoked tokens, removed SSH and deploy keys, blocked accounts and withdrawn permissions. Note what you took away since then: you do it again in step 6.

**If a step shows something else, stop there** and change nothing more. The app can stay stopped, and until step 7 the old cluster, its volume and its backups are all still there.

**The old database is gone?** This page isn't for that: create a new cluster from the backups with [CloudNativePG's recovery guide](https://cloudnative-pg.io/documentation/current/recovery/) and [the Barman Cloud plugin's](https://cloudnative-pg.io/plugin-barman-cloud/docs/usage/#restoring-a-cluster). Give it another `serverName` or another bucket for its own backups than the one it restores from.

Change the cluster by commit: Flux puts back what you change by hand. After each push:

```sh
flux reconcile source git flux-system
```

Expected: `fetched revision`, with your commit. Flux applies it after that, so the next check may show the old state: run it again. Still old after 5 minutes: `flux get kustomizations` shows which layer isn't `True`, and why.

## 1. Check that a backup is older than the time

```sh
kubectl -n forgejo get backups.postgresql.cnpg.io -o custom-columns=CLUSTER:.spec.cluster.name,PHASE:.status.phase,STOPPED:.status.stoppedAt
```

Expected: a `db-postgres` backup that is `completed` and stopped before your time. With none, this database can't go back that far.

## 2. Stop the app

Suspend Forgejo's Helm release, or Flux puts its pod back. In `apps/forgejo/kustomization.yaml`, add this item to `patches`, then commit and push:

```yaml
patches:
  - target: { kind: HelmRelease, name: forgejo }
    patch: |
      - { op: add, path: /spec/suspend, value: true }
```

```sh
kubectl -n forgejo get helmrelease forgejo -o jsonpath='{.spec.suspend}'
```

Expected: `true`. Then:

```sh
kubectl -n forgejo scale deployment forgejo --replicas=0
```

Expected: `deployment.apps/forgejo scaled`. Then:

```sh
kubectl -n forgejo get deployment forgejo
```

Expected: `0/0`.

## 3. Archive the last changes

```sh
primary=$(kubectl -n forgejo get clusters.postgresql.cnpg.io db-postgres -o jsonpath='{.status.currentPrimary}')
kubectl -n forgejo exec "$primary" -c postgres -- psql -Atc "select pg_walfile_name(pg_switch_wal())"
```

Expected: a segment's name. Then:

```sh
kubectl -n forgejo exec "$primary" -c postgres -- psql -Atc "select last_archived_wal from pg_stat_archiver"
```

Expected, within a minute: that name, or a later one; run it again until then. If it stays earlier, the database isn't reaching its store: `kubectl -n forgejo logs "$primary" -c plugin-barman-cloud` says why.

## 4. Create the restored cluster

In `apps/forgejo/db-postgres/`, copy `cluster.yaml` to `cluster-r1.yaml`. In the copy, change `metadata.name`, replace the whole of `spec.bootstrap` and add `spec.externalClusters`. Keep the rest, `plugins` included:

```yaml
metadata:
  name: db-postgres-r1
  namespace: forgejo
spec:
  bootstrap:
    recovery:
      source: before
      # Without these two, the operator writes the Secret for a user and a database named app.
      database: forgejo
      owner: forgejo
      recoveryTarget:
        targetTime: "2026-01-31T14:04:00Z"
  externalClusters:
    - name: before
      plugin:
        name: barman-cloud.cloudnative-pg.io
        parameters:
          barmanObjectName: db-postgres
          serverName: db-postgres
```

Copy the backup schedule and network policies, and let the app in:

```sh
cd kubernetes/<cluster>/apps/forgejo/db-postgres
sed 's/db-postgres/db-postgres-r1/g' scheduledbackup.yaml > scheduledbackup-r1.yaml
sed 's/db-postgres/db-postgres-r1/g' networkpolicy.yaml > networkpolicy-r1.yaml
cat >> networkpolicy-r1.yaml <<'EOF'
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: forgejo-to-db-postgres-r1
  namespace: forgejo
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: forgejo
      app.kubernetes.io/instance: forgejo
  policyTypes:
    - Egress
  egress:
    - to:
        - podSelector:
            matchLabels:
              cnpg.io/cluster: db-postgres-r1
      ports:
        - protocol: TCP
          port: 5432
EOF
```

In `kustomization.yaml` there, add `cluster-r1.yaml`, `scheduledbackup-r1.yaml` and `networkpolicy-r1.yaml` to `resources`. Commit and push.

```sh
kubectl -n forgejo get clusters.postgresql.cnpg.io,pods
```

Expected: `db-postgres-r1` reaches `Cluster in healthy state`, in about a minute for a small database.

- **It stays at `Waiting for the instances to become active`:** its pod can't reach the store. Check that `networkpolicy-r1.yaml` is listed.
- **`Cluster is unrecoverable`:** `kubectl -n forgejo logs db-postgres-r1-1 --all-containers | grep -i error` says why.
  - `WAL file 0000… does not exist`: step 3's segment was not archived yet. The pod retries. The same message about a `.history` file is normal.
  - `Expected empty archive`: the store already holds a `db-postgres-r1`, from an earlier try. Use `-r2` in every name of this page.

## 5. Check the data

```sh
kubectl -n forgejo exec -it db-postgres-r1-1 -c postgres -- psql -d forgejo
```

Look for what was lost. A wrong time: remove the three files from `resources`, commit and push, and repeat step 4 with `-r2`.

```sh
kubectl -n forgejo get backups.postgresql.cnpg.io
```

Expected: a `db-postgres-r1` backup, `completed`. Wait for it.

## 6. Point the app at it

First remove what did the damage: a migration that runs as the app starts would run again.

- **If your app mirrors `examples/reference`** (where `apps/forgejo/kustomization.yaml` already points `additionalConfigFromEnvs[0]` at `forgejo-db`), keep that existing `forgejo-db` reference, replace step 2's suspend patch with just the `HOST` operation from the patch below, and update the `PushSecret`'s `selector.secret.name` in `database-credentials.yaml` to `db-postgres-r1-app`. Flux applies the changed `PushSecret` and it pushes at once; only the `ExternalSecret` waits up to `10m` (`refreshInterval: 10m`) before reading the new password, and Forgejo can't sign in to the database until then. To sync it now: `kubectl -n forgejo annotate externalsecret forgejo-db force-sync=$(date +%s) --overwrite`.
- **Otherwise,** in `apps/forgejo/kustomization.yaml`, replace step 2's patch with this one:

```yaml
patches:
  - target: { kind: HelmRelease, name: forgejo }
    patch: |
      - { op: add, path: /spec/values/gitea/config/database/HOST, value: db-postgres-r1-rw:5432 }
      - { op: replace, path: /spec/values/gitea/additionalConfigFromEnvs/0/valueFrom/secretKeyRef/name, value: db-postgres-r1-app }
```

Then commit and push.

```sh
kubectl -n forgejo get deployment forgejo
```

Expected, within a few minutes (up to 10 minutes with `examples/reference` unless the `ExternalSecret` is force-synced): `1/1`. The new patch leaves out `suspend`, so the release runs again. Sign in, and first take away again the access on your list. Then look for what was lost. A pod stuck in `Init`: `kubectl -n forgejo logs deployment/forgejo -c configure-gitea` names the database error.

**Keep this patch:** the platform's Forgejo names `db-postgres`. A later restore copies the `-r1` files as `-r2` and sets the source's `serverName` to `db-postgres-r1`; `barmanObjectName` stays `db-postgres`. Their network policies already hold the app's egress: append nothing.

## 7. Later, remove the old database

Once you trust the restored database. This deletes the old database's volume.

In `apps/forgejo/db-postgres/kustomization.yaml`, remove `cluster.yaml`, `scheduledbackup.yaml` and `networkpolicy.yaml` from `resources`, delete those files, commit and push. Keep `objectstore.yaml` and the credential: the restored cluster uses them.

```sh
kubectl -n forgejo get clusters.postgresql.cnpg.io,pvc
```

Expected: only `db-postgres-r1` and its volume, beside the app's own.

The bucket's `db-postgres/` folder stays, and is the only way back to a time before this restore. Delete it yourself once you no longer need that.
