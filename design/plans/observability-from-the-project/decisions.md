# Decisions

The decisions behind [a cluster's Alloy](../../observability/observability.md#what-decides-a-clusters-alloy) and [a host's](../../observability/observability.md#7-what-runs-on-a-host) are in the observability design, and so are those behind [the writers' passwords](../../observability/observability.md#who-makes-a-password).

### Breaking changes in v0.3

- **Decided (maintainer, 2026-12-27):** iterations 3 and 4 may break, as v0.3 does already. The outline's "no breaking change" held for the iterations that went into v0.2.

### The clusters whole, then the hosts

- **Decided (maintainer, 2026-12-26):** the first iteration brings the key, the derivation, the commands and the update together. The hosts follow in a later one.
- **Why:** a release with the key and no derivation leaves "add an ingest later" as work by hand on every cluster.

### A comment on an Alloy line the update removes

- **Decided (maintainer, 2026-12-27):** it goes with the line, and the release note says so. Comments on lines that stay are kept.
- **Why:** the comment describes a line that is no longer in the file.
- **Rejected:** printing the dropped comments; moving them above the neighbouring entry, which would label a line they did not describe.

## The ingest's tenants

### A destination is optional, and Slack is the first

- **Decided (maintainer, 2026-12-29):** a tenant's config is [built from its destinations](../../observability/observability.md#the-ingests-tenants). `autark8s observability slack add <tenant>` writes the key with an empty value, and comes as an iteration of its own.
- **Why:** a webhook is a secret from outside that no command can make, and not every tenant wants one.
- **Rejected:** a setting in `autark8s.yaml` for Slack: a second place to keep in step with the secret.

### LGTM with the ingest before Slack by command

- **Decided (maintainer, 2026-12-29, order kept on 2026-12-31):** iteration 11 comes before 6 and 12.
- **Why:** iteration 6 only saves typing a key name, and iteration 11 would break a project after v0.3.

## How writers sign in

### Writers keep their passwords

- **Decided (maintainer, 2026-12-31):** every writer signs in to the ingest with its password, made by the commands and followed by the ingest's list, as [built](../../observability/observability.md#who-makes-a-password). Iterations 7 to 9 are not built.
- **Why:** three spikes ([#1748](https://github.com/a-h-i/autark8s/issues/1748), [#2044](https://github.com/a-h-i/autark8s/issues/2044)) showed that each other scheme moves the list of writers or adds a service and a stronger key to guard, while a password already ties a writer to its tenant, has no limit on tenants and is what an ingest outside the project takes.
- **Rejected:** tokens, client certificates and OAuth2, each with its reason and what would reopen it in [what we are not doing](../../not-doing.md). What the spikes showed of the gateway and of Alloy is in the research pages for [Envoy Gateway](../../research/envoy-gateway.md#signing-writers-in-at-a-listener) and [Alloy](../../research/alloy.md#a-writer-that-is-refused).

## Retention

### Retention by command comes after

- **Decided (maintainer, 2026-12-29):** `retention set` is planned as a follow-up, to go with the other observability commands. The first version is an edit and a sync.

## LGTM

### LGTM comes with the ingest, in v0.3

- **Decided (maintainer, 2026-12-29):** the stated ingest brings the LGTM stack to its cluster, once what it needs is there. Nothing removes it by itself. v0.3 may wait for it.
- **Why:** it changes how a project gets its stack, which after v0.3 would wait for v0.4.

### The stack is listed once its folder can be built (draft, for the maintainer)

- **Proposed (lead, 2026-12-31):** sync writes the stack's folder at once, and lists the stack only when the cluster has the gateway, every file the folder lists is there and filled, and the object store is no longer the starter's example. Until then it names what is missing, and `check` passes.
- **Why:** sync adds the stack unasked, and the folder's values are the person's to fill in. A stack listed before its files exist breaks the build of every app of the cluster.
- **Rejected:** listing it at once, as `component add` does today: right for a command a person runs on purpose, wrong for a sync after an update. Waiting also for a data disk and a working sign-in: files can't show them, and the pods say it. A check that fails while the stack waits: [waiting issuers](../../dns.md) do not fail it either, and a sync has nothing to change. Bringing the stack with `observability set` only: a stated ingest with no stack would stay a state every command has to explain. Checking that the buckets exist: needs the provider's key and the network at every sync.

### One stack at a time (draft, for the maintainer)

- **Proposed (lead, 2026-12-31):** while another cluster of the project still lists a stack, sync lists none on the new ingest's cluster.
- **Why:** both would ask a certificate, and a DNS record, for the one ingest name. Today a person adds the second stack on purpose; a sync would do it unasked.
- **Rejected:** listing both and saying so: the clash is then ours. Taking the old one out: nothing removes a stack, and what its volumes and buckets hold is the person's to move or leave.

### The stack's parts stay plain HelmReleases (draft, for the maintainer)

- **Proposed (lead, 2026-12-31):** the whole LGTM app does not become a ResourceSet. A setting that the project states is rendered into a values ConfigMap, as [the periods](../../observability/observability.md#10-retention) are, when one is added. Sizes and limits stay Kustomize patches.
- **Why:** a patch of a HelmRelease that a ResourceSet makes finds no target. One without a `target` fails the build, and one with a `target` is dropped without a word (run with kustomize 5.8.3). That would break the two patches every v0.2 project has, sync's own Grafana patch and the trusted roots of the stores, and every size a person set.
- **Rejected:** the whole app as a ResourceSet with every size as a setting: each value a person may want becomes a key of ours to name, document and keep. Reopen when the same sizes are asked for often enough to be worth stating in the project.
