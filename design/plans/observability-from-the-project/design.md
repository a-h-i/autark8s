# Design

Status: approved 2026-12-26

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iteration 1, a cluster's Alloy, is built and described in [the observability design](../../observability/observability.md#what-decides-a-clusters-alloy). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- Changing a cluster's signals is one command. A hand edit does the same.
- A new writer needs nothing made by hand.

## Architecture

```text
autark8s.yaml: observability.ingest ────> the host inventory ─> the host's Alloy role runs, or is skipped
```

- **`alloy_ingest_url_unencrypted` stays** the hosts' own override, in their `group_vars`.
- **`autark8s cluster signal add <cluster> <signal>`, `remove` and `list`** write the list in the cluster's topology file and derive that cluster's files. `infra:alloy:traces` then names the command.
- **`observability unset`** says until iteration 3 that the hosts go on sending, and asks for nothing.
- **A project whose hosts have not moved** states no ingest and has the key `alloy_ingest_password` in `ansible/inventory/group_vars/hosts.sops.yaml`: `host install`, `host configure` and `host update` refuse, from iteration 3, and name both `autark8s update` and what to do by hand. sops leaves key names in clear, so no secret is read. `host unlock` and `host reboot` never refuse.

## Iterations

### 2. A cluster's signals by command

- **Outcome:** a person changes what a cluster sends without editing a file.
- **Holds:** `cluster signal add`, `remove` and `list`.
- **Shown by:** `cluster signal remove <cluster> audit` on a fixture, and the cluster's build without that signal.
- **Watch:** removing the last signal takes Alloy away, and with it what the cluster's own additions need.

### 3. A host's Alloy follows the same fact

- **Outcome:** a project with no ingest sets up a host without a monitoring password. Closes #1040.
- **Holds:** the role and its install skipped without an ingest; the host-side refusal; `host add` no longer naming the password for such a project; the quickstart without its password step.
- **Shown by:** `host configure` of a fresh host on the dev platform with no ingest stated, and again after one is stated.
- **Watch:** a host set up before keeps its Alloy when the project drops its ingest: taking it off is out of scope, and the page says so. The role also gives the `alloy` group the audit log, which nothing else needs.

### 4. A new writer needs nothing made by hand

Designed when it is reached: `cluster sync` makes a writer's credential when the ingest is the project's own, and the ingest learns its hash, its Alertmanager route and its place in Grafana.

## Calls made without the maintainer

1. **The signal commands are an iteration of their own,** after the first, to keep the first reviewable. Until then the list is edited by hand.
2. **With no ingest, no Alloy runs on a host,** as on a cluster.
3. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.

## Left to the builder

- The words of each refusal.
- The release each iteration lands in: a step is registered under the release that is open when it merges.
