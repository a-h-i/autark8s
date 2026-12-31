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

Status: draft

- **Outcome:** stating the ingest brings its stack. Nobody adds `app:lgtm` by hand, and a stated ingest with no stack behind it is a state that says what it waits for.
- **Holds:**
  - **`app:lgtm` leaves the components a person adds.** `cluster component add` names `observability set` for it, as it does for the other parts that come from a setting.
  - **Sync brings the stack's folder first, and lists the stack once it can run.** For the ingest's cluster, `observability set` and `cluster sync` write the starter folders when they are missing. They list `lgtm` in the cluster's `apps` and `platform-monitoring` kustomizations only when what the files can show is there:
    - the gateway (`infra:envoy-gateway`) and a data disk;
    - the buckets and the endpoint in `object-storage.yaml`, no longer the starter's placeholders;
    - the buckets' key (`observability-s3.sops.yaml`) and Grafana's sign-in (`grafana-oidc.sops.yaml` and the values in `operator-oidc-vars.yaml`), each there and filled.
  - **Until then the commands name what is missing,** one line each with the file or the command, and `autark8s check` fails on it as it fails on anything a sync would still change.
  - **The dead man's switch is no longer needed for the folder to build.** Its secret is listed when it is there, as Slack's is.
  - **Listing the stack is what turns on the rest,** in the same sync: the ingest cluster's own Alloy, the writers' list, the tenants and the periods.
  - **Nothing removes the stack.** The entry is written into the person's kustomization and stays theirs. A stack on a cluster that is no longer the ingest keeps running, and sync and `observability set` go on saying so, as today.
  - **The stack's parts stay plain HelmReleases,** and a person changes sizes and limits with Kustomize patches as today ([the decision](decisions.md#lgtm)).
- **Shown by:** on the `full` stage, the project states its ingest, fills in the buckets and the two secrets, and one sync brings the stack up with no `component add`. Before the files are filled, the sync lists nothing and names each missing thing.
- **Watch:**
  - **Two needs can't be read from files:** that the buckets exist, and that the cluster has a default StorageClass. The stack is listed without them and its pods then wait. The runbook says so.
  - **A line a person takes out comes back** at the next sync while the ingest still names the cluster. The way to run no stack is to state another ingest or none.
  - **A project of v0.2 that states an ingest with no stack** gets the starter folder at its first sync after the update, and nothing is listed until it is filled. The release note says it. A project that already has the stack sees no change.
  - **A moved ingest leaves two stacks asking for one name.** That is so today and stays the person's to end; the message names the line to take out.
  - **The starter's kustomization changes** (the dead man's switch entry). A project that has it keeps its own file; only new folders get the new shape.
  - `observability unset` still refuses while a cluster lists the stack.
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
