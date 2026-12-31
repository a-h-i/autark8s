# An app's data

An app keeps its data on a volume, and a volume lives on the disks of one host. Nothing copies it to another host. So decide how the data survives when you add the app, not when a host is lost.

## What a loss takes

| You lose                | What goes with it                                                   | What keeps the data                                      |
| ----------------------- | ------------------------------------------------------------------- | -------------------------------------------------------- |
| One drive of a mirror   | Nothing                                                             | The other drive                                          |
| A host                  | Every volume on it                                                  | The app's own copies on other hosts, or a backup         |
| etcd, with no snapshot  | The Secrets made in the cluster, and each volume's link to its data | Git, for what you declare there, and a backup of the app |
| Every host of a cluster | Everything in the cluster                                           | Only a backup outside the cluster                        |

An [etcd snapshot](etcd-and-quorum.md) brings the cluster's state back, not what is on the volumes.

## Which kind of app is it?

Protect the data in the app first. An app knows what its data means, and copies only what matters.

- **It replicates itself,** such as Postgres or a message broker with replicated queues. Run its copies on different hosts, so that a lost host takes one copy, and back it up to an object store. [Postgres](../capabilities/postgres.md) shows both.
- **It can keep its files in an object store.** Choose that where the app offers it: a lost host then takes no files.
- **It keeps one copy on one volume,** like many wikis and small tools. A lost host takes the data with it. Export it to an object store on a schedule, with the app's own export or dump, or accept that you can lose it. autark8s ships no backup for volumes, and they have no snapshots.

An app can be two of these: a wiki may keep its pages in Postgres and its uploads on a volume. Each part needs its own answer.

## Rules that always hold

- **Replicas aren't a backup.** They copy a deletion as faithfully as a write.
- **Keep the backup outside the cluster,** and away from its hosts. An object store that runs on them is lost with them.
- **etcd is never the only copy of a secret you can't make again,** such as the key an app encrypts its data with. Keep it [encrypted in Git](secrets.md).
- **A backup counts once you have restored it.** Try it before you need it.

## Where to go next

- [Add an app](../runbooks/add-an-app.md).
- [Run Postgres with replicas and backups](../capabilities/postgres.md).
- [Restore a Postgres database](../procedures/restore-postgres.md).
