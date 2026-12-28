# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 and 2, a cluster's Alloy and its signals by command, are built and described in [the observability design](../../observability/observability.md#what-decides-a-clusters-alloy). This page holds what is still to be built.

Iteration 2 lands on `main` and is backported to v0.2.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Architecture

```text
autark8s.yaml: observability.ingest ────> the host inventory ─> the host's Alloy is configured and runs, or is installed and stopped
```

- **The inventory is the only source of a host's ingest address,** derived from `observability.ingest`. The hosts' own override, `alloy_ingest_url_unencrypted` in their `group_vars`, is removed in v0.3, in one step: the role reads no value a project's files can set, and the release note says so as a breaking change.
- **The address `https://observability.<dns.infra.zone>` for a project that states no ingest goes too:** such a project's hosts get no address and run no Alloy.
- **With no ingest, a host has Alloy installed and not running:** the package is installed and `host update` keeps it at the release's version, and its service is neither enabled nor started. No password is needed and no Alloy configuration of ours is written.
- **Alloy's package restarts its service on an upgrade,** which would start one that is off (`RESTART_ON_UPGRADE` in `/etc/sysconfig/alloy`; seen by the specification agent in a container). The host turns that off, and `host update` itself restarts an Alloy that runs.
- **Nothing refuses a project for its hosts' password.** v0.2.4's update states an ingest for every project, so a project with a password and no ingest dropped it on purpose. The password is then unused.
- **No update step.**
- **Only `host configure` turns a host's Alloy on or off.** It stops and disables a running one once the project states no ingest. `host update` restarts an Alloy that runs when its version changed, and starts none.

## Iterations

### 3. A host's Alloy follows the same fact

- **Outcome:** a project with no ingest sets up a host without a monitoring password, and its hosts send nothing. Closes #1040.
- **Holds:** Alloy installed and its service off without an ingest; the hosts' address override and the fallback address removed; `host add` no longer naming the password for such a project; the quickstart without its password step.
- **Shown by:** `host configure` of a fresh host on the dev platform with no ingest stated, and again after one is stated.
- **Watch:** a host that sends today, in a project that drops its ingest. The role also gives the `alloy` group the audit log, which nothing else needs.
- **Release:** v0.3.

### 4. A new writer needs nothing made by hand

Designed when it is reached: `cluster sync` makes a writer's credential when the ingest is the project's own, and the ingest learns its hash, its Alertmanager route and its place in Grafana.

- **Release:** v0.3.

## Calls made without the maintainer

1. **With no ingest, no Alloy runs on a host,** as on a cluster.
2. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.

## Left to the builder

- The words of each refusal.
