Status: approved 2026-12-25

# `certificates.issuers` settings, starter, and `autark8s update` migration

Iteration 1 of [the plan](../design.md#1-certificatesissuers-schema-reader-init-and-autark8s-update-migration).

## Scenarios

**A new project declares its Let's Encrypt issuer under `certificates.issuers`**

- **Given** an empty folder
- **When** I run `autark8s init`
- **Then** `autark8s.yaml` declares `certificates.issuers.letsencrypt-dns01` with `acme.server` set to `https://acme-v02.api.letsencrypt.org/directory`, placeholder `acme.email`, and `acme.challenge: dns01`, has no `dns.acme_email`, the printed next steps name `certificates.issuers.letsencrypt-dns01.acme.email` instead of `dns.acme_email`, and `autark8s check` passes
- **Level:** unit and project check

**Updating a `v0.2` project moves `dns.acme_email` into `certificates.issuers.letsencrypt-dns01` and keeps comments**

- **Given** a `v0.2` project whose `autark8s.yaml` sets `dns.acme_email` and carries adopter comments in the file and on `acme_email`
- **When** I run `autark8s update`
- **Then** `dns.acme_email` is removed, `certificates.issuers.letsencrypt-dns01` is written with that email, `https://acme-v02.api.letsencrypt.org/directory`, and `challenge: dns01`, the adopter's comments stay, and a `v0.1.0` project updated either straight to the current version or via `v0.2.1` arrives at the same files as a newly initialized project
- **Level:** unit for comment shapes; end-to-end file journey (`mise run update-journey`) for both upgrade paths

**Updating a project without an ACME address adds no issuer**

- **Given** a `v0.2` project where `dns.acme_email` is omitted, empty, or null and `certificates` is absent
- **When** I run `autark8s update`
- **Then** any empty or null `dns.acme_email` key (and an empty `dns` mapping left behind, keeping any leading file header comment) is removed, no `certificates` section is added, and `autark8s check` passes
- **Level:** unit and project check

**Updating refuses when both `dns.acme_email` and `certificates` are already set**

- **Given** a project whose `autark8s.yaml` sets a non-empty `dns.acme_email` and already has a `certificates` section
- **When** I run `autark8s update`
- **Then** the update fails naming the conflict between `dns.acme_email` and `certificates`, and neither setting is overwritten
- **Level:** unit

**A leftover `dns.acme_email` is refused with instructions to run `autark8s update`**

- **Given** a project whose `autark8s.yaml` still contains a `dns.acme_email` key (even empty or null)
- **When** I run `autark8s check`, `autark8s cluster sync --files-only`, or `autark8s cluster add`
- **Then** each command fails naming `dns.acme_email`, and the cluster commands tell me to run `autark8s update`
- **Level:** project check for `autark8s check`; unit for the cluster commands

**Invalid issuer declarations are refused by `autark8s check` and cluster commands**

- **Given** a project whose `autark8s.yaml` has an invalid `certificates` section — missing or empty `issuers`, a non-DNS-label issuer name or the reserved name `selfsigned`, a missing or extra mechanism beside `acme`, an `acme.server` using `http://`, userinfo, query, fragment, quotes, whitespace, or `$`, an invalid `acme.email` or one containing quotes, whitespace, or `$`, or an `acme.challenge` other than `dns01`
- **When** I run `autark8s check`, `autark8s cluster sync --files-only`, or `autark8s cluster add`
- **Then** each command fails naming the invalid `certificates` setting, and no cluster files are written
- **Level:** project check and unit, running the same invalid cases against both

**Legacy `ACME_EMAIL` and clusters using `configs/letsencrypt-dns01` without an email point to `certificates.issuers.letsencrypt-dns01`**

- **Given** a project whose `kubernetes/settings/dns-vars.yaml` still sets `ACME_EMAIL`, or a cluster that uses `configs/letsencrypt-dns01` (hand-listed on `v0.1`, or via DNS writer credentials in Iteration 1) when `certificates.issuers.letsencrypt-dns01.acme.email` is unset
- **When** I run `autark8s cluster sync --files-only`
- **Then** sync fails and directs me to `certificates.issuers.letsencrypt-dns01` in `autark8s.yaml` rather than `dns.acme_email`
- **Level:** unit

**A custom issuer or non-production ACME server on a bridged cluster is refused until Iteration 2**

- **Given** a cluster with DNS writer credentials in a project whose `certificates.issuers` declares an issuer other than `letsencrypt-dns01`, or sets `letsencrypt-dns01.acme.server` to a URL other than `https://acme-v02.api.letsencrypt.org/directory`
- **When** I run `autark8s cluster sync --files-only`
- **Then** sync fails rather than silently keeping the hardcoded Let's Encrypt production `ClusterIssuer`
- **Level:** unit

**Migrating `dns.acme_email` leaves rendered cluster manifests unchanged**

- **Given** an existing `v0.2` project whose clusters (bridged, hand-listing `v0.1`'s `configs/letsencrypt-dns01`, or without ACME) were synced before the migration
- **When** `autark8s update` migrates `autark8s.yaml` and I run `autark8s cluster sync <cluster> --files-only`
- **Then** `cluster-vars.yaml` (`ACME_EMAIL` when `letsencrypt-dns01` has an email, omitted otherwise) and every file under `controllers/generated/` and `configs/generated/` are byte-for-byte unchanged
- **Level:** unit, fixture check, and `mise run update-journey`

**Unrelated project commands are unaffected by `certificates`**

- **Given** a project with a `certificates` section in `autark8s.yaml` (valid or malformed)
- **When** I run `autark8s admin add`, `autark8s repo set`, or `autark8s secret sync`
- **Then** the command succeeds without validating `certificates`, updates only its own settings or `.sops.yaml`, and leaves `certificates` intact in `autark8s.yaml`
- **Level:** unit

## How they are shown

Each scenario's outcome fits in a single assertion on CLI output, exit status, or project files, and no repository hook or permission protects a separate acceptance-test path from builder edits yet (`docs/contributing/test-writing-guide.md` §1–§2). No standalone acceptance test files are written: duplicating CLI or check suites would test the same behaviour twice without enforcing independence. Instead, the builder's outer-interface tests and `mise run update-journey` prove each outcome, and review checks them directly against these scenarios:

- **Unit and project check tests (`mise run test`, `scripts/check-fixture`):** run `autark8s init`, `autark8s update`, `autark8s check`, `autark8s cluster sync --files-only`, `autark8s cluster add`, and the unrelated commands (`admin add`, `repo set`, `secret sync`), asserting the resulting files, the exact refusal reasons, and parity between `autark8s check` and the cluster commands on valid and invalid `certificates` inputs.
- **Two-way upgrade journey (`mise run update-journey`):** takes a `v0.1.0` project with seeded adopter edits and comments along both `v0.1.0 -> v0.2.1 -> current` and `v0.1.0 -> current`, runs the release notes' manual steps, and verifies zero file differences against a newly initialized project with the same edits.
- **Docs, flow, and release-note checks (`mise run 'check:{landing-flows,release-notes,format,docs-fences,web-docs}'`):** verify the migrated reference and fixture projects, updated settings and runbook pages, landing flows, and the `Changed` release note.
- **Live:** none (`Proven live: no`). Iteration 1 changes workstation settings parsing, schema validation, `autark8s init`, and `autark8s update` only, with zero diff in rendered cluster manifests; the live cluster proof runs in Iteration 2 when `configs/generated/clusterissuers.yaml` is rendered.

## Not covered

- **Rendering `ClusterIssuer` manifests for custom or multiple issuers, email-less bridged issuers, and gating the RFC 2136 solver bridge on `certificates.issuers`:** built and proven live against `step-ca` in Iteration 2 ([the plan](../design.md#2-autark8s-cluster-sync-renders-clusterissuers-from-certificatesissuers)).
- **Private ACME CA trust (`caBundle` / `trust.roots`), shipped apps' hardcoded `letsencrypt-dns01` references, and HTTP-01 solvers:** out of scope ([outline](../outline.md#out-of-scope); private CA trust stays in [#147](https://github.com/a-h-i/autark8s/issues/147)).
- **Individual regex edge cases for URLs, email addresses, and DNS-1123 labels:** covered by the builder's table-driven unit tests rather than separate scenarios.
