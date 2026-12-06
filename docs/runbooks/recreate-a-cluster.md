# Recreating a cluster

- **The goal:** a cluster that existed runs again from nothing, with its data back.
- **Triggered by:** a cluster lost beyond repair, a rebuild on other hosts, or a rebuild to change something that can't change in place.

**Missing:** no steps are recorded for this goal. A runbook is written from a real run ([runbook-writing-guide.md](../contributing/runbook-writing-guide.md)).

What is known:

- A cluster's first build is [create-a-cluster.md](create-a-cluster.md); its keys, secrets, state bucket and DNS zone already exist the second time.
- Not covered: what is kept and what is made again (Talos secrets, state, buckets, volumes), restoring the data, and the order when other clusters depend on it, as every cluster depends on the one that receives their telemetry.
