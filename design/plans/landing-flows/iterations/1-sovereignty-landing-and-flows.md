Status: approved 2026-12-19

# Iteration 1: Sovereignty landing page and CLI-generated non-ADI flows

**Design:** [design.md](../design.md) · **Outline:** [outline.md](../outline.md) · **Size:** Ordinary (paired PRs across `autark8s` and `autark8s.org`).

**Pages to read first:** `autark8s/web-docs/README.md`, `autark8s/docs/contributing/layout.md`, `autark8s/docs/contributing/test-writing-guide.md`, `autark8s.org/README.md`, and `autark8s.org/brand/tokens.css`.

## Shared contract: `web-docs/flows.json`

Both `cli/genflows` and `autark8s.org/scripts/content/flows.ts` share this JSON shape:

```json
{
  "version": 1,
  "flows": [
    {
      "id": "add-an-app",
      "label": "Add an app",
      "badge": "",
      "summary": "One sentence describing the task.",
      "cluster": "production",
      "steps": {
        "command": {
          "sentence": "One sentence describing the command.",
          "cmd": "autark8s cluster component add production app:zot",
          "stdout": "<verbatim CLI output>"
        },
        "diff": {
          "sentence": "One sentence describing what changed in Git.",
          "files": [{ "path": "kubernetes/production/apps/kustomization.yaml", "status": "M" }],
          "patch": "<unified diff + bounded excerpts of added files>"
        },
        "push": {
          "sentence": "One sentence on committing and pushing to main.",
          "cmd": "git add -A && git commit -m \"Add Zot to production\" && git push"
        },
        "cluster": {
          "sentence": "One sentence on what Flux reconciles from that commit.",
          "components": [{ "id": "zot", "label": "Zot registry", "layer": "apps" }],
          "resources": [
            { "kind": "Namespace", "name": "zot", "namespace": "" },
            { "kind": "HelmRelease", "name": "zot", "namespace": "zot" }
          ]
        }
      }
    }
  ]
}
```

- `web-docs/flows.schema.json` (JSON Schema 2020-12) validates each authored YAML in `web-docs/flows/*.yaml` (`order`, `id`, `label`, optional `badge`, `summary`, `cluster`, `args`, `sentences.{command,diff,push,cluster}`, `push_cmd`).
- `cli/genflows` writes `web-docs/flows.json` with `SetEscapeHTML(false)`, deterministic ordering (by scenario `order`, then `id`; files sorted by path; resources sorted by kind, namespace, name), and a trailing LF.

## Files

### In `autark8s`

- `web-docs/flows.schema.json` (new): JSON Schema 2020-12 for scenario files in `web-docs/flows/*.yaml`.
- `web-docs/flows/01-add-an-app.yaml` (new): scenario running `cluster component add production app:zot`.
- `web-docs/flows/02-add-a-component.yaml` (new): scenario running `cluster component add ci infra:cloudnative-pg`.
- `web-docs/flows.json` (new, generated): deterministic output committed for `autark8s.org` to read.
- `cli/genflows/` (new package inside `cli/`): `main.go`, `generate.go`, `resources.go`, `genflows_test.go` — copies `examples/reference/` into a temp git repo (dropping `mise.toml`), runs `cmd.New("@AUTARK8S_TAG@")` in-process with `AUTARK8S_PLATFORM=<repo>/kubernetes`, captures stdout + `git status`/`git diff` + added-file excerpts (bounded per file so `app:zot` stays scannable), extracts added Kubernetes resource kinds/names from `kubernetes/{apps,controllers,configs}/<id>/` + newly created starter YAML files + `web-docs/components.yaml`, and rejects empty diffs or non-zero CLI exits.
- `scripts/check.d/landing-flows.sh` (new): validates every `web-docs/flows/*.yaml` against `web-docs/flows.schema.json` with `jv`, runs `go run ./genflows --root .. --out <tmp>/flows.json`, and `cmp -s` compares against `web-docs/flows.json`.
- `tests/scripts/check.bats` (changed): adds Bats tests for `landing-flows` check (passes clean, fails on invalid scenario YAML, fails when `web-docs/flows.json` is stale).
- `mise.toml` & `.prettierignore` (changed): adds `[tasks.landing-flows]`; excludes `web-docs/flows.json` in `.prettierignore` and `format-json` `sources`.
- `web-docs/README.md` & `docs/contributing/layout.md` (changed): documents `web-docs/flows/` and `web-docs/flows.json`.

### In `autark8s.org` (draft PR until v0.2 ships)

- `scripts/content/flows.ts` & `scripts/content/flows.test.ts` (new): reads `web-docs/flows.json` from the latest ref (`{ absent: true } | { absent: false, flows }` matching `stack.ts`), validates required fields, and Shiki-highlights `cmd`, `stdout`, and `patch` at build time.
- `scripts/content/build.ts` & `scripts/content/build.test.ts` (changed): writes `src/generated/flows.json`; decouples `writeTopology` from `options.annotated` so `topology.json` always builds; removes `readStack` / `copyLogos` / `annotatedPaths` calls.
- `scripts/content/topology.ts` (changed): drops now-unused Shiki YAML highlighting of declared files (`files`/`html`) if nothing consumes it, keeping `clusters` and `hosts` for `Lose a host`.
- `src/components/react/LandingFlows.tsx` & `src/components/react/flows.css` (new): Option B accessible Flows island (feature tabs with arrow/Home/End keys + border underline, 4-step rail `One command` / `Your repo` / `Push` / `The cluster` with Prev/Next, plus `Lose a host` tab reusing `topology.json` + `failure.ts` interactive host-failure selector). Handles `flows.absent` gracefully on `v0.1.1` builds.
- `src/pages/index.astro` & `src/styles/marketing.css` (changed): Prototype B centered manifesto opener (_"Your servers. Your cloud. Your rules."_), primary CTA to `Quickstart` (until `/try/` ships), Flows island immediately below, _Why autark8s_ featuring Prototype A's Managed Cloud / DIY Bare Metal / autark8s trade-off contrast (no redundant 3 pillars), outcome-first _What you get_ (tech tucked as _How_), and combined _Cost model & Get started_.
- Removed dead landing-page code & tests: `src/components/Terminal.astro`, `src/data/terminal.ts`, `src/components/react/TopologyDiagram.tsx`, `src/components/react/RepoTree.tsx`, `src/data/repo-tree.ts`, `src/components/react/StackStrip.tsx`, `src/components/react/hostColumns.ts`, `src/components/react/useAnimatedSize.tsx`, `src/components/react/diagrams.css`, `scripts/content/stack.ts`, `scripts/content/stack.test.ts`, `tests/host-columns.test.ts`, `tests/animated-size.test.ts`.
- `tests/fixtures/make-repo.ts` (changed): drops `annotatedPaths` and `stack` fixture copies; adds a sample `web-docs/flows.json` in the `v0.2.0` fixture tag (leaving `v0.1.1` without it to test `{ absent: true }`).
- `tests/e2e/landing.spec.ts` & `tests/e2e/site.spec.ts` (changed): asserts on Prototype B hero, switching flow tabs by click and keyboard, stepping through the 4-step rail, clicking a host in `Lose a host` to see blast radius, mobile + light/dark rendering, and zero third-party requests.

## Steps (in build order)

1. **`autark8s` — Schema, scenarios, and `cli/genflows` with unit tests:**
   - Write `web-docs/flows.schema.json`, `web-docs/flows/01-add-an-app.yaml`, `web-docs/flows/02-add-a-component.yaml`, and `cli/genflows/`.
   - Unit tests (`cli/genflows/genflows_test.go`): assert deterministic JSON across two runs, real stdout capture from `cluster component add ci infra:cloudnative-pg` and `production app:zot`, non-empty diff + sorted file statuses, real extracted `HelmRelease`/`PrometheusRule`/`Namespace`/`NetworkPolicy` resources, error on empty diff (idempotent no-op), error on unknown command, and zero temp-path leakage.
   - Commit on the `autark8s` iteration branch.
2. **`autark8s` — Generated `web-docs/flows.json`, `mise` task, CI check, Bats tests, and docs:**
   - Add `mise run landing-flows`, exclude `web-docs/flows.json` in `.prettierignore` and `mise.toml`, generate and commit `web-docs/flows.json`.
   - Add `scripts/check.d/landing-flows.sh` + Bats tests in `tests/scripts/check.bats`.
   - Update `web-docs/README.md` and `docs/contributing/layout.md`.
   - Verify `mise run check-platform -- --only landing-flows`, `mise run check-platform -- --only format`, `mise run schema-lint`, `mise run test-go`, `bats tests/scripts/check.bats`. Commit.
3. **`autark8s.org` — Content pipeline (`flows.ts`, decoupled `topology.json`, dead `stack.ts` cleanup):**
   - Implement `scripts/content/flows.ts` + `flows.test.ts`, update `build.ts`, `build.test.ts`, `topology.ts`, and `tests/fixtures/make-repo.ts`.
   - Tests assert: `v0.1.1` without `web-docs/flows.json` emits `{ absent: true }`; `v0.2.0` / `main` emits `{ absent: false, flows: [...] }` with Shiki-highlighted HTML; malformed `web-docs/flows.json` throws; `topology.json` builds without `annotated`.
   - Verify `bun run test` and `AUTARK8S_REPO=../autark8s AUTARK8S_REFS=main bun run content`. Commit.
4. **`autark8s.org` — Prototype B landing page, Flows React island, dead-component cleanup, and e2e tests:**
   - Build `LandingFlows.tsx` + `flows.css` (following Modern Web Guidance for accessible tabs & reduced motion) and rewrite `src/pages/index.astro` + `src/styles/marketing.css`.
   - Remove the dead landing-page components/data/tests listed above.
   - Update `tests/e2e/landing.spec.ts` and `tests/e2e/site.spec.ts`.
   - Verify `bun run test`, `bun run lint`, `bun run format:check`, `bun run e2e`, and real-repo `AUTARK8S_REPO=../autark8s AUTARK8S_REFS=main bun run content && bun run build && bun run check:dist`.
   - Walk `work/demo/1/demo.md` in the local browser (`bun run preview`) in dark mode, light mode, and 390px mobile. Commit.

## What could bite

- **`examples/reference/mise.toml` in temp copy:** if not deleted before running CLI commands, `tool.For` calls `mise -C <tmp> env --json` and fails/hits the network. Test explicitly that `genflows` works with a temp copy whose original has `mise.toml`.
- **HTML escaping & Prettier:** Go's `json.Encoder` escapes `<`, `>`, `&` in diffs unless `SetEscapeHTML(false)` is set; `web-docs/flows.json` must be in `.prettierignore` and `!web-docs/flows.json` in `mise.toml` `format-json` `sources`. Test both `format` and `landing-flows` checks together.
- **Uncreated starter secrets (`app:zot`):** `starters/zot/kustomization.yaml` lists `./zot-sync-credentials.sops.yaml` which `component add` doesn't create; `resources.go` must parse YAML files directly (skipping missing `.sops.yaml` entries), never run `kustomize build` on an incomplete secret set.
- **Multi-document YAML files in `kubernetes/`:** platform manifests use `---` document separators; `resources.go` must decode every document in each YAML file using `yaml.NewDecoder` until `io.EOF`.
- **`site.yml` running against `v0.1.1` on the draft PR:** `flows.ts` must return `{ absent: true }` when `web-docs/flows.json` is absent, and `index.astro` must render cleanly (showing `Lose a host` or a clean fallback) so `bun run lint && bun run build && bun run check:dist` stay green in CI on `v0.1.1`.
- **Decoupling `writeTopology` in `build.ts`:** removing `annotated: annotatedPaths` without dropping `if (options.annotated)` would silently stop writing `topology.json`. Covered by `build.test.ts`.
- **Stale `autark8s.org` PR `#51`:** superseded once Iteration 1 removes `src/data/repo-tree.ts`.

## Pull requests

- **PR 1 (`autark8s`):** `cli/genflows/`, `web-docs/flows*`, `scripts/check.d/landing-flows.sh`, Bats tests, and doc updates (can merge to `main` as soon as reviewed, ahead of v0.2).
- **PR 2 (`autark8s.org`, draft until v0.2 ships):** `flows.ts`, Prototype B landing page, Flows UI, dead-code removal, and updated e2e tests.

## Where it will be described

- `autark8s/web-docs/README.md`: adds a `flows/` & `flows.json` section beside `nav.yaml` and `components.yaml`.
- `autark8s/docs/contributing/layout.md`: lists `cli/genflows/` and `web-docs/flows/`.

## Out of scope

- ADI DNS flow (Iteration 2, once `#760` + `#768` are both on `main`).
- Guided `/try/` page and `autark8s-dev` sandbox walkthrough (separate follow-up plan).
- Adopters section (stays omitted until an adopter consents).

## Decisions this plan makes

1. **In-process CLI execution (`cmd.New("@AUTARK8S_TAG@")`)** instead of shelling out to a compiled binary — faster, deterministic, and no extra build step in `check-platform`.
2. **4-step rail (`One command`, `Your repo`, `Push`, `The cluster`)** with the starting context kept in the flow summary header (matching `outline.md`'s 4-step demo moment and removing the skipped Step 01 tab).
3. **Bounded added-file excerpts in `diff`** (e.g. up to ~40 lines per newly created file with an omitted-lines indicator) so `app:zot`'s starter YAML files stay readable without bloating the card.
