# Landing flows: findings

Verified facts from `autark8s` and `autark8s.org` that [design.md](design.md) rests on.

- **CLI generator and CI check conventions in `autark8s`:**
  - Generators that depend on the CLI live inside `cli/` (`cli/gendocs/main.go:16-28`, `mise.toml:117-121`, `scripts/check.d/cli-docs.sh:5-21`), avoiding a separate Go module and gaining automatic coverage in `lint-go`, `test-go`, and `.github/workflows/go-unit.yaml:8-17`.
  - Platform checks run via `mise run check-platform -- --only <name>` (`mise.toml:55-58`); `autark8s-check` was removed in v0.2 (`docs/releases/unreleased/check-doctor-capacity-commands.yaml:15`). Every check in `scripts/check.d/` requires tests in `tests/scripts/check.bats` (`AGENTS.md:36`).
  - `mise.toml:176-179` (`format-json`) and `scripts/check.d/format.sh:64-73` run Prettier (`printWidth: 120`) on all `**/*.json` not excluded in `.prettierignore` and `mise.toml`. Generated artifacts (`docs/cli/autark8s.md`, `docs/reference/playbooks/`) are excluded in `.prettierignore:16-23`.
  - `mise.toml:67` (`schema-lint`) automatically validates every `web-docs/*.schema.json` (JSON Schema 2020-12).
  - `scripts/check.d/web-docs.sh:74` scans only `docs/` and `design/` Markdown plus `web-docs/nav.yaml`, so `web-docs/flows/*.yaml` and `web-docs/flows.json` do not conflict with it.
- **Offline execution traps on a temp copy of `examples/reference/`:**
  - `tool.For(root)` (`cli/internal/tool/tool.go:28-55`) runs `mise -C <root> env --json` whenever `mise.toml` exists; `examples/reference/mise.toml:3-4` includes a remote `v0.1.1` git URL and temp paths are untrusted. Dropping `mise.toml` in the temp copy makes `tool.For` fall back to `os.Environ()` (`tool.go:30-32`).
  - `platform.Dir` (`cli/internal/platform/platform.go:62-97`) pulls `v0.1.1` from `ghcr.io` unless `AUTARK8S_PLATFORM=<repo>/kubernetes` is set.
  - `kustomize.sh`, `lb-pools.sh`, and `tofu-validate.sh` hit the network on a cold cache (`cli/internal/check/home/check.d/`), so `autark8s check` cannot be run unfiltered offline in CI.
- **Current `examples/reference/` state:**
  - `autark8s cluster component add` is a no-op when a cluster already has the component (`docs/cli/autark8s.md:390`).
  - `production` already runs `forgejo`, `valkey`, `cloudnative-pg`, `envoy-gateway`, `external-secrets`, `openbao`, and `image-automation` (`examples/reference/kubernetes/production/`). It does **not** have `app:zot` or `app:buildkit`.
  - `ci` runs `actions-runner-controller`, `arc-runners`, `zot`, `buildkit` (`examples/reference/kubernetes/ci/`). It does **not** have `infra:cloudnative-pg`, `infra:envoy-gateway`, or `infra:openbao`.
  - `app:zot` (`cli/internal/component/apps.go:75-87`) has no prerequisites, but its starter `kustomization.yaml:7` references `./zot-sync-credentials.sops.yaml` which `component add` does not create (causing `kustomize build` to fail until the secret is created). `app:buildkit` (`apps.go:63-73`) and `infra:cloudnative-pg` (`cloudnative_pg.go:8-15`) require no secrets.
  - `web-docs/components.yaml:24-62` holds only `{ label, layer, logo, plumbing, hidden }`—not Kubernetes resource kinds, routes, policies, or alerts; those live in the YAML manifests under `kubernetes/{apps,controllers,configs}/<id>/` and `cli/internal/component/starters/<id>/`.
- **ADI state:**
  - ADI iteration 1 (schema, SDK, drivers, bridge) is merged; iteration 2 (`cluster sync` reconciling DNS and rendering `controllers/generated/` for ADI) is in open PRs `#760` and `#768` (`design/plans/dns-drivers/README.md:214-220`).
- **Current `autark8s.org` build and landing page:**
  - `.github/workflows/site.yml:39-56` builds every PR against published GitHub releases of `a-h-i/autark8s` (currently `v0.1.1`, which has no `web-docs/flows.json`) before running `lint`, `build`, and `check:dist`. `scripts/content/stack.ts:151-153` establishes the `{ absent: true }` pattern for data absent in older releases.
  - `scripts/content/topology.ts:90-147` and `scripts/content/failure.ts:15-42` already parse `examples/reference/topology/` and compute deterministic host-loss impact (`failureLine`) and cluster isolation notes (`clusterNote`).
  - `scripts/content/build.ts:203-208` currently guards `writeTopology` behind `if (options.annotated)`, and `tests/fixtures/make-repo.ts:3,127` + `scripts/content/build.test.ts:271-288` import `annotatedPaths` from `src/data/repo-tree.ts`.
  - `src/data/terminal.ts` is hand-written and already stale for v0.2 (`autark8s add host`, `autark8s-host-luks-init`).
  - `stack.json`, `public/stack-logos/`, `TopologyDiagram.tsx`, `RepoTree.tsx`, `StackStrip.tsx`, `hostColumns.ts`, and `useAnimatedSize.tsx` are used only by `src/pages/index.astro` (and `tests/e2e/site.spec.ts:30` clicks a `Clusters` button from `TopologyDiagram.tsx`).
- **Dev platform (`/try/`) state:**
  - `autark8s-dev` supports Linux x86-64 with KVM (`dev-platform/README.md:14-64`), and `tests/e2e/run:6-18` proves local services against `fixture-projects/small`; no adopter-facing minimal-cluster walkthrough has been written or live-proven yet.
