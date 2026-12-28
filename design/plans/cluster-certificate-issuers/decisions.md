# Per-cluster certificate issuers: decisions

The decisions in force. A changed decision is edited in place.

## Release snapshot target

### Register `"v0.3.0"` in `cli/internal/update/snapshot.go` (and move `acmeCARootsHeader` from `"v0.2.5"` to `"v0.3.0"`)

- **Decided (Ahmed, 2026-12-28):** Register `#1508`'s `autark8s update` migration step and `tests/update-journey/make/v0.3.0` under `"v0.3.0"`, and move `acmeCARootsHeader` (from `#1635`) from `"v0.2.5"` to `"v0.3.0"` in `cli/internal/update/snapshot.go` (removing `"v0.2.5"`).
- **Why:** `main` already carries a breaking change (`docs/releases/unreleased/external-secrets-3.yaml`) and `origin/release/v0.2` has diverged onto cherry-picks, making `main`'s next release `v0.3.0`. Per `docs/contributing/release-flow.md` §6, any step registered under `"v0.2.5"` on `main` without being cherry-picked to `release/v0.2` before `v0.2.5` is tagged would be skipped for projects updating via `v0.2.5` to `v0.3.0`, and neither `#1635` nor `#1508` is backported to `release/v0.2`.
- **Rejected:** Keeping `"v0.2.5"` on `main` without cherry-picking `#1635` and `#1508` to `release/v0.2`.

## Topology field and defaults

### `certificates.issuers` list in `topology/clusters/<cluster>.yaml`, with predefined `selfsigned`

- **Decided (Ahmed, 2026-12-28):** Each cluster's `topology/clusters/<cluster>.yaml` takes an optional `certificates` mapping with `issuers: [<name>, ...]` (`uniqueItems: true`; omitted `certificates` or `issuers: []` means zero `ClusterIssuer`s). Every listed name must either be `"selfsigned"` or match a key in `autark8s.yaml`'s `certificates.issuers`.
- **Why:** Mirrors `autark8s.yaml`'s `certificates.issuers` namespace and `cluster.schema.json`'s `telemetry: { signals: [...] }` shape (`cli/internal/check/home/share/schemas/cluster.schema.json:40-53`), leaving `certificates:` open for future per-cluster settings while keeping `selfsigned` out of `autark8s.yaml` (where `spec: { selfSigned: {} }` has no project-level settings).
- **Rejected:** Flat top-level `issuers:` in `cluster.yaml` (ambiguous with OIDC issuer settings and closes off sibling `certificates.*` settings); declaring `selfsigned: {}` in `autark8s.yaml` (carries no parameters); keeping `infra:cert-manager:selfsigned` in `cluster component add` (splits `ClusterIssuer` configuration across two mechanisms).

### `autark8s cluster add` seeds `certificates.issuers` from `autark8s.yaml` (Option A)

- **Decided (Ahmed, 2026-12-28):** `autark8s cluster add` populates `certificates.issuers` in the new cluster's `topology/clusters/<name>.yaml` with the ACME issuer names declared in `autark8s.yaml` in sorted order, and omits `certificates` when `autark8s.yaml` declares no `certificates.issuers`.
- **Why:** Matches `telemetry.signals` in `cli/internal/project/cluster.yaml.tmpl:13-15`, keeping the single-cluster and quickstart workflow working without an extra manual topology edit before shipped apps (`forgejo`, `lgtm`, `radar`) can issue certificates, while internal clusters (`ci`) simply change the list to `[selfsigned]` or `[]`.
- **Rejected:** Leaving `certificates` omitted on `cluster add` (Option B: forces a manual YAML edit on every new app cluster and in `docs/quickstart.md`).

### Opted-in ACME issuers wait quietly until a DNS writer exists; `cert-manager` stays in base controllers

- **Decided (Ahmed, 2026-12-28):** An opted-in ACME DNS-01 issuer renders only when the cluster has at least one written DNS provider (`controllers/dns-<provider>.sops.yaml`), waiting without failing when the writer file is missing (`p.Unwritten` names each missing DNS writer file, and `cluster sync` names opted-in ACME issuers when the cluster has no DNS provider configured at all and does not list legacy `v0.1` `configs/letsencrypt-dns01`), while `selfsigned` renders regardless of DNS. `controllers/cert-manager` stays in every cluster's base controllers even when zero `ClusterIssuer`s are rendered.
- **Why:** `autark8s cluster add` runs before `dns.infra.provider` or `controllers/dns-<provider>.sops.yaml` exists (`tests/update-journey/make/v0.2.4:41-50`, `tests/e2e/init.sh:52-66`), so refusing an opted-in ACME issuer without a writer would break `cluster add` / `cluster sync` before DNS credentials are created. Keeping `cert-manager` in base controllers preserves `trust-manager`, `cloudnative-pg`, and `topolvm`, which rely on namespace-scoped `Issuer`s (`kubernetes/controllers/{trust-roots,cloudnative-pg,topolvm}/helmrelease.yaml`).
- **Rejected:** Hard-failing `cluster sync` when a cluster lists an ACME issuer before its DNS writer exists; omitting `controllers/cert-manager` when `certificates.issuers` is empty; adding `autark8s cluster issuer add/remove/list` subcommands before the topology model ships.
