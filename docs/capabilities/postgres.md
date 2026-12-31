# Postgres

Run production-grade Postgres clusters beside your apps: replicated, highly available, self-healing and continuously backed up. You declare a cluster in an app's folder, and an operator runs it the way a database administrator would: it fails over, replaces lost instances, rolls out updates, and restores to a point in time.

**Built from:**

- [CloudNativePG](https://cloudnative-pg.io), a Kubernetes operator for [Postgres](https://www.postgresql.org). It runs each Postgres cluster you declare, in the app's own namespace: a primary and its replicas, kept in step by Postgres's own streaming replication.
- The [Barman Cloud plugin](https://github.com/cloudnative-pg/plugin-barman-cloud). It archives each database's write-ahead log to an object store and takes base backups, so a database can be restored to any moment its backups cover.

**What you get:**

- **High availability:** when the primary fails, the operator promotes the most up-to-date replica and points the app's Service at it, with no person involved.
- **Self-healing:** a lost instance is recreated and caught up from the primary.
- **Recovery objectives you choose:** asynchronous replication loses at most the last moments of writes on a failover; synchronous replication loses none, at some cost to write speed. Backups add point-in-time recovery from the object store.
- **Rolling updates:** a new minor version rolls through the replicas first and reaches the primary last, so the cluster keeps serving while it moves.
- **Credentials and certificates managed for you:** the app's user and password in a Secret, and TLS between the instances.

**Use it when** an app needs Postgres, and you'd rather keep its data in your own clusters than in a cloud provider's.

**Skip it when:**

- you'd rather keep databases off your own nodes altogether, and a managed Postgres service suits you better;
- the app needs a database other than Postgres.

**You need:**

- an S3-compatible object store, with a bucket for each database's backups (step 3);
- a data disk on the worker nodes, with room for each instance: `data_disks` in [the topology](../project/topology.md), and, for failover to protect against a lost server, worker nodes on as many hosts as there are instances (step 2).

## Caution: one instance per server

Replicas protect a database only when they run on different servers. A cluster's nodes are VMs, and several can run on one host: spread across nodes alone, a primary and its replicas can still share one server, and lose it together, disks included.

autark8s labels every node with its host's name, in `topology.kubernetes.io/zone`. The example in step 2 uses that label to place at most one instance on each host, not each node. A cluster with fewer hosts than instances leaves the extra instances waiting, unscheduled, until another host joins.

## How it works

- **One operator per cluster,** in `cnpg-system`, with the Barman Cloud plugin beside it. It watches every namespace.
- **One Postgres cluster per app,** declared in the app's folder as a `Cluster`: how many instances, how they replicate, their size and storage class. Each instance has its own volume, on its own host when the cluster says so (step 2), so a server or a disk lost takes one instance, not the data. The operator writes the app's credentials to the Secret `<name>-app`, with the keys `username`, `password` and `uri` among them.
- **Network policy:** every pod is in default deny ([network-policies.md](../../design/networking/network-policies.md)). What every database needs from the operator and the API server comes with the operator. The app writes who may reach its database, that its instances reach each other, and the database's egress to its object store.
- **Metrics and alerts:** a PodMonitor watches every database, and the alerts cover a database with no primary, an instance not ready, a replica not streaming, connections near `max_connections`, failing WAL archiving, a backup that is too old or never taken, replication lag and transaction ID wraparound. They reach you when the cluster sends to [Observability](observability.md).

## 1. Add the operator to the cluster

```sh
autark8s cluster component add <cluster> infra:cloudnative-pg
```

It lists the operator in the cluster's `controllers` and its monitoring in `configs`. cert-manager, which the plugin needs, is on every cluster that `autark8s cluster add` made. The volumes need nodes with `data_disks`, each disk more than 10 GiB larger than the volumes on it: [that much stays free](../project/topology.md#node_poolspoolnodesname). With less, the database's pod stays `Pending`.

## 2. Declare an app's database

In the app's folder, `kubernetes/<cluster>/apps/<app>/`, beside the app. For the Forgejo app autark8s ships, `autark8s cluster component add <cluster> app:forgejo` writes a complete one into `kubernetes/<cluster>/apps/forgejo/db-postgres/`, yours to size and upgrade: the reference project's is [`production/apps/forgejo/db-postgres/`](../../examples/reference/kubernetes/production/apps/forgejo/db-postgres/).

```yaml
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: db-postgres
  namespace: my-app
spec:
  instances: 3
  imageName: ghcr.io/cloudnative-pg/postgresql:19.0-standard-trixie
  bootstrap:
    initdb:
      database: my-app
      owner: my-app
      localeCollate: en_US.UTF-8
      localeCType: en_US.UTF-8
  storage:
    size: 10Gi
    storageClass: any-disk
  # At most one instance on each host: autark8s sets the zone label to the host's name.
  affinity:
    enablePodAntiAffinity: true
    podAntiAffinityType: required
    topologyKey: topology.kubernetes.io/zone
  resources:
    requests:
      cpu: 100m
      memory: 512Mi
    limits:
      memory: 512Mi
  plugins:
    - name: barman-cloud.cloudnative-pg.io
      isWALArchiver: true
      parameters:
        barmanObjectName: db-postgres
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: db-postgres-ingress
  namespace: my-app
spec:
  podSelector:
    matchLabels:
      cnpg.io/cluster: db-postgres
  policyTypes:
    - Ingress
  ingress:
    - from:
        - podSelector:
            matchLabels:
              app.kubernetes.io/name: my-app
      ports:
        - protocol: TCP
          port: 5432
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: db-postgres-between-instances
  namespace: my-app
spec:
  podSelector:
    matchLabels:
      cnpg.io/cluster: db-postgres
  policyTypes:
    - Ingress
    - Egress
  ingress:
    - from:
        - podSelector:
            matchLabels:
              cnpg.io/cluster: db-postgres
      ports:
        - protocol: TCP
          port: 5432
        - protocol: TCP
          port: 8000
  egress:
    - to:
        - podSelector:
            matchLabels:
              cnpg.io/cluster: db-postgres
      ports:
        - protocol: TCP
          port: 5432
        - protocol: TCP
          port: 8000
```

- **`instances`:** 3 is a primary and two replicas: either replica can take over. Running fewer than three is not recommended for production.
- **`db-postgres-between-instances`** lets a replica copy from the primary, on 5432, and the instances check each other, on 8000. Without it, a second instance never starts. No other database gets in.
- **`affinity`:** `required` keeps two instances off one host; `preferred` lets them share one when no other host has room, trading the protection for scheduling ([CloudNativePG's scheduling guide](https://cloudnative-pg.io/documentation/current/scheduling/)).
- **`localeCollate` and `localeCType`** set how the database sorts and compares text. Choose them now: a database keeps the locale it was created with. Without them it is `C`, which sorts accented letters after `z`.
- **Synchronous replication,** for no lost writes on a failover, is `spec.postgresql.synchronous` ([CloudNativePG's replication guide](https://cloudnative-pg.io/documentation/current/replication/)).
- **`storageClass`:** `any-disk` takes the node's best data disk. [Storage classes](../../design/storage/storage-classes.md) lists the others.
- **The app** connects to the Service `db-postgres-rw` on port 5432, with the credentials from the Secret `db-postgres-app`.

## 3. Back it up

Create a bucket for the database. Then, in the app's folder:

```yaml
apiVersion: barmancloud.cnpg.io/v1
kind: ObjectStore
metadata:
  name: db-postgres
  namespace: my-app
spec:
  retentionPolicy: "30d"
  configuration:
    destinationPath: s3://my-app-db/
    endpointURL: https://s3.region-1.example.com
    s3Credentials:
      accessKeyId:
        name: db-postgres-backup
        key: access-key-id
      secretAccessKey:
        name: db-postgres-backup
        key: secret-access-key
      region:
        name: db-postgres-backup
        key: region
    wal:
      compression: lz4
    data:
      compression: gzip
---
apiVersion: postgresql.cnpg.io/v1
kind: ScheduledBackup
metadata:
  name: db-postgres
  namespace: my-app
spec:
  # Six fields: the first is seconds. Every night at 02:00 UTC.
  schedule: "0 0 2 * * *"
  immediate: true
  backupOwnerReference: self
  cluster:
    name: db-postgres
  method: plugin
  pluginConfiguration:
    name: barman-cloud.cloudnative-pg.io
---
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: db-postgres-egress-to-object-storage
  namespace: my-app
spec:
  endpointSelector:
    matchLabels:
      cnpg.io/cluster: db-postgres
  egress:
    - toFQDNs:
        - matchName: s3.region-1.example.com
        - matchPattern: "*.s3.region-1.example.com"
      toPorts:
        - ports:
            - port: "443"
              protocol: TCP
```

Write the store's credentials:

```sh
autark8s secret new --k8s-secret my-app/db-postgres-backup kubernetes/<cluster>/apps/my-app/db-postgres-backup.sops.yaml access-key-id secret-access-key region
```

Fill in the three values with the `sops edit` command it prints, and list the new files in the app's `kustomization.yaml`.

- **The store's host** is in two places, `endpointURL` and the egress policy: change both together.
- **A store whose certificate your own CA signed:** name the CA in `trust.roots`, and give the store the label `autark8s.org/trust-roots: "true"`, which sets its `endpointCA` to the trusted roots' bundle ([Trusted roots](trusted-roots.md#your-own-apps)). The label only patches an `ObjectStore` in the cluster's `apps` or `controllers` layer; a store in a separate Flux Kustomization must set `endpointCA` itself. An already-running database needs a rolling restart so the plugin mounts the Secret ([How it works](trusted-roots.md#how-it-works)).
- **`retentionPolicy`** is how far back a restore can reach.
- **Restoring** creates a new `Cluster` from the backups, beside the old one: [Restoring a Postgres database](../procedures/restore-postgres.md), with [CloudNativePG's recovery guide](https://cloudnative-pg.io/documentation/current/recovery/) for other targets.

## 4. Push and check

Commit and push. Once the cluster's `apps` layer is Ready:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl -n my-app get clusters.postgresql.cnpg.io,objectstores.barmancloud.cnpg.io,backups.postgresql.cnpg.io
```

The `Cluster` says `Cluster in healthy state`, and a first backup is `completed`.
