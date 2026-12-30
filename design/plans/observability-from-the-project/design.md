# Design

Status: approved 2026-12-29

The [outline](outline.md) says what is wanted, [findings](findings.md) what the code does today, and [decisions](decisions.md) what was turned down.

Iterations 1 to 5, iteration 10 and the fix that made the ingest cluster's tenant its own name are built and described in the observability design: [a cluster's Alloy and its signals by command](../../observability/observability.md#what-decides-a-clusters-alloy), [a host's Alloy](../../observability/observability.md#7-what-runs-on-a-host), [the writers' passwords](../../observability/observability.md#who-makes-a-password), [the ingest's tenants](../../observability/observability.md#the-ingests-tenants), and [retention](../../observability/observability.md#10-retention). This page holds what is still to be built.

## Goals

- One fact says where the project's telemetry goes, and a project that does not state it sends nothing, from its hosts as from its clusters.
- A new writer needs nothing made by hand.
- A writer of the project proves who it is with a token it renews itself. The project's own ingest keeps public keys only.

## Iterations

The maintainer approved what follows on 2026-12-29. The order is 7, 8, 9, 11, then 6 and 12. The token sign-in builds on the derived folder of [the ingest's tenants](../../observability/observability.md#the-ingests-tenants). Iteration 11 would break a project after v0.3, so v0.3 may wait for it. Iterations 6 and 12 only add a command and hold nothing back.

Passwords and tokens work side by side from iteration 7 until iteration 9, so the project works after each. What the spike of [#1748](https://github.com/a-h-i/autark8s/issues/1748) showed is in [the findings](findings.md#signing-in-with-tokens).

### 7. Clusters sign in with tokens

- **Outcome:** a cluster of the project sends to the project's own ingest with no credential kept for it.
- **Holds:**
  - **At the ingest,** a token route beside the password route. Each tenant has its own public keys, derived into `apps/lgtm/generated/` with [the ingest's tenants](../../observability/observability.md#the-ingests-tenants). A request passes only when the token's keys and the tenant it names belong together.
  - **A cluster's key** is the public half of its service account key, which is in the project before the cluster is up. `cluster add` writes it out; a cluster of today needs an admin's age key once, in an update step.
  - **A cluster's Alloy** sends its service account token, made for the ingest's address and good for 48 hours, and names its own tenant.
  - **A refused token answers 503,** so a writer buffers and retries where a 401 would make it drop. An alert names a writer that retries for good.
  - **Sync and `autark8s check` read every key set** before it can reach the gateway.
  - **A command that leaves the ingest without a writer's current key says so:** which cluster to sync, that the change has to be committed and pushed, and what holds until then. A new writer is refused and loses logs after minutes; a removed one's key still opens the ingest. Here that is a cluster added, a cluster removed, and a changed service account key. `autark8s check` repeats it while the derived keys are behind, as it already fails for the derived folder.
- **Shown by:** on the `full` stage, the platform's own Alloy release sends every signal and syncs its rules with a token, across a renewal and with no restart. A second cluster does the same. A token that names another tenant is refused.
- **Watch:**
  - A key set that is not valid stops the whole listener, and after a restart of the gateway nobody can write, password writers included.
  - The token route repeats the password route's paths exactly. With a shorter prefix the password route wins.
  - One policy takes 16 tenants. A project with more needs a second route, which the derivation has to make.
  - The ingest's cluster has to take the keys before a writer switches. The 503 softens a wrong order, within the writers' buffers, but only once the token route is there. Before that the password route answers a token with 401, and Alloy drops what it sent.
  - Traces take the token another way than the other signals. The spike's writer was a plain Deployment, not the platform's release.
  - The ingest's own cluster writes beside its stores and needs no token. It is the only cluster of the `full` stage, so showing a token there takes a second one.
  - No command rotates a cluster's service account key today. One that does has to list the new key at the ingest first.

### 8. Hosts sign in with their own key

- **Outcome:** a host sends to the project's own ingest with a key that never leaves it, and the hosts share no password.
- **Holds:**
  - **On the host,** a timer signs a token of an hour every few minutes with the host's own key. Alloy reads each new one without a restart.
  - **`host configure` makes the key on the host and brings its public half into the project.** The next sync of the ingest's cluster lists it. All hosts stay the tenant `hosts`, with a key each.
  - **`autark8s-host` depends on `openssl`,** which signs the token.
  - **Taking a host out of the project** takes its key out, and shuts out that host alone.
  - **The same message as for a cluster** when a host is configured for the first time, reinstalled with a new key, or taken out.
- **Shown by:** on the `full` stage, the host's logs and metrics arrive with a token, across a reboot. A second host's key passes, and a removed host's is refused.
- **Watch:**
  - Each new host changes the ingest's cluster: a commit, a push, a sync. `host configure` says so, as `observability set` reminds of `host configure` today.
  - Until the ingest lists its key a new host buffers, within Alloy's limits. Loki's writer gives up after minutes.
  - A host's token carries no "not before" time, so a clock that is a little off still passes.
  - Not tried in the spike: a reboot with the timer, and a clock that is really off.
  - **Open for its scenarios** ([asked on the plan's issue](https://github.com/a-h-i/autark8s/issues/1466#issuecomment-8196280940)): whether a new host's first logs, the audit log among them, may be lost while its key is on the way; who names a host whose key never arrives, as the ingest's alert can only say `hosts`; and that a reinstalled host's new key replaces the old one.

### 9. Passwords leave the project's own ingest

- **Outcome:** the project keeps no password and no SHA-1 line for a writer of its own.
- **Holds:**
  - The password route and its list go from the ingest, and the credential files go from the clusters and the hosts, in one update step that needs an admin's age key.
  - The step refuses to run while a writer of the project still signs in with a password.
  - An ingest outside the project, stated by `url` alone, keeps its password, kept by hand as today.
  - The commands stop making passwords. Most of what iteration 4 built goes.
- **Shown by:** on the `full` stage after the update, every writer still sends, a request with a password is refused, and the project has no credential file for its own ingest. The code scanning alert for SHA-1 has nothing left to name.
- **Watch:**
  - A writer from another project that sends with a password has to hand over a public key first. The update names each one and stops.
  - A running stack going through the update can only be shown at the release candidate.

### 11. LGTM comes with the ingest

- **Outcome:** stating the ingest brings its stack. Nobody adds `app:lgtm` by hand.
- **Holds:**
  - `app:lgtm` leaves the components a person adds. The stated ingest brings it, as it brings Alloy.
  - Sync adds it once what it needs is there (volumes, DNS, the buckets and their key), and until then names what is missing.
  - Nothing removes it by itself. When the ingest moves to another cluster or outside the project the old stack keeps running, and `autark8s check` warns about it without failing.
  - **Decided in its design:** whether the whole app becomes a ResourceSet rendered from settings, as [the periods](../../observability/observability.md#10-retention) are. It decides how a person changes the stack's sizes and limits, which are Kustomize patches today and would not reach objects the operator makes.
- **Release:** v0.3, built after iteration 9. Designed when it is reached.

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
