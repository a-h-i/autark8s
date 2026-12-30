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

### The token sign-in before Slack by command

- **Decided (maintainer, 2026-12-29):** iterations 7, 8 and 9 come before 6.
- **Why:** iteration 6 only saves typing a key name.

## How writers sign in

### Tokens for the project's own ingest

- **Decided (maintainer, 2026-12-29):** a cluster and a host of the project sign in with a token they renew themselves. The ingest keeps their public keys. Passwords stay only for an ingest outside the project.
- **Why:** the gateway reads no password hash but unsalted SHA-1, and a stronger one is not coming soon upstream. A token ends by itself, and nothing secret about a writer is in the project or at the ingest.
- **Rejected:** client certificates: they work at the gateway, but need a private CA that the platform runs, backs up and keeps reachable at every renewal, and it runs none today. Reopen if the platform gets one anyway. Waiting for bcrypt: no date. Rotating passwords by command: the hash stays.

### Each host has a key of its own

- **Decided (maintainer, 2026-12-29):** every host signs with its own key, and its public half goes through the project to the ingest. That each new host changes the ingest's cluster is accepted.
- **Why:** no secret in git, and a lost host is shut out alone.
- **Rejected:** one key for all hosts, encrypted in the project like today's password: a new host would change nothing at the ingest, but one lost host means a new key for all. A certificate from step-ca: needs the CA running at each renewal.

### A command says when the ingest lacks a writer's key

- **Decided (maintainer, 2026-12-29, [on the plan's issue](https://github.com/a-h-i/autark8s/issues/1466#issuecomment-8196395449)):** every case in which the ingest does not know a writer's current key tells the person to sync the ingest's cluster, and why. This is the least it does; whether a new host's first logs may be lost is still open.
- **Why:** with a key of its own a writer is refused until the ingest's cluster has it, and nothing else would say so.

### `autark8s-host` depends on `openssl`

- **Decided (maintainer, 2026-12-29):** the host package pulls in `openssl` to sign the token.
- **Why:** hosts have neither it nor another signer, and it is 1.2 MB from the distribution's own repository.
- **Rejected:** a small signing program of our own in the package.

### Iteration 9 removes most of iteration 4

- **Decided (maintainer, 2026-12-29):** the commands that make passwords are removed once the writers sign in with tokens.
- **Why:** making them by command was right for the scheme of the time, and it carries the project until the update replaces it.

## Retention

### Retention is stated in the project

- **Decided (maintainer, 2026-12-29):** `observability.retention` in `autark8s.yaml` holds a period for each signal, for the clusters and for the hosts. A cluster overrides its own under `telemetry.retention`. Every key is optional and an absent one means today's period. It goes into v0.3, which may wait for it.
- **Why:** a period was a patch on up to three stores, written by hand. After v0.3 the change would break projects and wait for v0.4.
- **Rejected:** a period for a single host: the hosts are one tenant. A required key: a project that states nothing should not change.

### A period is any Prometheus duration, and none is forever

- **Decided (maintainer, 2026-12-30):** a period is any Prometheus duration (`48h`, `2d`, `4w`, `1y`), and is written to the stores in the unit the person used. Only Tempo's default is turned into hours, when its unit is one Tempo does not read there. Two periods are compared as durations, so `48h` and `2d` are equal. The platform's defaults stay spelled as they are.
- **Decided (lead, 2026-12-30; approved by the maintainer the same day):** a period is at least `24h`, for every signal and tenant. Zero is refused with the rest.
- **Why:** Mimir and Loki read Prometheus durations, and so does Tempo for a tenant, so the unit is up to the operator. Loki refuses an audit rule under 24 hours, and one floor is simpler than one for each store. The stores disagree on zero: forever in Mimir and Loki, and in Tempo a default of zero deletes every finished block. Tempo and Loki's audit rule have no value for forever.
- **Rejected:** whole days only, or `<n>d` only. The maintainer turned it down: it was offered as a limit the stores do not have. `0` for forever, written as a hundred years where a store has no such value. The maintainer first asked for it and dropped it after the design's review.

### A shorter period is an info line

- **Decided (maintainer, 2026-12-30):** a command that shortens a period says so in an info line, and then does what it does for any other change. It never refuses for that, and asks nothing of its own.
- **Why:** cutting retention, and the data with it, is a valid thing to want.
- **Rejected:** refusing without a flag, which would stop every script that syncs.

### The CI runners' starter states its periods

- **Decided (maintainer, 2026-12-30):** adding `app:arc-runners` to a cluster writes 14 days of metrics and logs into its topology file, where the file states none, and takes `traces` out of its signals. The platform still names no cluster, and the update still goes by the name `ci` for projects of today.
- **Why:** a new project that takes the CI starter gets the periods the platform gave a cluster `ci`, stated where a person sees and changes them.

### Traces can be overridden for a cluster

- **Decided (maintainer, 2026-12-29):** a cluster states its own period for traces, like the other signals.
- **Why:** the environments of one application (dev, staging, prod) need different periods for traces, and that is wanted today.
- **Rejected:** traces for the whole project only, which the lead proposed because Tempo's override for a tenant is untested here.

### Retention does not depend on the signals

- **Decided (maintainer, 2026-12-29):** a cluster may state a period for a signal it does not send. `autark8s check` and sync say so at most, and do not fail.
- **Why:** the two facts change at different times, and a period stated early does no harm.

### The defaults are in the platform's input, and no cluster is named

- **Decided (maintainer, 2026-12-29):** the input the platform ships holds every default, the hosts' year among them, and sync writes only what the project states. The `ci` override goes, and the update writes 14 days into the topology file of a cluster named `ci` ([#1905](https://github.com/a-h-i/autark8s/issues/1905)). The periods are derived for every cluster of the project that runs LGTM.
- **Why:** one source for every default, read by the same template as what is stated. `hosts` is a tenant like any other. A stack sync has written nothing for keeps the hosts' data a year.
- **Rejected:** the hosts' year as a line in a store's HelmRelease under a derived one, a second source. The hosts' default in the CLI alone: a stack whose derived folder is behind would delete the hosts' data after 30 days.

### A cluster's period follows its topology file, not what it sends

- **Decided (lead, 2026-12-29, after the design's review):** a period is derived for every cluster whose topology file states one, and `telemetry` may hold `retention` without `signals`.
- **Why:** a cluster that stops sending would otherwise fall to the default period and lose stored data. It follows from retention not depending on the signals.

### Sync writes the periods as data, and a ResourceSet renders them

- **Decided (maintainer, 2026-12-29):** sync writes one input, and a ResourceSet of the platform renders each store's values from it. Only the settings go this way for now. Whether the whole LGTM app becomes a ResourceSet is decided in the design of iteration 11.
- **Why:** the platform owns the shape, nothing derived competes with a person's patch, and Tempo's defaults are repeated in one place.
- **Rejected for now:** the whole app as a ResourceSet. A person's Kustomize patches would no longer reach the stores, an empty input set would delete the stack, and iteration 5 is being built on the derived folder. Derived patches on the three HelmReleases, the first design: the CLI would hold the shape of each store's values.

### A person's own patch of a period wins

- **Decided (maintainer, 2026-12-29):** a retention patch a person listed themselves still applies over the derived one. The update names it and the key that now states it.
- **Why:** it is their file, and removing it could shorten a period and delete data.

### Retention by command comes after

- **Decided (maintainer, 2026-12-29):** `retention set` is planned as a follow-up, to go with the other observability commands. The first version is an edit and a sync.

## LGTM

### LGTM comes with the ingest, in v0.3

- **Decided (maintainer, 2026-12-29):** the stated ingest brings the LGTM stack to its cluster, once what it needs is there. Nothing removes it by itself. It is built after iteration 9 and v0.3 may wait for it.
- **Why:** it changes how a project gets its stack, which after v0.3 would wait for v0.4.
