Status: approved 2026-12-19

# 1. Release-matched dashboards in adopter Grafana

**Outcome:** A new or updated adopter project contains the dashboard files for its pinned platform release. Grafana syncs from that project repository, so sync does not depend on access to `a-h-i/autark8s`.

**Tracker:** [Issue #784](https://github.com/a-h-i/autark8s/issues/784)

## Files

- `dashboards/`: canonical platform dashboard JSON, unchanged as the source for maintainer Grafana.
- `cli/internal/project/starter/`, `cli/internal/project/starter.go`, and `cli/autark8s/cmd/init.go`: generated assets, init wiring, and the temporary refusal of a mismatched `--tools` release pin while #791 is pending.
- `cli/internal/update/dashboards.go`, `cli/internal/update/snapshots/v0.2.0/`, and `cli/internal/update/snapshot.go`: the `DashboardFiles` v0.2.0 update step and its release payload, including the v0.1.1 capacity merge base.
- `scripts/dashboard-assets`, `scripts/check.d/dashboard-assets.sh`, and `tests/scripts/check.bats`: current dashboard asset generation, drift check, and check fixtures.
- `examples/reference/kubernetes/observability/apps/lgtm/` and `fixture-projects/forgejo/kubernetes/observability/apps/lgtm/`: project-owned Pure Git overlay and host-specific network policy example.
- `examples/reference/dashboards/`: the dashboards shipped to and synced from the reference project.
- `docs/project/dashboards.md`, `docs/project/README.md`, `web-docs/nav.yaml`, `docs/runbooks/README.md`, `docs/capabilities/observability.md`, and `design/observability/observability.md`: adopter guidance and links; preserve the current route with `was`.
- `docs/releases/unreleased/dashboards.yaml`: adopter-facing v0.2.0 release note.
- `cli/internal/project/project_test.go`, `starter_test.go`, `cli/autark8s/cmd/init_test.go`, and `cli/internal/update/dashboards_test.go`, `snapshot_test.go`, `update_test.go`: starter source, mismatch refusal, snapshot, merge, retirement, and stop behavior.

## Steps

1. **Generate release assets from root `dashboards/`.** First add tests for the generated tree and init behavior, then create the files that `autark8s init` embeds at their existing paths, including `_folder.json`; reserve `dashboards/project/` for adopter-created dashboards. `scripts/dashboard-assets` generates the starter files, and `scripts/check.d/dashboard-assets.sh` fails when they drift from canonical JSON; test the check with a passing and a failing fixture in `tests/scripts/check.bats`. `TestInitWritesTheProjectFileAndEveryStarterFile` and a dashboard asset test assert init writes the full current tree, keeps a pre-existing file, and reports files it created. Release builds embed that release's assets; development builds embed assets from their source checkout. Neither reads files over the network. Until #791 removes `--tools`, init refuses a release pin different from `build.String()` before creating project files, with the instruction to run that release's CLI. If #791 has already removed the override when implementation starts, the guard and its test are unnecessary. Commit.
2. **Deliver the v0.2.0 dashboard changes through the update snapshot.** First add failing tests for missing dashboards, existing adopter files, and a changed dashboard merge; then add a `DashboardFiles` step in its own update file and register it in `snapshot.go`. For v0.1.1 to v0.2.0, add `hosts/disk-io.json`, merge the changed `hosts/capacity.json` from an embedded v0.1.1 base, and add any other missing files from the shipped set. Use existing three-way merge behavior so edits to capacity are combined or surfaced as a conflict. The step only addresses the known platform paths and never touches `dashboards/project/` or unknown files. Snapshot payloads are frozen and checked against current starter assets before v0.2.0 is released; later releases keep their snapshots immutable. `TestDashboardFilesAddsMissingFilesAndLeavesExistingFilesAlone`, capacity merge tests, and `TestEveryMergeHasABaseForEachReleaseBeforeItsVersion` cover additions, preservation, merges, and frozen bases; existing update stop/resume tests cover conflict resolution. v0.2.0 already registers `hostAlerts`; coordinate its one-line registry change with DNS iteration 3, and if that lands first, rebase and retain both steps. Commit.
3. **Configure project-side Git Sync for Pure Git.** Keep the base Grafana GitHub provider and egress. Add a reference-project HelmRelease patch that enables Pure Git alongside GitHub and a project-owned CiliumNetworkPolicy for the configured host. The project fixture check runs `scripts/check-fixture --only kustomize` to build the overlay. The reference project uses the same patch and policy shape; the fixture check exercises the project overlay and the base network policy remains unchanged. Commit.
4. **Move and extend adopter documentation.** Make the Project dashboard page the source for file ownership, release updates, and Git Sync setup. Absorb the connection steps from the current runbook; document GitHub as the default and Pure Git with its Smart HTTP v2, credentials, network policy and branch/manual PR behavior in tabbed sections. Add a Project index for its page list. Preserve the existing URL through `was`, remove the old runbook entry and update all links. The docs check validates routes and links. Commit.
5. **Update the reference project and release note.** Add the current platform dashboard set to `examples/reference` under the canonical paths, plus its `dashboards/project/` ownership convention in `examples/reference/README.md`. Advance its pin only through the normal v0.2.0 candidate/release update flow, then verify the resulting dashboard files and update behavior against the candidate. Keep the candidate proof in the release checklist so the reference updater's existing coverage gap is explicit. The generated asset check confirms the committed files match the canonical source. Describe what v0.2 adopters get and must configure. Commit.
6. **Prove the adopter-to-Grafana path live.** Starting from a project pinned at v0.1.1, update it to v0.2.0 and confirm `hosts/capacity.json` includes the release change and `hosts/disk-io.json` exists. Sync that repository to Grafana by GitHub and Pure Git; verify visible folder names match the current `Dashboards` hierarchy and `dashboards/project/` remains separate. Change one dashboard through the UI: GitHub creates a PR; Pure Git pushes a branch for the adopter to open as a PR/MR. Confirm the maintainer's existing repository sync still works. Record the live proof and commit.

## What could bite

- A pre-existing adopter file at a platform dashboard path is preserved by init and is never silently overwritten by update.
- Dashboard UI saves use Grafana's provider workflow; Pure Git creates a branch, and its Git host must support Git over HTTPS with Smart HTTP protocol v2. Grafana cannot create the host's PR/MR through its API-free Pure Git connection.
- Release-built init assets and development-tree assets must not drift from root dashboard JSON. CLI issue #791 supplies the running release to release builds and the checked-out tree to development builds.
- Project network policy must permit the chosen Git host from Grafana while retaining current base policy. The docs make host selection adopter-owned.
- Only files known to the platform update step are added or merged. Adopter files under `dashboards/project/` remain outside those operations.

## Where it will be described

- `design/observability/observability.md`: source and ownership of synced dashboards.
- `docs/project/dashboards.md`: project layout, release lifecycle and Grafana setup.
- `docs/capabilities/observability.md`: link to the Project page.
- `docs/releases/unreleased/dashboards.yaml`: v0.2.0 adopter action.

## Pull request

One pull request under #784, after coordinating the v0.2.0 `snapshot.go` registration with DNS iteration 3. If DNS lands first, rebase and retain both snapshot steps.

## Out of scope

Changing dashboard content, making external services air-gap-ready, replacing GitHub in the base Grafana policy, and dashboard sync from the platform repository.

## Decisions this plan makes

- Preserve the existing platform paths and reserve `dashboards/project/` for adopter dashboards.
- Embed assets matching the running CLI release and its source checkout for dev builds. Refuse mismatched release pins until #791 removes `--tools`; never fetch dashboards at runtime or add a dashboard version selector.
- Keep GitHub as the base default; another Git host is a project overlay with its own network policy.
- Treat a Pure Git UI save as a branch the adopter reviews and turns into a PR/MR on the host.
