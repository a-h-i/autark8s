# Decisions: remove `v0.1` DNS manifests

## Update stop at `v0.3.0`

### Stop before `v0.3.0` changes any file, linking the `v0.2` runbook

- **Decided (maintainer, 2026-12-28):** `autark8s update` stops before writing anything for `v0.3.0` when a cluster still uses `v0.1`'s DNS entries or has an unmigrated `dns.tf`, naming the clusters and linking `https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/`.
- **Why:** updating anyway leaves clusters referencing manifests `v0.3.0` no longer ships, and `v0.3.0` also drops `dns.tf` takeover ([#1718](https://github.com/a-h-i/autark8s/issues/1718)).
- **Rejected:** updating to `v0.3.0` with a warning ([#968](https://github.com/a-h-i/autark8s/issues/968#issuecomment-8150485788)).

### End multi-release updates cleanly at the last `v0.2` release (`DeployAlone`-style)

- **Decided (tech lead + line lead, 2026-12-28):** when `autark8s update` from `v0.1.x` has committed `v0.2` releases and hits the `v0.3.0` DNS gate, it finishes the run cleanly at the last `v0.2` commit (removing `.git/autark8s-update/`) instead of holding the update stopped for `--continue`; when already on `v0.2.x` (`0` commits taken), it refuses before creating a branch.
- **Why:** moving off `v0.1` DNS requires merging `v0.2` to `main`, Flux reconciling to replace `external-dns`, and handing over ownership TXT records around that merge, which cannot happen inside an unmerged `--continue` update branch.
- **Rejected:** holding `.git/autark8s-update/` open for `autark8s update --continue`.

### Detect unmigrated `v0.1` `dns.tf` via `dns.infra.provider` or `DNS_DOMAIN`/`ACME_EMAIL` in `dns-vars.yaml`

- **Decided (tech lead + line lead, 2026-12-28):** `tofu/clusters/<cluster>/dns.tf` triggers the `v0.3.0` stop when `autark8s.yaml` states `dns.infra.provider` or when `kubernetes/settings/dns-vars.yaml` still sets `DNS_DOMAIN` or `ACME_EMAIL`.
- **Why:** checking the `v0.1` keys in `dns-vars.yaml` beside `dns.tf` is stateless across separate `autark8s update` runs and lets a project keeping its own `dns.tf` without `dns.infra.provider` pass once `DNS_DOMAIN` and `ACME_EMAIL` move to `autark8s.yaml`, even if it keeps `dns-vars.yaml` for custom variables.
- **Rejected:** checking `st.From` (`v0.1.x`), which a second `autark8s update` started from `v0.2.x` no longer knows; checking bare `dns-vars.yaml` file existence, which stops own-`dns.tf` projects keeping custom keys in `dns-vars.yaml`.

## Documentation

### Remove `docs/runbooks/move-a-cluster-off-dns-tf.md` from `main` after `release/v0.2` backport

- **Decided (maintainer + tech lead, 2026-12-28):** remove `docs/runbooks/move-a-cluster-off-dns-tf.md` from `main` once [#1716](https://github.com/a-h-i/autark8s/pull/1716) is backported to `release/v0.2` ([#1727](https://github.com/a-h-i/autark8s/pull/1727)), and link `https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/` from `update` and `entail`.
- **Why:** `v0.2.0` and later write no `dns.tf` and none of `v0.1`'s DNS entries, and every `v0.1` project moves off them on `v0.2` before taking `v0.3.0`.
- **Rejected:** keeping a `v0.1`-only migration runbook in `v0.3` docs.
