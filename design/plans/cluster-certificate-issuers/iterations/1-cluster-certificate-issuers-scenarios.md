Status: approved 2026-12-28

# Iteration 1 scenarios: per-cluster `certificates.issuers`, predefined `selfsigned`, and `v0.3.0` migration

**Outline:** [../outline.md](../outline.md). **Design:** [../design.md](../design.md). **Decisions:** [../decisions.md](../decisions.md).

Critical-path scenarios to read one by one: **1**, **2**, **5**, **8**, and **9**.

## Selecting per-cluster certificate issuers (`autark8s cluster sync`)

### 1. A cluster with DNS writer credentials renders only its selected subset of ACME and self-signed issuers in name order

```text
Scenario: A cluster with DNS writer credentials renders only its selected ACME and self-signed issuers in alphabetical order
  Given a project whose autark8s.yaml declares ACME DNS-01 issuers letsencrypt-dns01 and company-ca, and a cluster with DNS writer credentials in kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml whose topology/clusters/<cluster>.yaml sets certificates.issuers to [selfsigned, company-ca]
  When the adopter runs autark8s cluster sync <cluster> --files-only and autark8s check
  Then kubernetes/<cluster>/configs/generated/clusterissuers.yaml contains only ClusterIssuer/company-ca (with the cluster's DNS-01 solvers) followed by ClusterIssuer/selfsigned in alphabetical order, omits ClusterIssuer/letsencrypt-dns01, kubernetes/<cluster>/controllers/ and kubernetes/<cluster>/configs/ include adi-bridge, the TSIG secrets, and the ADI network policy component, and autark8s check passes
```

### 2. A cluster selecting only `selfsigned` renders `ClusterIssuer/selfsigned` without DNS writer credentials or ADI bridge manifests

```text
Scenario: A cluster selecting only selfsigned renders ClusterIssuer/selfsigned without DNS writer files or ADI bridge manifests
  Given a cluster with no kubernetes/<cluster>/controllers/dns-*.sops.yaml writer file whose topology/clusters/<cluster>.yaml sets certificates.issuers to [selfsigned]
  When the adopter runs autark8s cluster sync <cluster> --files-only and autark8s check
  Then kubernetes/<cluster>/configs/kustomization.yaml lists generated, kubernetes/<cluster>/configs/generated/clusterissuers.yaml contains only ClusterIssuer/selfsigned, kubernetes/<cluster>/configs/generated/kustomization.yaml omits the ADI network policy component, no adi-bridge deployment, patch, or adi-bridge-tsig.sops.yaml reference is written, and autark8s check passes
```

### 3. A cluster omitting `certificates` or setting `issuers: []` renders zero `ClusterIssuer`s while keeping `external-dns`

```text
Scenario: A cluster omitting certificates or setting an empty issuer list renders zero ClusterIssuers while keeping external-dns
  Given a project whose autark8s.yaml declares ACME DNS-01 issuers, and a cluster whose topology/clusters/<cluster>.yaml either omits certificates or sets certificates.issuers to [] (including a cluster that previously rendered ClusterIssuer/selfsigned or ACME ClusterIssuers)
  When the adopter runs autark8s cluster sync <cluster> --files-only and autark8s check
  Then no kubernetes/<cluster>/configs/generated/clusterissuers.yaml, adi-bridge, or ADI network policy component is rendered (with kubernetes/<cluster>/configs/generated/kustomization.yaml absent or empty if generated was already listed), if the cluster has a kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml writer file it still keeps external-dns and bridge.yaml in kubernetes/<cluster>/controllers/generated/, and autark8s check passes
```

## Adding clusters and waiting for DNS credentials

### 4. `autark8s cluster add` seeds `certificates.issuers` from `autark8s.yaml`'s declared ACME issuers

```text
Scenario: Adding a cluster seeds certificates.issuers when autark8s.yaml declares ACME issuers and omits certificates otherwise
  Given a project whose autark8s.yaml either declares ACME DNS-01 issuers letsencrypt-dns01 and company-ca or omits certificates
  When the adopter runs autark8s cluster add <cluster> with the required host, API hostname, and state flags
  Then topology/clusters/<cluster>.yaml sets certificates.issuers to [company-ca, letsencrypt-dns01] in alphabetical order when those issuers are declared, or omits certificates when none are declared, and autark8s check passes
```

### 5. Selected ACME issuers wait without failing before DNS writer credentials exist, while `selfsigned` renders immediately

```text
Scenario: Selected ACME issuers wait with a note until DNS writer credentials exist without rendering solver-less ACME issuers
  Given a cluster whose topology/clusters/<cluster>.yaml lists an ACME issuer from autark8s.yaml (alone or alongside selfsigned) and that has no kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml writer file yet
  When the adopter runs autark8s cluster sync <cluster> --files-only
  Then the command succeeds without rendering the ACME ClusterIssuer or adi-bridge, notes either the missing kubernetes/<cluster>/controllers/dns-<provider>.sops.yaml writer file (including "or DNS-01 solver" only when the cluster opted into an ACME issuer, and naming external-dns alone when the cluster selected only selfsigned or []) or that no DNS provider covers the cluster (when none does), and still renders ClusterIssuer/selfsigned if selfsigned was also listed
```

## Refusals and retiring `infra:cert-manager:selfsigned`

### 6. Invalid `certificates.issuers` shapes, duplicates, or unknown issuer names are refused

```text
Scenario: Check and sync refuse malformed, duplicate, or unknown issuer names in topology/clusters/<cluster>.yaml
  Given a cluster whose topology/clusters/<cluster>.yaml has a certificates mapping without issuers, an unknown key under certificates, duplicate names in certificates.issuers, a name that is not a valid DNS-1123 label, or an issuer name that is neither selfsigned nor declared in autark8s.yaml
  When the adopter runs autark8s check or autark8s cluster sync <cluster> --check
  Then the command exits non-zero naming topology/clusters/<cluster>.yaml and the offending setting or unknown issuer
```

### 7. Hand-listed `configs/selfsigned-issuer` and `cluster component add ... infra:cert-manager:selfsigned` are refused with migration guidance

```text
Scenario: Sync, check, and component add refuse configs/selfsigned-issuer and infra:cert-manager:selfsigned with a pointer to certificates.issuers
  Given a project with an existing cluster
  When kubernetes/<cluster>/configs/kustomization.yaml lists ../../autark8s/configs/selfsigned-issuer and the adopter runs autark8s cluster sync <cluster> --check or autark8s check, or when the adopter runs autark8s cluster component add <cluster> infra:cert-manager:selfsigned
  Then each command exits non-zero without modifying files, directs the adopter to list selfsigned under certificates.issuers in topology/clusters/<cluster>.yaml (or run autark8s update), and autark8s cluster component add --help does not list infra:cert-manager:selfsigned
```

## Updating existing projects (`autark8s update`)

### 8. `autark8s update` to `v0.3.0` migrates `v0.1` and `v0.2` projects automatically and converges with a fresh `v0.3.0` project

```text
Scenario: Updating a v0.1 or v0.2 project to v0.3.0 migrates per-cluster certificate issuers and converges with a fresh v0.3.0 project
  Given an existing v0.1 or v0.2 project with DNS-writing clusters, a non-DNS-writing cluster listing ../../autark8s/configs/selfsigned-issuer in kubernetes/<cluster>/configs/kustomization.yaml (or a cluster combining DNS writer credentials with ../../autark8s/configs/selfsigned-issuer, or a legacy v0.1 cluster listing ../../autark8s/configs/letsencrypt-dns01), and autark8s.yaml's pre-v0.3.0 certificates header
  When autark8s update moves the project to v0.3.0
  Then v0.3.0 populates certificates.issuers in each cluster's topology/clusters/<cluster>.yaml (with autark8s.yaml's ACME issuers on clusters unless they list configs/selfsigned-issuer without a DNS writer, [selfsigned] on non-DNS clusters that listed configs/selfsigned-issuer, plus selfsigned or letsencrypt-dns01 wherever configs/selfsigned-issuer or legacy configs/letsencrypt-dns01 was listed), replaces ../../autark8s/configs/selfsigned-issuer with generated and ClusterIssuer/selfsigned in configs/generated/clusterissuers.yaml (preserving any existing rendered ACME ClusterIssuers and their ADI network policy component without invoking DNS drivers), updates autark8s.yaml's ca_roots comment header in v0.3.0, passes autark8s check, and produces zero differences against a freshly initialized v0.3.0 project of the same topology
```

## Live cluster reconciliation and certificate issuance (`dev-platform`)

### 9. A live cluster reconciles `[selfsigned]` alone without DNS writers, then `[dev-ca, selfsigned]` while omitting an unchosen project ACME issuer

```text
Scenario: A live cluster issues from selfsigned without DNS writers and then from only its selected ACME issuer plus selfsigned
  Given a live dev-platform namespace running step-ca and RFC 2136 DNS, and a project declaring two ACME DNS-01 issuers in autark8s.yaml — dev-ca (pointing at step-ca with ca_roots) and unused-ca
  When the cluster first reconciles with no DNS writer file and certificates.issuers set to [selfsigned], and next reconciles after adding RFC 2136 DNS writer credentials and setting certificates.issuers to [dev-ca, selfsigned]
  Then in phase 1 infra-controllers and infra-configs reach Ready=True with no adi-bridge pod and ClusterIssuer/selfsigned alone reaches Ready=True and issues a Ready=True Certificate, and in phase 2 infra-controllers and infra-configs reach Ready=True with adi-bridge running, ClusterIssuer/dev-ca and ClusterIssuer/selfsigned reach Ready=True while ClusterIssuer/unused-ca does not exist on the cluster, and a DNS-01 Certificate referencing ClusterIssuer/dev-ca reaches Ready=True
```

## How they are shown

Standalone protected acceptance-test files are **not** written separately from the builder's test suites (`docs/contributing/test-writing-guide.md` §1–§2):

1. **No path-level write lock exists yet** in git hooks, worktree permissions, or CI to protect a separate acceptance-test path from builder edits.
2. **Single-layer assertions belong beside their subject packages** (`test-writing-guide.md` §1: _"Test each behaviour once, at the lowest layer that shows it"_). Review checks the builder's tests and live proofs directly against Scenarios 1–9 above.

How each scenario is demonstrated:

- **Scenarios 1–7 (static rendering, `cluster add`, waiting notes, schema, and refusals):** `mise run unit:cli` (including template/comment parity between `cluster.yaml.tmpl` and `"v0.3.0"` `autark8s update`), `mise run test mise-tasks/tests/manage-projects/check`, `mise run test mise-tasks/tests/manage-clusters/dns-components`, `mise run check` (`check:landing-flows`, `check:cli-docs`, `check-platform` with `kubeconform -strict`), and `scripts/check-fixture`.
- **What static fixture tests alone cannot show:**
  - **Scenario 8 (two-way convergence across real historical releases):** Unit tests exercise the `"v0.3.0"` step in isolation, whereas `mise run update-journey` runs actual released binaries across `v0.1.0 -> v0.2.4 -> v0.3.0` and `v0.1.0 -> v0.3.0` and verifies zero file differences against a fresh `make/v0.3.0` project.
  - **Scenario 9 (live Flux, `cert-manager`, `adi-bridge`, and `step-ca` reconciliation):** Static tests verify YAML rendering only; a two-phase live run on `dev-platform` in an isolated namespace proves phase 1 (`[selfsigned]` with zero DNS writer / zero `adi-bridge`) and phase 2 (`[dev-ca, selfsigned]` omitting `unused-ca` and issuing a `step-ca` DNS-01 `Certificate`), recorded on `#1508` with namespace cleanup.

## Not covered

- **`autark8s cluster issuer add/remove/list` CLI subcommands:** out of scope for `#1508`; adopters edit `certificates.issuers` in `topology/clusters/<cluster>.yaml` (and `cluster add` / `update` write defaults) until the topology model is validated.
- **Omitting `controllers/cert-manager` when a cluster renders zero `ClusterIssuer`s:** `cert-manager` stays in base controllers for `trust-manager`, `cloudnative-pg`, and `topolvm`.
- **Deleting `kubernetes/configs/selfsigned-issuer/` from the published `kubernetes/` OCI artifact:** kept alongside `#968` until `v0.3.0`'s retired-manifest cleanup.
- **Declaring `selfsigned` in `autark8s.yaml`:** stays reserved with no project-level parameters.
- **Existing ACME URL, `ca_roots`, `ACME_EMAIL`, and ADI solver rules:** already covered by `#1338` and `#147`.
