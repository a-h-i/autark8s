Status: approved 2026-12-27

# Iteration 1 scenarios: ACME issuer `ca_roots`

**Outline:** [../outline.md](../outline.md). **Design:** [../design.md](../design.md). **Decisions:** [../decisions.md](../decisions.md).

Critical-path scenarios (read one by one before approval): **2**, **4**, and **7**.

## Configuring private ACME CA roots

### 1. Private ACME issuer with `ca_roots` renders `spec.acme.caBundle` without deploying `trust-manager`

```text
Scenario: A private ACME issuer with multiple CA root files gets spec.acme.caBundle alone
  Given a project with a cluster that has DNS writer credentials, no trust.roots setting, and an ACME DNS-01 issuer in autark8s.yaml whose ca_roots lists two PEM root certificate files in the project
  When the adopter runs autark8s cluster sync <cluster> --files-only and autark8s check
  Then autark8s cluster sync writes ClusterIssuer/<name> in kubernetes/<cluster>/configs/generated/clusterissuers.yaml with spec.acme.caBundle set to the base64-encoded PEM bundle containing both certificates in list order, adds no trust-manager resources to kubernetes/<cluster>/controllers/, and autark8s check passes
```

### 2. Shared `&roots` / `*roots` YAML alias sets `caBundle` only on issuers that opt in

```text
Scenario: A private ACME issuer aliasing trust.roots coexists with a public ACME issuer omitting ca_roots
  Given a project with a cluster that has DNS writer credentials, where autark8s.yaml declares trust.roots as &roots with a private CA PEM file, a private ACME DNS-01 issuer with ca_roots: *roots, and letsencrypt-dns01 without ca_roots
  When the adopter runs autark8s cluster sync <cluster> --files-only and autark8s check
  Then in kubernetes/<cluster>/configs/generated/clusterissuers.yaml the private ClusterIssuer sets spec.acme.caBundle to the base64-encoded private CA certificate, ClusterIssuer/letsencrypt-dns01 omits spec.acme.caBundle, and autark8s check passes
```

## Refusing unsafe or invalid `ca_roots`

### 3. Empty/non-list `ca_roots`, invalid paths, symlinks leaving the project, and missing files are refused

```text
Scenario: Commands refuse empty or non-list ca_roots, unsafe paths, escaping symlinks, and missing files
  Given a project whose autark8s.yaml declares an ACME DNS-01 issuer with ca_roots set to null or an empty list, an absolute path, a ".." path, a symlink resolving outside the project directory, or a file that does not exist
  When the adopter runs autark8s check, autark8s cluster add for a new cluster, or autark8s cluster sync on an existing cluster
  Then each command exits non-zero naming the offending path or certificates.issuers.<name>.acme.ca_roots, and a failed autark8s cluster add leaves no cluster files or key entries behind
```

(Duplicate entries within `ca_roots` are rejected by `autark8s check` via `topology-schema`, while `autark8s cluster add` and `autark8s cluster sync` deduplicate them identically to `trust.roots`.)

### 4. Private keys and non-certificate or malformed PEM/X.509 files in `ca_roots` are refused without leaking key material

```text
Scenario: Commands refuse private keys, non-certificate blocks, and malformed certificates without printing secret contents
  Given a project with a cluster whose autark8s.yaml declares an ACME DNS-01 issuer with ca_roots pointing to a file that contains a PEM private key, a non-CERTIFICATE PEM block, non-UTF-8 or malformed PEM content, or a CERTIFICATE block whose bytes are not a valid X.509 certificate
  When the adopter runs autark8s check, autark8s cluster add for a second cluster, or autark8s cluster sync <cluster> --files-only
  Then each command exits non-zero naming the offending file, and when the file holds a private key its key material appears nowhere in the command's output
```

(On a project with no cluster yet, `autark8s check` refuses private keys, non-`CERTIFICATE` PEM blocks, and non-UTF-8 or malformed PEM via `trust-roots`; inner X.509 certificate parsing runs on `autark8s cluster add`, `autark8s cluster sync`, and `autark8s check` once a cluster exists.)

### 5. Sharing an invalid list via YAML alias (`*roots`) never duplicates file-content errors

```text
Scenario: Aliased root lists report file-content problems once and missing files per setting
  Given a project whose autark8s.yaml sets trust.roots: &roots and certificates.issuers.<name>.acme.ca_roots: *roots
  When the shared list names an existing file with invalid PEM content or a symlink leaving the project, or names a file that does not exist, and the adopter runs autark8s check or autark8s cluster sync
  Then an existing file's content or symlink error is reported once rather than repeated for each alias, while for a missing file autark8s check names both trust.roots and certificates.issuers.<name>.acme.ca_roots
```

## Updating an existing project

### 6. `autark8s update` converges an older project's `autark8s.yaml` starter header without altering existing issuers

```text
Scenario: Updating an older project converges the autark8s.yaml starter header without migrating existing issuers
  Given a project initialized on an earlier release whose autark8s.yaml has the unmodified starter header comment and declares letsencrypt-dns01 without ca_roots
  When the adopter updates the project to v0.2.5 with autark8s update
  Then autark8s.yaml matches a project freshly initialized by v0.2.5's autark8s init, and any cluster's rendered ClusterIssuer for an issuer without ca_roots continues to omit spec.acme.caBundle
```

## Live certificate issuance

### 7. A live cluster issues a DNS-01 certificate from a private ACME CA (`step-ca`) with zero Kustomize patches

```text
Scenario: cert-manager trusts a private ACME server via ca_roots and issues a DNS-01 certificate with no Kustomize patch
  Given a live dev-platform namespace running step-ca and RFC 2136 DNS, and a cluster with RFC 2136 DNS writer credentials, trust.roots: &roots naming step-ca's root certificate PEM, an ACME DNS-01 issuer pointing at step-ca's HTTPS ACME directory with ca_roots: *roots, and no Kustomize patches in kubernetes/<cluster>/configs/kustomization.yaml
  When the synced project files are pushed, Flux reconciles the cluster, and a DNS-01 Certificate referencing that ClusterIssuer is applied for a name in the cluster's zone
  Then Flux reconciles infra-controllers and infra-configs to Ready=True, ClusterIssuer/<name> reaches Ready=True, and cert-manager issues a Ready=True Certificate whose TLS Secret certificate is signed by step-ca
```

## How they are shown

Standalone protected acceptance-test files are **not** written for this iteration, for two reasons:

1. **Single-line outcomes belong in the existing subject suites (`docs/contributing/test-writing-guide.md` §1–§2).** Every static scenario above reduces to a direct input/output assertion on rendered manifests, starter files, or refusal messages that the builder's unit and script tests state in one place. Adding a parallel acceptance bats task would duplicate those runs across suites instead of testing each behaviour once at the lowest layer that shows it.
2. **No path-level write guard protects test files from a builder branch.** Nothing in git hooks, worktree permissions, or required CI checks currently locks an acceptance-test path against edits by a builder worker. Instead, review checks the builder's tests and live proof directly against the approved text of Scenarios 1–7 above.

How each scenario is demonstrated:

- **Scenarios 1–5 (static rendering, schema, check, and CLI refusals):** `mise run unit:cli`, `mise run test mise-tasks/tests/manage-projects/check`, `mise run test mise-tasks/tests/manage-projects/inventory`, `mise run test mise-tasks/tests/manage-clusters/dns-components`, `mise run check`, and `scripts/check-fixture` (including `kubeconform -strict` validation of `ClusterIssuer` manifests with and without `spec.acme.caBundle`, sentinel-secret checks ensuring private-key bodies never appear in failure output, and aliased `*roots` fixtures; `autark8s check` reports all failing `trust.roots` and `ca_roots` settings in one pass, while `cluster sync` and `cluster add` fail deterministically on the first failing issuer in sorted name order).
- **What static fixture tests alone cannot show:**
  - **Scenario 6 (two-way starter convergence across real releases):** Unit tests exercise the `v0.2.5` update step in isolation, whereas `mise run update-journey` initializes a project with an actual earlier released `autark8s` binary and updates it to the checkout's build, proving zero file differences against a freshly initialized `autark8s init` project.
  - **Scenario 7 (live TLS trust, Flux variable substitution safety, and ACME DNS-01 issuance):** Static tests prove only the YAML and schema shape of `configs/generated/clusterissuers.yaml`. They cannot prove that Flux's `infra-configs` `postBuild` variable substitution leaves base64 `spec.acme.caBundle` intact, that `cert-manager` `v1.22.0` trusts a private ACME server's TLS certificate from `spec.acme.caBundle` alone without mounting `autark8s-trust-roots`, or that end-to-end DNS-01 challenge validation succeeds without Kustomize patches. A live run on `dev-platform` in an isolated namespace (`step-ca` + RFC 2136) demonstrates Scenario 7 and is recorded on `#147` with commit, commands, and status outputs.

## Not covered

- **Implicitly copying `trust.roots` into `ClusterIssuer.spec.acme.caBundle`:** `cert-manager` replaces its public system root pool whenever `caBundle` is set, which would break public ACME issuers such as Let's Encrypt on hybrid projects.
- **Mixing public WebPKI roots into `spec.acme.caBundle` (`include_public`):** `caBundle` authenticates one ACME server URL on one `ClusterIssuer`; excluding public CAs prevents WebPKI spoofing of internal ACME servers and avoids ~200 KB of root-bundle churn in tracked cluster manifests.
- **Mounting `autark8s-trust-roots` into `cert-manager` (`SSL_CERT_FILE`):** `trust-manager` depends on `cert-manager` for its webhook certificate, so mounting a `trust-manager` bundle into `cert-manager` deadlocks bootstrap.
- **Per-cluster issuer filtering, predefined `selfsigned` in `autark8s.yaml`, or changing shipped apps' default `letsencrypt-dns01` `issuerRef`:** tracked separately in #1508.
- **Existing `certificates.issuers` and `trust.roots` behaviours:** `acme.server` URL syntax, `ACME_EMAIL` substitution, solver generation, and `trust-manager` distribution of `trust.roots` to hosts, Talos nodes, and pods already have dedicated coverage and are not re-specified except where `ca_roots` interacts with them.
