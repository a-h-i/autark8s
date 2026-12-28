# The observability ingest

One cluster, the observability cluster, receives the metrics, logs and traces of every cluster and every host. The ingest is its address. [Observability](../capabilities/observability.md) builds the cluster; [design/observability/observability.md](../../design/observability/observability.md#5-authentication-of-writers) says how writers are authenticated.

## Where it is

The project states it once, for every host and cluster, as `observability.ingest` in `autark8s.yaml`: a cluster of its own, whose address is `https://<cluster>.<dns.infra.zone>` unless a `url` gives another, or an address outside the project ([Project settings](../project/settings.md#observabilityingest)). Hosts and clusters can be set up before the cluster behind it exists.

What each cluster runs follows from it, and `autark8s cluster sync` writes it:

| The cluster                        | What it runs                                         |
| ---------------------------------- | ---------------------------------------------------- |
| is the ingest                      | Alloy, which writes to the stores beside it          |
| is another, and has its credential | Alloy, which writes to the ingest                    |
| is another, without its credential | no Alloy, and `cluster sync` names the file it lacks |
| is in a project with no ingest     | no Alloy                                             |
| lists no `telemetry.signals`       | no Alloy, and `cluster sync` says so                 |

What each host runs follows from it too, at the host's next `autark8s host configure`:

| The project                         | What a host runs                                              |
| ----------------------------------- | ------------------------------------------------------------- |
| states an ingest, with the password | Alloy, which writes to the ingest                             |
| states an ingest, with no password  | what it ran before: `host configure` stops and names the file |
| states no ingest                    | no Alloy: it is installed, and its service is off             |

## Tenants and passwords

- **A tenant is one writer's share of the stack,** with its own alerts. Each cluster is a tenant named after it; all hosts share the tenant `hosts`.
- **A writer has a user and a password.** The user is its tenant. A cluster's pair is a Secret in its own folder, `alloy-ingest`. The hosts' password is `alloy_ingest_password`.
- **The ingest keeps only hashes,** in the Secret `ingest-htpasswd` of the observability cluster. It checks a request's password, then takes the tenant from the user, so a writer can write only to its own.

## When the hosts need their password

The observability cluster is built on hosts, so the first host is set up before it exists. While the project states no ingest, a host needs no password.

Once you state the ingest, make the hosts' password, `alloy_ingest_password` in `ansible/inventory/group_vars/hosts.sops.yaml`, and configure the hosts. The cluster behind the ingest need not exist yet: Alloy keeps trying. When you build it, put the password's hash in `ingest-htpasswd` under the user `hosts`.

## Where to go next

- [Observability](../capabilities/observability.md#6-what-sends-to-the-ingest): the commands for clusters and hosts.
- [Adding an observability tenant](../runbooks/add-an-observability-tenant.md): a cluster that comes later.
