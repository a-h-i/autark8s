# Design

Status: approved 2026-12-31

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 5, iteration 10 and the fix that made the ingest cluster's tenant its own name are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), [the writers' passwords](../../observability/observability.md#who-makes-a-password), [the ingest's tenants](../../observability/observability.md#the-ingests-tenants), and [retention](../../observability/observability.md#10-retention). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.

## Iterations

The order is 11, then 6 and 12. Iteration 11 would break a project after v0.3, so v0.3 may wait for it. Iterations 6 and 12 only add a command and hold nothing back.

Iterations 7 to 9, the sign-in with tokens, are [not built](../../not-doing.md): writers keep their passwords ([the decision](decisions.md#how-writers-sign-in)).

### 11. LGTM comes with the ingest

Status: approved 2026-12-31

- **Outcome:** stating the ingest brings its stack. Nobody adds `app:lgtm` by hand, and a stated ingest with no stack behind it says what it waits for.
- **Holds:**
  - **A person no longer adds `app:lgtm`.** `cluster component add` names `observability set` for it. The name stays for what needs the stack, as Radar does.
  - **The folder first.** Where the ingest's cluster runs no stack, every command that derives a cluster's files writes the starter folders when they are missing. A cluster that reaches the stack through a folder of its own already runs it, and gets nothing.
  - **The stack is listed once its folder can be built.** Sync lists `lgtm` in the cluster's `apps` and `platform-monitoring` kustomizations when:
    - the cluster has the gateway (`infra:envoy-gateway`), whose kinds the stack uses;
    - every file the folder's kustomization lists is there, and each secret among them is filled;
    - the object store's endpoint and buckets are no longer the starter's examples, in both files that hold them.
  - **The writers' list is made in the same step.** It is one of the files the folder lists. Where it can't be made, for want of a key that opens a writer's password, the stack waits and the command says so.
  - **Until then the commands name what is missing,** one line each with the file or the command. `autark8s check` passes and prints the same lines: a stack that waits leaves nothing for a sync to change.
  - **Listing the stack turns on the rest,** in the same sync: the ingest cluster's own Alloy, the tenants and the periods.
  - **One stack at a time.** While another cluster of the project still lists a stack, sync lists none on the new ingest's cluster and names the line to take out. Sync says so as `observability set` does today.
  - **Nothing removes a stack.** The entry is written into the person's kustomization and stays theirs.
  - **The stack's parts stay plain HelmReleases,** and a person changes sizes and limits with Kustomize patches as today ([the decision](decisions.md#lgtm)).
- **Shown by:** on the `full` stage, the project states its ingest, fills in the buckets and the secrets, and one sync brings the stack up with no `component add`. Before the files are filled, the sync lists nothing and names each missing thing.
- **Watch:**
  - **What files can't show is not waited for:** that the buckets exist, a default StorageClass, a data disk of the right size, a sign-in that works. The stack is listed without them and its pods then wait. The runbook says so.
  - **A person who signs in to Grafana without OpenID Connect** takes that secret out of their kustomization, as today. The rule reads their list, not a fixed one.
  - **A line a person takes out comes back** at the next sync while the ingest still names the cluster. The way to run no stack there is to state another ingest or none.
  - **A project of v0.2 that states an ingest with no stack** gets the starter folder at its first sync after the update, and `check` fails until that sync. Nothing is listed until the folder is filled. The release note says it. A project that already has the stack sees no change.
  - `observability set` asks the files whether the stack runs before it has listed it. The plan has to treat the stack as listed from the start, as `component add` does today.
  - `observability unset` still refuses while a cluster lists the stack.
  - That the gateway's kinds must be there for the cluster's apps to apply is read, not run.
- **Left out:** the dead man's switch stays a file the starter lists. Making it optional is a change of its own.
- **Release:** v0.3.

### 6. Slack by command

- **Outcome:** nobody types a key name into the Slack secret.
- **Holds:** `autark8s observability slack add|remove|list <tenant>`, shaped like `cluster signal`. `add` writes the tenant's key with an empty value, making the file and its entry in the kustomization if there is none, and says to fill it with `sops edit`.
- **Shown by:** a tenant gets Slack with `slack add`, a filled value and a sync.
- **Watch:**
  - `list` needs no age key and neither does the first `add`; every later `add` or `remove` needs an admin's.
  - `add` is refused until the ingest's cluster runs LGTM, and for a tenant with a file of its own, which it names.
- **Release:** v0.3.

### 12. Retention by command

- **Outcome:** nobody edits YAML to change a period.
- **Holds:** `autark8s observability retention set`, beside the other observability commands. Designed when it is reached.

## Calls made without the maintainer

1. **Iteration 2 of [the quickstart plan](../quickstart-first-cluster/design.md) loses its writer.** Its worker pool and lock file stand.
