# Web layout

`nav.yaml` is the layout of the website's documentation. The site reads it at each release tag. It sets which pages the site shows, their order, their labels and their URLs.

`nav.schema.json` in this folder is its JSON Schema. It rejects unknown keys, so a typo fails.

The `web-docs` check keeps it true. It runs with `mise run check` (or `mise run check:web-docs`), and it fails when `nav.yaml` and the docs disagree.

## Where pages come from

- Pages are Markdown files under `docs/` and `design/`.
- A page that exists only on the website goes under `web-docs/`. It follows the same rules as a page in `docs/`, though `web-docs` and `docs-fences` currently scan only `docs/` and `design/`.
- A page's default label is its first `#` heading.
- The release notes in `docs/releases/` are not pages: `nav.yaml` excludes them. They are read on GitHub: the website's releases page links to each GitHub release, whose description links to or holds its notes.

## `nav.yaml`

```yaml
index: docs/quickstart.md
sections:
  - label: Quickstart
    pages:
      - page: docs/quickstart.md
        route: quickstart
  - label: Runbooks
    route: runbooks
    index: docs/runbooks/README.md
    pages:
      - docs/runbooks/create-a-cluster.md
      - page: docs/runbooks/add-an-app.md
        label: Add an app
        was: [runbooks/new-app]
      - glob: docs/runbooks/*.md
  - label: Architecture
    route: architecture
    pages:
      - design/bootstrap.md
      - group: Networking
        route: networking
        pages:
          - glob: design/networking/*.md
exclude:
  - docs/contributing/runbook-writing-guide.md
  - design/assets/**
```

### Keys

- `index`: the page the docs open on. It must be a page listed in the file, or a section's `index`.
- `sections`: the sections of the sidebar, in order.
  - `label`: the section's name in the sidebar.
  - `collapsed`: whether the section starts closed (`true`) or open (`false`). Omit it to use the website’s default.
  - `route`: one lowercase segment, the section's URL folder. A section without one has no folder.
  - `index`: a page shown at the section's own URL. Optional. A section with an `index` must have a `route`.
  - `pages`: what the section holds, in order.
- A page is a path, or a `page:` entry with these keys:
  - `page`: the path of the Markdown file.
  - `route`: the last part of its URL, one lowercase segment without `/`. The default is the file name without `.md`, in lower case. A `README.md`, in any case, takes its section's or group's route instead, so one in a section or group without a folder needs a `route`.
  - `label`: its name in the sidebar. The default is its first `#` heading.
  - `was`: URLs it used to have, as full routes, with no `/` at either end. The site redirects them here. [A page keeps its URLs inside a minor line](#a-page-keeps-its-urls-inside-a-minor-line).
- `glob`: adds every file the pattern matches, ordered by file name, at its own place in the list. It skips files listed before it or matched by `exclude`. A page listed after a glob that took its file is listed twice, which fails. `*` stays inside a folder. `**` crosses folders.
- `group`: a named set of pages in the sidebar.
  - `collapsed`: whether the group starts closed (`true`) or open (`false`). Omit it to use the website’s default.
  - `route`: a URL folder inside its section. Optional.
  - `index`: a page shown at the group's URL. Optional. A group with an `index` must have a `route`.
  - `pages`: its pages, as in a section.
- `exclude`: patterns for files that are deliberately not on the site. A `glob` never takes a file it matches. Same patterns as `glob`.

### Routes

- A page's route is its parent's route and its last part, joined with `/`. The parents are the section and the group.
- A section's or group's `index` takes the route of its parent.
- A file appears once. Two pages cannot share a route.
- A `was:` cannot be the route of a live page, and cannot be on two pages.

### A page keeps its URLs inside a minor line

The site holds one set of docs for each minor line, built from the line's newest patch. A patch that moves or removes a page breaks its URL, and alerts and the CLI link to those URLs. So when you move, rename or remove a page, put each URL it had in the `was:` of the page that now holds its content. Between minor lines nothing is needed.

The next release's line is the line of the highest `docs/releases/vX.Y.Z.md`. The check compares the tree with the highest release of that line that has both its `docs/releases/vX.Y.Z.md` in the tree and its tag. So a checkout is not held to a release newer than itself, and a patch made by cherry-picks counts once its notes are on `main`. A candidate's tag does not count. The check compares nothing, and says why, when:

- no release of the line has its tag yet, or the clone lacks its tags (`git fetch --tags`);
- a `Breaking` note in `docs/releases/unreleased/` makes the next release a new minor.

## The check

`mise run check:web-docs` fails, and prints each path, when:

- `nav.yaml` is missing, does not parse, or does not match the schema;
- a Markdown file under `docs/` or `design/` is neither listed, nor matched by a `glob`, nor matched by `exclude`;
- a page or an index listed in `nav.yaml` does not exist;
- a file is listed twice, or two pages have the same route;
- a `README.md` has no route;
- a `was:` is the route of a live page or is on two pages;
- a URL of the release it compares with is neither a route nor a `was:`;
- the top-level `index` is not a listed page;
- a `runbook_url` in `kubernetes/`, `cli/internal/component/starters/` or `examples/reference/` is not `https://autark8s.org/docs/latest/<route>/`, with or without an `#anchor`, for a page or index in `nav.yaml`.

When you add a doc, add it to `nav.yaml`, or add a pattern to `exclude`. A folder listed with a `glob` needs nothing.

## `components.yaml`

`components.yaml` names and places every component the reference clusters run. The architecture diagram in the README and the website's component strip both read it. `components.schema.json` is its JSON Schema, and rejects unknown keys.

```yaml
layers:
  - { id: apps, title: Apps, tool: { label: Flux, logo: flux/icon-color.svg } }
fixed:
  host: [{ label: AlmaLinux, logo: almalinux/icon-circle.svg }]
  node: [{ label: Talos Linux, logo: talos/logo.svg }]
logos:
  topolvm/logo.svg: { backing: light }
components:
  lgtm: { label: LGTM stack, layer: apps, logo: grafana/icon.svg }
  metrics-server: { label: metrics-server, layer: services, plumbing: true }
  gateway-api-crds: { hidden: true }
```

### Keys

- `layers`: the rows, top to bottom. `id` is `apps`, `services`, `node` or `host`. `tool` is what applies the row, with an optional `logo`.
- `fixed`: the parts of the `host` and `node` rows. Every host and every node has them, and no kustomization lists them.
- `logos`: how a logo file is drawn. `backing: light` puts a light tile under a dark logo in dark mode. `crop` shows part of the file.
- `components`: one entry per component id.
  - A shown component has a `label`, a `layer` (`apps` or `services`) and an optional `logo`, a path under `design/assets/`. Entries that share a label and a layer show as one.
  - `plumbing: true` marks plumbing: the work that keeps the cluster running. The diagram lists it by label in a muted line under the components of its `layer`.
  - `hidden: true` shows nothing. It needs no other key.

### Ids

A cluster's components are the ids found in `examples/reference/kubernetes/<cluster>/`:

- `controllers/`, `configs/` and `apps/` each have a `kustomization.yaml`. Each entry of its `resources:` and `components:` lists gives an id.
  - An entry that ends in `.yaml` or `.yml` is skipped.
  - A leading `./` is dropped.
  - A path with the segment `autark8s` followed by the segment `controllers`, `configs` or `apps` gives the segment after them: `../../autark8s/controllers/cilium` is `cilium`.
  - Any other entry gives its first segment: `platform-monitoring`, `zot`. An entry of `generated/`, which `autark8s cluster sync` writes, gives an id only by the first rule: a folder it made, such as `external-dns-main`, gives none.
  - An id that is empty, `.` or `..`, or holds `:` or `?`, is an error that names the entry: `cannot derive a component id from <entry>`.
- The `components:` of the Flux `Kustomization` in `<cluster>.autark8s.yaml` give their last segment, under the same error: `flux-system/image-automation` is `image-automation`.

### The check

`mise run check:diagrams` fails when:

- `components.yaml` does not match the schema;
- a cluster deploys an id with no entry, and the message names the id and the cluster;
- a logo file named in the catalogue is missing under `design/assets/`;
- a committed diagram differs from what `scripts/diagrams` generates.

It installs nothing: `mise run setup` installs the generator's npm package, and without it the check fails. The diagrams' colours are the brand tokens of [`@autark8s/brand`](https://www.npmjs.com/package/@autark8s/brand), at the version `scripts/diagrams/package.json` pins. A new version that changes a colour fails the check until you run `mise run diagrams` and commit the SVGs.

When you add a component to a cluster, add its entry here and run `mise run diagrams`.

## `flows/` and `flows.json`

`flows/` holds the day-two workflow scenarios rendered on the website's landing page, one YAML file per scenario. `flows.schema.json` is their JSON Schema (2020-12) and rejects unknown keys.

`mise run landing-flows` runs `cli/genflows`, which executes each scenario's command offline against a temporary copy of `examples/reference/` (with `mise.toml` removed and `AUTARK8S_PLATFORM` pointing at `kubernetes/`), captures the real stdout and Git diff, extracts the Kubernetes resources from the referenced manifests (without running `kustomize build` on uncreated `*.sops.yaml` starter secrets or fabricating live cluster stdout), and writes deterministic JSON to `flows.json`. A scenario may declare an optional `setup` block (`drivers` built from `adi/drivers/`, `yaml_merge` overrides, and prerequisite `files`) applied before the baseline commit so the diff shows only what the CLI command writes.

`mise run check:landing-flows` validates every file in `flows/` against `flows.schema.json` and fails if `flows.json` differs from what `cli/genflows` writes. `flows.json` is excluded from Prettier in `.prettierignore` and `tasks.toml`.
