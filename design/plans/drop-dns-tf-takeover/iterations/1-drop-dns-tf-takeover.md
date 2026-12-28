# Builder's plan: Drop `dns.tf` takeover from `cluster sync` (`#1718`)

Working plan for branch `feat/drop-dns-tf-takeover` against approved scenarios (`Status: approved 2026-12-28`). Removed before the PR is marked ready for review.

## Files

- `cli/internal/tofu/dns.go`: receive `DNSFileRel` moved from `dnsfile.go`.
- `cli/internal/tofu/providers.go`: receive `configExts` and `ConfigFile` moved from `dnsfile.go`; drop takeover-only `Stranded`, `(DNSFile).Stranded`, `eachKey`, `configAddress`, `requiredSources`, `(DNSFile).UnusedProviders`, and `leaving`/`dnsLeaves` parameters while keeping `FindUnusedProviders` unchanged in behaviour for `cli/internal/update/left_behind.go`.
- `cli/internal/tofu/state.go`: drop takeover-only `Held`, `InState`, `(DNSFile).InState`, `held`, `instanceID`, `Instance.ID`, and `stateResource.providers`; keep `parseState`, `stateResource`, `indexSuffix`, `stateInstance` (just `Address` so `host.go` stays untouched), `ErrLocked`, and `Root.StateRemove`.
- `cli/internal/tofu/state_test.go`: drop `held`/`instanceID` tests; keep `parseState`'s empty-state and secret-non-echo tests (`TestParseStateOfAnEmptyState`, `TestParseStateNeverRepeatsTheState`).
- Delete `cli/internal/tofu/dnsfile.go`, `cli/internal/tofu/dnsfile_test.go`, `cli/internal/tofu/testdata/`.
- `cli/internal/dns/cluster.go`: in `Read`, after `project.ReadDNS` and `topology.ReadCluster` and before `openAll`, refuse when `d.Infra.Provider != ""` and `tofu.DNSFileRel(root, cluster)` returns `ok == true`, naming `tofu/clusters/<cluster>/dns.tf`, `dns.infra.provider`, `entail.LegacyDNSRunbook` (`https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/`), `autark8s cluster tofu <cluster> -- state rm <address>`, deleting `tofu/clusters/<cluster>/dns.tf`, and unsetting `dns.infra.provider`.
- `cli/internal/dns/plan.go`: remove `noteOwnership` and its loop in `newPlan`; keep `diff` unmarked-record adoption, `newStep` pre-existing unmarked-zone note, `HeldBy`, `Print`, `Apply`, and `cleanup`.
- Delete `cli/internal/dns/ownership.go`, `cli/internal/dns/ownership_test.go`, `cli/internal/dns/takeover_test.go`, `cli/internal/dns/live_azure_takeover_test.go`, `cli/internal/dns/live_route53_test.go`, `cli/internal/dns/command_test.go`.
- `cli/internal/dns/dns_test.go`: remove `serveCLI()` from `TestMain`.
- Delete `cli/autark8s/cmd/cluster/takeover.go`.
- `cli/autark8s/cmd/cluster/sync.go`: remove `readTakeover`, `tk.preview`, `taking.do`, and `taking.found` branches; in `planDNS()`, call `plan = plan.HeldBy(rel)` when `!s.dns.MakesInfra()` and `tofu.DNSFileRel(s.env.Root(), s.cluster)` finds `dns.tf`; update `Long` help text to preserve unmarked-record adoption in the DNS paragraph and replace the takeover paragraph.
- Delete `cli/autark8s/cmd/cluster_sync_providers_test.go`.
- `cli/autark8s/cmd/cluster_sync_dns_test.go`: remove takeover-only tests; replace `TestSyncCheckAcceptsDNSTFBesideStatedDNS` with tests for Scenario 1 (dry run and `--apply` refusal before sops/driver/file writes/tofu), Scenario 2 (`--files-only` and `--check` refusal without writing files), Scenario 3 (existing no-`dns.infra.provider` tests verify app-zone DNS + OpenTofu plan + `dns.tf` untouched), and Scenario 4 (adopting matching unmarked record in unmarked zone without `v0.1` `external-dns` ownership note, planning OpenTofu in the same run).
- `.github/workflows/adi-live-route53.yaml` and `.github/workflows/dns-live-azure.yaml`: revert `#809` (`00995db0`)'s takeover-only additions while keeping `jdx/mise-action` version `2026.12.18`, `TestLive` in `adi-live-route53.yaml`, and `TestLiveAzure` (`-test.run '^TestLiveAzure$'`) in `dns-live-azure.yaml`.
- `docs/cli/autark8s.md`: regenerate via `mise run cli-docs`.
- `docs/project/dns.md`: `"writes or adopts"`, replace takeover bullet with refusal + own-`dns.tf` behaviour.
- `docs/project/opentofu.md`: replace takeover description in `## DNS` with refusal, `v0.2` runbook, `state rm` + delete `dns.tf` + removing any `dns.tf`-only provider from `versions.tf` and re-locking `.terraform.lock.hcl`.
- `design/dns.md`: rewrite sections 4 and 6 in present tense with no history.
- `design/research/dns-providers.md`: drop deleted live takeover test citations.
- `docs/releases/unreleased/drop-dns-tf-takeover.yaml`: `Breaking`, `kind: cli` note with `Title`, `body`, `Action`.

## Steps, in build order

1. Commit this builder's plan, push `feat/drop-dns-tf-takeover`, and open the draft PR (`Closes #1718`).
2. Add failing tests for Scenarios 1, 2, and 4 (and tighten Scenario 3) in `cli/autark8s/cmd/cluster_sync_dns_test.go`, and verify they fail for the right reasons before changing production code.
3. Move `DNSFileRel` and `ConfigFile`/`configExts`, add the refusal in `dns.Read`, remove `noteOwnership` and `ownership.go`, simplify `sync.go`, `providers.go`, `state.go`, delete `takeover.go`, `dnsfile.go`, `dnsfile_test.go`, `testdata/`, takeover-only tests, and update `state_test.go` and `dns_test.go`. Commit and push.
4. Revert takeover-only additions in `.github/workflows/adi-live-route53.yaml` and `.github/workflows/dns-live-azure.yaml`; regenerate `docs/cli/autark8s.md` via `mise run cli-docs`; update `docs/project/dns.md`, `docs/project/opentofu.md`, `design/dns.md`, `design/research/dns-providers.md`; add `docs/releases/unreleased/drop-dns-tf-takeover.yaml`. Commit and push.
5. Run all required checks and tests in the foreground (including two-way `update-journey` with `TMPDIR="$HOME/.cache/autark8s-tmp"`), and post the verification and `update-journey` proof on `#1718`.
6. Delete `design/plans/drop-dns-tf-takeover/` in the final graduation commit, push, verify `rg drop-dns-tf-takeover` matches only the release note file and `git status --short --ignored` is clean, update the PR description, and mark the PR ready for review (`gh pr ready`).

## What could bite

- `dns.tf` present alongside `dns.infra.provider` when the cluster has NO `dns.app_zones`: refused by `dns.Read` because the check runs whenever `d.Infra.Provider != ""`.
- `dns.tf` present with NO `dns.infra.provider`, WITH `dns.app_zones` at a provider: allowed; `dns.tf` and state untouched; `plan.HeldBy(rel)` prints `dns: no dns.infra.provider: tofu/clusters/<cluster>/dns.tf makes <api record>`; app-zone DNS and OpenTofu still planned.
- `host.go` relies on `parseState`, `stateResource`, `indexSuffix`, and `Root.StateRemove` in `state.go`. Keeping `stateInstance{Address string}` leaves `host.go` unchanged.
- `update/left_behind.go` relies on `tofu.FindUnusedProviders` which uses `ConfigFile`; moving `ConfigFile` + `configExts` to `providers.go` keeps `v0.2.1` update snapshot intact.
- `sync.go` help text previously mentioned unmarked-record adoption only inside the takeover paragraph; keeping it in the DNS paragraph avoids losing documented behaviour.
- `design/plans/shell-completion/findings.md` and `docs/runbooks/update-a-project.md` belong to unrelated open PRs; leave untouched.
- `SIGHUP` ignored in Orca worker shells breaks `TestSyncCleansUpOnHangup`; run `mise run unit:cli` with `SIGHUP` reset to `SIG_DFL`.

## Where it will be described

- `docs/cli/autark8s.md` (via `mise run cli-docs` from `cli/autark8s/cmd/cluster/sync.go`)
- `docs/project/dns.md`
- `docs/project/opentofu.md`
- `design/dns.md` (sections 4 and 6)
- `design/research/dns-providers.md`
- `docs/releases/unreleased/drop-dns-tf-takeover.yaml`

## Choices this plan makes

- Keep `type stateInstance struct { Address string }` (unexported) in `cli/internal/tofu/state.go` instead of changing `res.instances` to `[]string` so `cli/internal/tofu/host.go` needs no edit.
- Reuse `entail.LegacyDNSRunbook` in `cli/internal/dns/cluster.go` rather than duplicating the URL string (matching `v030_dns_gate.go` and `entail/dns.go`).
- Assert the new refusal message directly in `cli/autark8s/cmd/cluster_sync_dns_test.go` (covering `sync`, `sync --apply`, `sync --files-only`, `sync --check`) and verify `autark8s check` (`cluster-files`) via `mise run test mise-tasks/tests/manage-projects/check`.
