Status: approved 2026-12-28

# Outline: remove `v0.1` DNS manifests in `v0.3.0`

## Outcome

`v0.3.0` ships without `v0.1`'s DNS manifests and without `docs/runbooks/move-a-cluster-off-dns-tf.md` on `main`, and `autark8s update` stops a project before writing anything for `v0.3.0` when any cluster still uses `v0.1`'s DNS entries or has an unmigrated `dns.tf`, naming the clusters and linking `https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/`. Once the clusters are moved on `v0.2`, running `autark8s update` again advances the project to `v0.3.0`.

## Why

- `v0.2` kept `v0.1`'s `external-dns` and `letsencrypt-dns01` manifests beside ADI so adopters could move one cluster at a time (`design/dns.md:67`, [#968](https://github.com/a-h-i/autark8s/issues/968)).
- Keeping them into `v0.3.0` preserves dead manifests and legacy `v0.1` branches in `cli/internal/entail/` that complicate per-cluster issuer selection ([#1714](https://github.com/a-h-i/autark8s/issues/1714)).
- Only `v0.1` wrote `dns.tf` and the old DNS entries, so `docs/runbooks/move-a-cluster-off-dns-tf.md` applies only to projects still on `v0.2`; removing it on `main` (after [#1716](https://github.com/a-h-i/autark8s/pull/1716) lands on `release/v0.2` via [#1727](https://github.com/a-h-i/autark8s/pull/1727)) keeps `v0.3` docs free of `v0.1`-only procedures while `v0.2`'s published docs keep the full runbook.

## Scope and limits

- **Manifests removed:** `kubernetes/controllers/external-dns/provider/{azure-dns,route53}` and, in `kubernetes/configs/letsencrypt-dns01/`, everything except `provider/adi/` (which stays in use for the ADI egress network policy).
- **Update gate before `v0.3.0`:** triggers when any cluster still lists `v0.1`'s DNS entries in its own `controllers` or `configs` kustomization, or still has `tofu/clusters/<cluster>/dns.tf` while `autark8s.yaml` states `dns.infra.provider` or while `kubernetes/settings/dns-vars.yaml` still sets `DNS_DOMAIN` or `ACME_EMAIL`. A project with none of these never sees the stop.
- **Runbook removal gate:** remove `docs/runbooks/move-a-cluster-off-dns-tf.md` from `main` (and repoint or remove links to it) only after [#1727](https://github.com/a-h-i/autark8s/pull/1727) merges into `release/v0.2`.
- **Out of scope here:** removing `dns.tf` takeover from `cluster sync` ([#1718](https://github.com/a-h-i/autark8s/issues/1718), its own pull request after `#968`), and shipped apps using the cluster's chosen issuer ([#1714](https://github.com/a-h-i/autark8s/issues/1714)).
