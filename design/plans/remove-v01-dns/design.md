Status: approved 2026-12-28

# Design: remove `v0.1` DNS manifests in `v0.3.0`

Outline: [outline.md](outline.md)

## Goals

- Remove `v0.1`'s provider-specific `external-dns` and `letsencrypt-dns01` manifests from `kubernetes/` while keeping the shared ADI bases (`controllers/external-dns/{kustomization.yaml,common,instance,provider/adi}` and `configs/letsencrypt-dns01/provider/adi`).
- Block any project with unmigrated `v0.1` DNS entries or an unmigrated `dns.tf` from crossing into `v0.3.0` during `autark8s update`, leaving multi-release updates committed cleanly at the last `v0.2` release rather than stranded on a half-applied update branch.
- Refuse `v0.1` DNS kustomization entries unconditionally in `cluster sync` and `autark8s check`, dropping the `v0.2` coexistence exemptions and the `v0.1`-only `dns-provider` check.
- Migrate `fixture-projects/{forgejo,small}` and `adi/bridge/live/cluster/configs/` off the removed `v0.1` manifests and settings, and prove both the `v0.1.0 -> v0.3.0` update stop and its continuation in `mise run update-journey`.

## Architecture

```mermaid
flowchart TD
  U["autark8s update targeting >= v0.3.0"] --> C{"Cluster has v0.1 DNS entries,<br/>or dns.tf + dns.infra.provider,<br/>or dns.tf + dns-vars.yaml setting DNS_DOMAIN/ACME_EMAIL?"}
  C -- "No" --> P["Apply v0.3.0 pinStep + steps"]
  C -- "Yes, v0.3.0 is first version to take (0 commits taken)" --> R["Refuse before verify or startBranch;<br/>name clusters + v0.2 runbook URL"]
  C -- "Yes, >= 1 earlier version committed in run" --> E["End update cleanly before v0.3.0 pending/pinStep;<br/>clear update state, name clusters + v0.2 runbook URL"]
  E --> M["Operator merges & deploys v0.2,<br/>follows v0.2 runbook, runs autark8s update again"]
  M --> P
```

- **Pre-release gate in `cli/internal/update/`:**
  - `v0.3.0`'s snapshot gains a pre-pin check evaluated at two points: in `Run` before `verify` and `startBranch` when `v0.3.0` is the first version in `steps`, and in `proceed` when `st.Pending == nil` before creating `st.Pending` or running `pinStep` for `v0.3.0` (reaching both direct runs and `Continue` after an earlier `v0.2.x` merge conflict, without re-gating a `v0.3.0` already pending).
  - It inspects every cluster in the project (the union of `topology/clusters/*.yaml`, `kubernetes/*`, and `tofu/clusters/*`) for three stateless file signs:
    1. `kubernetes/<cluster>/controllers/kustomization.yaml` lists `../../autark8s/controllers/external-dns` under `resources` or `../../autark8s/controllers/external-dns/provider/*` under `components`, or `kubernetes/<cluster>/configs/kustomization.yaml` lists `../../autark8s/configs/letsencrypt-dns01` under `resources` or `../../autark8s/configs/letsencrypt-dns01/provider/*` under `components`.
    2. `tofu/clusters/<cluster>/dns.tf` exists while `autark8s.yaml` states `dns.infra.provider`.
    3. `tofu/clusters/<cluster>/dns.tf` exists while `kubernetes/settings/dns-vars.yaml` still sets `DNS_DOMAIN` or `ACME_EMAIL`.
  - **Choice: end multi-version updates cleanly at the last `v0.2` commit (`DeployAlone`-style) rather than pausing in `.git/autark8s-update/` for `--continue`.** Moving off `v0.1` DNS requires merging `v0.2` to `main`, Flux reconciling the cluster to swap `external-dns`, and handing over ownership TXT records around that merge; an update held open on its branch cannot carry that workflow. When earlier versions were committed in the run, `update` finishes cleanly at the last `v0.2` commit (clearing `.git/autark8s-update/` and leaving core version raising for the subsequent `v0.3.0` run, as `DeployAlone` already does) and prints the affected clusters, `https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/`, and the way on for a project keeping its own `dns.tf` without `dns.infra.provider` (move `DNS_DOMAIN` and `ACME_EMAIL` out of `kubernetes/settings/dns-vars.yaml` into `autark8s.yaml`). When `v0.3.0` is the first version in the run (`0` versions committed), `update` refuses before verifying `v0.3.0` or creating a branch, returning a non-zero error with the same message. _Rejected:_ pausing with `Stop` / `--continue` (holds `.git/autark8s-update/` across merges and `cluster sync` commits on `main`), checking `st.From` (lost on a second `update` run starting from `v0.2.x`), and checking bare `dns-vars.yaml` existence (stops own-`dns.tf` projects keeping custom keys in `dns-vars.yaml`).
  - Remove the now-unreachable `legacyLEEntry` branch from `v0.3.0`'s `ClusterCertificateIssuers` step and its unit test.
- **Unconditional `v0.1` refusal in `cli/internal/entail/` and `cli/internal/check/`:**
  - `entail` always refuses `../../autark8s/controllers/external-dns`, `../../autark8s/controllers/external-dns/provider/*`, `../../autark8s/configs/letsencrypt-dns01`, and `../../autark8s/configs/letsencrypt-dns01/provider/*` in a cluster's own `controllers` and `configs` kustomizations, regardless of writer files or declared ACME issuers. Because `v0.3`'s `cluster sync` no longer runs alongside `v0.1` entries, the refusal tells a project that bypassed `autark8s update` to move the cluster on the last `v0.2` release following `https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/` (or remove the `v0.1` entries and sync with `--files-only`). `controllers/adi-bridge` remains refused when ACME solvers are active.
  - The `v0.2` coexistence exemptions (`refuseMissingACMEEmail`, `legacyListed` suppression of `WaitingACMEIssuers`, and gating `configs/letsencrypt-dns01` refusal on writer files or declared issuers) are removed.
  - **Choice: remove `cli/internal/check/home/check.d/dns-provider.sh` rather than keeping it.** `dns-provider` checked only that clusters listing `../../autark8s/controllers/external-dns` or `../../autark8s/configs/letsencrypt-dns01` also listed a provider Component; in `v0.3.0` its error message asks the operator to add a provider Component that no longer exists, whereas `cluster-files` (via `entail`) and `kustomize` reject the retired entries with `v0.3.0` guidance. _Rejected:_ keeping `dns-provider.sh` (gives contradictory advice to add removed `v0.1` provider Components).
- **Manifests, fixtures, live bridge test, and update journey:**
  - Delete `kubernetes/controllers/external-dns/provider/{azure-dns,route53}` and `kubernetes/configs/letsencrypt-dns01/{clusterissuer.yaml,kustomization.yaml,provider/azure-dns,provider/route53}`.
  - Update `adi/bridge/live/cluster/configs/` to carry a standalone `ClusterIssuer/letsencrypt-dns01` manifest beside `provider/adi` instead of patching the removed base (exercised live in CI by `ci/adi-live-bridge`).
  - Migrate `fixture-projects/forgejo` (`observability` and `production`) off `v0.1` DNS onto ADI: declare `git.example.com` under `dns.zones` (at `main`) and `production`'s `dns.app_zones` so Forgejo's hostname stays untouched while dropping the `v0.1` `HelmRelease/external-dns` `domainFilters` patch; remove `external-dns-{aws,azure}.sops.yaml`, `cert-manager-{route53,azure-dns}.sops.yaml`, and `kubernetes/settings/{dns-vars,azure-dns-vars}.yaml` (plus `fixture-projects/small/kubernetes/settings/azure-dns-vars.yaml`); add `dns-main.sops.yaml` and render `generated/` and `adi-bridge-tsig.sops.yaml`. Keep `autark8s-dns-route53` out of `fixture-projects/forgejo/mise.toml` so `tool.For` runs the checkout's own driver binary first on `PATH`, stamped from one shared version constant in `scripts/lib/lib.sh` across `scripts/check-fixture` and the three bats suites (`check`, `kubernetes-clusters`, `ingress-dns`, updating `#MISE sources` with `TRACED=1`).
  - Extend `cli/tests/updatejourney/` so when a leg's `update` ends cleanly at an intermediate release short of the leg's target, `arrive` runs the manual steps up to that intermediate release using `latest.cli` (matching the pinned `v0.2` release before `v0.1` entries are removed), commits them, and runs `update` again to reach the target (running any post-stop steps with `next.cli`). Assert that `"in one update"` from `v0.1.0` hits the `v0.2` stop with the `v0.2` runbook URL before reaching `v0.3.0`, while `"by way of <latest>"` reaches `v0.3.0` without seeing the stop.
- **Documentation, release note, and checklist:**
  - Once [#1727](https://github.com/a-h-i/autark8s/pull/1727) merges into `release/v0.2` (and `dnsRunbook` on `release/v0.2` is decided), delete `docs/runbooks/move-a-cluster-off-dns-tf.md` from `main`, remove its row from `docs/runbooks/README.md`, update `docs/project/{dns,opentofu}.md`, `design/dns.md`, `docs/contributing/{update-journey,release-flow}.md`, add the `v0.1 -> v0.3.0-rc.N` live check to [#1707](https://github.com/a-h-i/autark8s/issues/1707), and add a `Breaking` `cluster` release note in `docs/releases/unreleased/`.

## Iterations

### Iteration 1: Remove `v0.1` DNS manifests, gate `v0.3.0` updates, and drop the runbook on `main`

- **Outcome:** `v0.3.0` ships without `v0.1`'s DNS manifests or `docs/runbooks/move-a-cluster-off-dns-tf.md`; `autark8s update` stops projects with unmigrated `v0.1` DNS clusters at `v0.2` with the `v0.2` runbook link and advances cleanly once migrated; `cluster sync` and `autark8s check` unconditionally reject `v0.1` DNS entries.
- **Holds:** `kubernetes/` `v0.1` DNS manifest deletion; `adi/bridge/live/cluster/configs/` standalone issuer; `cli/internal/update/` `v0.3.0` pre-pin stop and `legacyLEEntry` cleanup; `cli/internal/entail/` unconditional refusal and `v0.2` runbook link; `dns-provider.sh` removal; `fixture-projects/{forgejo,small}` migration and stamped checkout driver builds; `cli/tests/updatejourney/` intermediate-stop continuation; adopter and contributor docs updates, `#1707` checklist line, and `Breaking` release note (closing `#968`).
- **Shown by:** `mise run -f update-journey` passes with 0 differences across both ways (proving the `"in one update"` stop at `v0.2`, manual migration via `latest.cli`, and second `update` to `v0.3.0`, and no stop on `"by way of <latest>"`), `scripts/check-fixture` and the updated script suites pass, and `ci/adi-live-bridge` exercises the standalone `ClusterIssuer` in a live `kind` cluster.
- **Watch:**
  - Do not delete `docs/runbooks/move-a-cluster-off-dns-tf.md` until [#1727](https://github.com/a-h-i/autark8s/pull/1727) is merged on `release/v0.2`.
  - Keep `autark8s-dns-route53` unpinned in `fixture-projects/forgejo/mise.toml` (`tool.For` prepends `mise env` `PATH`, which would otherwise shadow the checkout's compiled driver), and trace `#MISE sources` with `TRACED=1` on the touched bats suites.
  - Run intermediate manual steps in `updatejourney` with `latest.cli`, not `next.cli`: `02-state-the-domain.sh` calls `cluster sync --files-only` before `04-leave-the-old-entries.sh` removes `v0.1`'s entries.
  - Leave `cluster sync`'s `dns.tf` takeover untouched for `#1718`, and keep `ACME_EMAIL` in `cluster-vars.yaml` and `handSetVars` (`dns-vars.yaml` refusal) intact.

## Calls made without the user

1. Remove `cli/internal/check/home/check.d/dns-provider.sh` instead of keeping or rewriting it, because `cluster-files` (`entail`) and `kustomize` reject every `v0.1` DNS entry with `v0.3.0` guidance while `dns-provider`'s message points at deleted `v0.1` provider Components.
2. Keep `kubernetes/cluster/{infrastructure,apps}.yaml`'s `optional: true` `substituteFrom` references to `dns-vars` and `azure-dns-vars`, while deleting unused `azure-dns-vars.yaml` from `fixture-projects/{forgejo,small}`.
3. Remove unreachable `legacyLEEntry` handling from `v0.3.0`'s `ClusterCertificateIssuers` step and its unit test.
4. Declare `git.example.com` in `fixture-projects/forgejo` (`autark8s.yaml` `dns.zones` and `production.yaml` `dns.app_zones`) so Forgejo's manifests keep `git.example.com` without the `v0.1` `HelmRelease/external-dns` patch.
5. Mark the `v0.3.0` release note `component: Breaking` (`kind: cluster`), because `autark8s update` stops projects with `v0.1` DNS clusters for manual migration on `v0.2` (`docs/contributing/changes.md:38-42`).

## Left to the builder

- Exact `Snapshot` hook signature in `cli/internal/update/` for the pre-pin `v0.3.0` check and exact wording of the multi-cluster stop and `entail` refusal messages.
- Updating `mise-tasks/tests/manage-clusters/{dns-components,kubernetes-clusters,ingress-dns}`, `mise-tasks/tests/manage-projects/check`, `cli/internal/entail/domain_test.go`, and `cli/internal/update/cluster_certificate_issuers_test.go`, and recording the test replacement table in the pull request body per `docs/contributing/merging.md:16`.
