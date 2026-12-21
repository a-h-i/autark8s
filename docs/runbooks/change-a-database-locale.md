# Changing a running database's locale

- **The goal:** an app's database on a running CloudNativePG `Cluster` sorts and compares text in the locale the app needs, with its data unchanged.
- **Triggered by:** a `Cluster` created before its `initdb` set `localeCollate` and `localeCType`, so its database is on CloudNativePG's default, `C`.

**Unverified:** no step here has been run against a cluster. The website leaves this page out until they have been.

## Why it takes a copy

- PostgreSQL fixes a database's collation and ctype when it creates the database. `ALTER DATABASE` can't change them.
- Changing `initdb` on a running `Cluster` does nothing: it acts only when the `Cluster` is created ([cloudnative-pg.md](../../design/research/cloudnative-pg.md)).
- Never edit `pg_database.datcollate` by hand. Every text index stays sorted the old way, and is corrupt.

So: create a second database in the new locale, copy the data into it, and swap the names. The `Cluster`, its volume, its WAL archive and the `<cluster>-app` Secret all stay. The Secret names the database by its name, so after the swap it points at the copy.

## Values

| Value       | Is                                          | Example       |
| ----------- | ------------------------------------------- | ------------- |
| `<db>`      | The app's database                          | `app`         |
| `<owner>`   | The role that owns it                       | `app`         |
| `<locale>`  | The locale the app needs                    | `en_US.UTF-8` |
| `<ns>`      | The app's namespace                         | `my-app`      |
| `<cluster>` | The CloudNativePG `Cluster`                 | `db-postgres` |
| `<ks>`      | The Flux Kustomization that applies the app | `apps`        |

Every command runs with the cluster's kubeconfig (`eval "$(autark8s cluster kubeconfig <cluster name>)"`).

The SQL runs as `postgres` in the primary's pod:

```sh
pod=$(kubectl -n <ns> get pod -l cnpg.io/cluster=<cluster>,cnpg.io/instanceRole=primary -o name)
pg() { kubectl -n <ns> exec -i "$pod" -c postgres -- "$@"; }
```

## Steps

1. **Check that there's room.** The copy needs as much space again on the instance's volume.

   ```sh
   pg psql -c "SELECT pg_size_pretty(pg_database_size('<db>'))"
   pg df -h /var/lib/postgresql/data
   ```

   - Expected: the free space is well above the database's size.

2. **Note what the dump won't carry.** `pg_dump` without `--create` leaves out the database's own grants and settings.

   ```sh
   pg psql -c '\l <db>'
   pg psql -c "SELECT setconfig FROM pg_db_role_setting WHERE setdatabase = (SELECT oid FROM pg_database WHERE datname = '<db>')"
   ```

   - The first shows the access privileges, the second the settings made with `ALTER DATABASE … SET`.
   - A role's settings, made with `ALTER ROLE … SET`, belong to the role and stay.

3. **Stop everything that writes:**

   ```sh
   flux suspend kustomization <ks>
   kubectl -n <ns> get deploy,sts -o custom-columns=KIND:.kind,NAME:.metadata.name,REPLICAS:.spec.replicas > replicas.txt
   kubectl -n <ns> scale deploy --all --replicas=0
   kubectl -n <ns> scale sts <each StatefulSet that uses the database> --replicas=0
   ```

   - Leave running what doesn't touch the database, such as a message broker. CloudNativePG's pods aren't a Deployment or a StatefulSet, so the scale leaves them alone.
   - Expected: no app connections in

     ```sh
     pg psql -c "SELECT usename, application_name, client_addr FROM pg_stat_activity WHERE datname = '<db>'"
     ```

4. **Record the row counts** of every table in every schema:

   ```sh
   query="SELECT table_schema, table_name,
          (xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM %I.%I', table_schema, table_name), false, true, '')))[1]::text::bigint
     FROM information_schema.tables
    WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema')
    ORDER BY 1, 2"
   pg psql -d <db> -AtF, -c "$query" > old-counts.txt
   ```

5. **Create the new database.** It must come from `template0`: `template1` is in the old locale, and PostgreSQL refuses a new locale when copying it.

   ```sh
   pg psql -c "CREATE DATABASE <db>_new OWNER <owner> TEMPLATE template0 ENCODING 'UTF8' LC_COLLATE '<locale>' LC_CTYPE '<locale>'"
   ```

6. **Copy the data.** The pipe runs inside the pod, so nothing crosses the network.

   ```sh
   pg sh -c 'pg_dump -Fc -d <db> | pg_restore -d <db>_new'
   ```

   - The restore rebuilds every index under the new collation.
   - Read every error. An extension that already exists is harmless. Anything else stops here: drop `<db>_new` and find out why.
   - Apply the grants and settings of step 2 to `<db>_new`.

7. **Compare the copy:**

   ```sh
   pg psql -d <db>_new -AtF, -c "$query" > new-counts.txt
   diff old-counts.txt new-counts.txt
   ```

   - Expected: no output. A difference stops here, before anything is renamed.

8. **Swap the names.** A rename needs no connections to either database.

   ```sh
   pg psql -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname IN ('<db>', '<db>_new') AND pid <> pg_backend_pid()"
   pg psql -c "ALTER DATABASE <db> RENAME TO <db>_old"
   pg psql -c "ALTER DATABASE <db>_new RENAME TO <db>"
   pg psql -c "SELECT datname, datcollate, datctype FROM pg_database WHERE datname LIKE '<db>%'"
   ```

   - Expected: `<db>` shows `<locale>` twice, and `<db>_old` the old locale.

9. **Bring the app back:**

   ```sh
   flux resume kustomization <ks>
   ```

   - Flux restores the replicas the manifests set. Check them against `replicas.txt`, and scale up any that a manifest doesn't set.
   - Expected: the app's pods are Ready, a user signs in, and a list sorted by name puts names with accented letters among the other letters, not after `z`.

10. **Back up the new database.** The archive kept every WAL file throughout, so a restore to a moment before the swap still works. A base backup now makes the next restore start from the new database.

    ```sh
    kubectl create -f - <<EOF
    apiVersion: postgresql.cnpg.io/v1
    kind: Backup
    metadata:
      generateName: <cluster>-locale-
      namespace: <ns>
    spec:
      cluster:
        name: <cluster>
      method: plugin
      pluginConfiguration:
        name: barman-cloud.cloudnative-pg.io
    EOF
    kubectl -n <ns> get backup
    ```

    - Expected: the new backup is `completed`.

11. **After a few days with no problems,** drop the old database:

    ```sh
    pg psql -c "DROP DATABASE <db>_old"
    ```

## What stays

- **`postgres` and `template1` keep the old locale.** The app doesn't use them. A database created later without `TEMPLATE template0` gets the old locale. Making the `Cluster` again fixes both, through its `initdb`.
- **Ordering changes on purpose.** Anything that sorts text, such as a list or an export ordered by name, may come back in a new order.

## If a step fails

- **Before step 8:** nothing has changed for the app. Drop `<db>_new`, resume `<ks>`, and the app runs on the old database.
- **After step 8:** swap the names back (`<db>` to `<db>_new`, then `<db>_old` to `<db>`), with the app stopped as in step 3. Writes made since step 9 are only in the copy.
