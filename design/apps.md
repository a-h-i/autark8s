# How we ship apps

Where the line runs between what autark8s ships for an app and what the project holds. Read it before adding an app, or one that keeps data.

## What autark8s ships

- **The infrastructure:** the operators and their plugins, CloudNativePG and Barman Cloud now. MariaDB or Valkey come the same way.
- **The app's chart and its wiring,** in the artifact: the namespace, the `HelmRelease` and its source, the certificate, the listeners and routes, and the app's own network policies.

A release bumps these, and a cluster takes them with the artifact.

## What the project holds

**An instance belongs to the project:** its version, size, configuration and backups.

- `autark8s cluster component add` writes it into the app's folder in the project, from a starter, at the version its CLI carries. Forgejo's database is `kubernetes/<cluster>/apps/forgejo/db-postgres/`: the `Cluster`, its `ObjectStore` and `ScheduledBackup`, its network policies and the bucket's credential.
- **The platform's part is opted into,** by a label in the project's file: an `ObjectStore` labelled `autark8s.org/trust-roots: "true"` takes the [trusted roots](trusted-roots.md).
- **`autark8s update` never changes it.** The same goes for an app's version.
- **A newer chart that no longer suits the version of an app a project runs** is the project's to settle. The release notes say what the chart needs.

These are choices: a database upgrade is a decision about data, with its own time and its own risk, and a release of the platform is not the place to make it.

## For a new app

- **Ship the chart, generate the instance.** Nothing that holds the project's data goes in the artifact: the `apps` layer prunes, so an instance the artifact stops shipping is deleted.
- **The names are the contract.** The chart connects by the instance's names (Forgejo: the Service `db-postgres-rw` and the Secret `db-postgres-app`), and its policies by the instance's labels. The starter says which to keep.
- **The starter's version is pinned,** and Renovate moves it. A PostgreSQL major waits until someone asks for it.
