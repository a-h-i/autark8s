# Design

Status: approved 2026-12-26; iteration 4 agreed 2026-12-28

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 3 are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), and [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

### 4. No tenant's password is made by hand

- **Outcome:** in a project whose ingest is one of its own clusters, nobody makes or copies a password. A cluster that writes and the hosts get theirs from the commands that already set them up, and the ingest accepts it.
- **Holds:**
  - **A cluster's password.** `autark8s cluster sync` of a cluster that sends to the ingest makes `controllers/alloy/alloy-ingest.sops.yaml` when it is missing or holds no password: the username is the cluster's name, the password is random. A password that is there is kept.
  - **The hosts' password.** Each command that names the missing `alloy_ingest_password` today makes it instead.
  - **The ingest's side.** The tenant's line in the ingest cluster's `apps/lgtm/ingest-htpasswd.sops.yaml` is brought in line with the writer's password. Every other line is left as it is.
  - **Either order works.** A writer set up before the ingest cluster has LGTM still gets its password, and the command says the ingest learns it later. Adding LGTM to the ingest cluster, or syncing it, brings in the line of every tenant that has a password.
  - **An ingest outside the project** takes no generated password: the password is issued there, and is put in by hand as today.
  - **Replaces:** the refusal of `host install` and `host configure` for a missing password where the ingest is the project's own, and the password steps of the tenant runbook.
- **Shown by:** on the dev platform's whole-cluster stage, a second cluster and a host send telemetry that arrives, with no password typed or copied.
- **Watch:**
  - A sync of one cluster writes a file in another cluster's folder, encrypted to other recipients; only an admin's key reads both.
  - A run that only shows changes writes no secret.
  - A credential file with empty values counts as a credential today, and nothing ties its username to the cluster's name.
  - `hosts` is the hosts' tenant and no cluster may take the name.
  - Rotation is not part of this.
- **Release:** v0.3.

### 5. The ingest knows a new tenant

Designed when it is reached: the tenant's Alertmanager route and its place in Grafana follow from the project, as its password does.

- **Release:** v0.3.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
