# Recreating a cluster

- **The goal:** a cluster that existed runs again from nothing, with its data back.
- **Triggered by:** a cluster lost beyond repair, a rebuild on other hosts, or a rebuild to change something that can't change in place.

**Missing:** no steps are recorded for this goal. A runbook is written from a real run ([runbook-writing-guide.md](../contributing/runbook-writing-guide.md)).

What is known:

- A cluster's first build is [create-a-cluster.md](create-a-cluster.md); its keys, secrets, state bucket and DNS zone already exist the second time.
- **Without an etcd snapshot,** the control plane is made again and Flux applies the project's manifests again, by [recover-every-control-plane-without-a-snapshot.md](recover-every-control-plane-without-a-snapshot.md). What existed only in etcd is lost:
  - each volume's binding, the PersistentVolume and its claim: the data stays on the workers' disks with nothing pointing at it, and each stateful app is restored from its own backup;
  - Secrets made in the cluster, such as issued certificates.
- **With a snapshot,** [a control plane has failed](../troubleshooting/control-plane-failed.md) says which case applies.
- **Without the cluster's Talos secrets,** `talos/<cluster>/secrets.sops.yaml`, or every age key that decrypts it, the cluster cannot be restored ([secrets.md](../../design/secrets.md#6-what-cant-be-recovered)). The machine config is rendered from the project each time.
- Not covered: what is kept and what is made again (Talos secrets, state, buckets, volumes), restoring the data, and the order when other clusters depend on it, as every cluster depends on the one that receives their telemetry.
