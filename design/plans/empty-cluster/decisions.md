# Decisions

Each was made by this plan on 2026-12-30, and stands once the maintainer approves the design. What the maintainer decided before it is in [the outline](outline.md).

## What empty is

### Only `node_pools: {}` means no VMs

- **Decided:** a cluster has no VMs only when its file states `node_pools` as an empty mapping. Sync and the OpenTofu module both hold this, each for itself. A missing or misspelt `node_pools`, or a pool without readable nodes, is refused as today.
- **Why:** neither reads the file through the schema, and both see no VMs in a file with a typo. That typo would destroy the cluster.
- **Rejected:** "no VM found", which is what both compute now.

### `hosts` and `node_pools` stay required

- **Decided:** the schema drops only `minItems` of `hosts` and `minProperties` of `node_pools`. Neither key may be omitted.
- **Why:** a missing key is more often a slip than a wish, and the inventory's type assertions stay safe without a change.
- **Rejected:** optional keys: a second way to write the same thing, and one that a deleted line produces.

### A node pool still has at least one node

- **Decided:** `nodes` keeps its minimum.
- **Why:** nothing here needs an empty pool, and `host remove` already drops a pool with its last VM. One spelling of empty is enough.
- **Rejected:** dropping it with the other two, for the sake of "no minimums in the schema". It costs a second spelling of an empty cluster that each reader must know. Reopen when someone wants to keep an empty pool's labels and taints.

## Validation

### No tiers

- **Decided:** the schema says what is well formed. A command that needs a control plane says so itself, as `FirstControlPlane` does now.
- **Why:** the commands' needs are eight sets that don't form a ladder: a file can satisfy `check` and not `cluster sync`, and the other way round. After the two minimums go, no command needs a new rule.
- **Rejected:** named tiers, such as "loadable" and "runnable": a new notion in every command, for one case.

### `check` passes an empty cluster, and says so

- **Decided:** one line that names the cluster and that it has no VMs. It is not a failure.
- **Why:** the maintainer asked for a warning, and it is the one place that reminds someone who stopped halfway.

## Teardown

### Teardown is `cluster sync`, not a new command

- **Decided:** the file states the cluster with no VMs, and sync brings the world in line, as for every other change.
- **Rejected:** `cluster tofu <cluster> -- destroy` as the documented way: it lists no volumes and leaves the DNS records.

### Sync deletes DNS records, and no zone

- **Decided:** for an empty cluster sync deletes the records its markers name, in the zones that exist. It skips a missing zone, and makes no zone, delegation or grant. The generated DNS files stay as they are, and go with the cluster's folder.
- **Why:** [zones belong to the project](../../dns.md), and sync never deletes one.
