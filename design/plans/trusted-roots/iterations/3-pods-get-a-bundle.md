# Iteration 3: pods get a bundle, and Loki reaches a private store

Status: approved 2026-12-18 (by the lead, in the maintainer's place)

The lines this serves: [design.md](../design.md), "3. Pods get a bundle, and logs reach a private store", and [outline.md](../outline.md). Size: large, so it was cut: this iteration brings the component and its first caller, Loki; iteration 3b brings the other four callers of a store. One pull request.

## Read first

- [design/settings-and-configuration.md](../../../settings-and-configuration.md): what a component is, where a patch lives, generated names.
- [docs/project/kubernetes.md](../../../../docs/project/kubernetes.md) and [docs/runbooks/add-an-app.md](../../../../docs/runbooks/add-an-app.md), "Pin the chart's version".
- [design/networking/network-policies.md](../../../networking/network-policies.md): default deny, and what a new pod needs.
- `cli/internal/entail/entail.go`: the files `cluster sync` derives, and how it adds and removes TopoLVM.
- The dev platform's [findings.md](../../dev-platform/findings.md), "Which callers add a root, and which replace their roots".

## Files

| File                                                         | Responsible for                                                                                                                                                                                                                                       |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cli/internal/project`                                       | `trust.roots` in the settings the CLI reads                                                                                                                                                                                                           |
| a new package in `cli/internal`, used by `entail`            | reading the listed files: the same refusals as the check and the topology module, and each certificate parsed as X.509                                                                                                                                |
| `cli/internal/entail`                                        | one derived file under the cluster's `controllers/generated/` holding the roots as a ConfigMap; the `trust-roots` part listed in the generated kustomization when the project names a root, and both gone when it names none; `--check` covering both |
| `kubernetes/controllers/trust-roots/`                        | trust-manager from its pinned chart, its CRDs as plain manifests, its namespace and network policies, the Bundle, and a `callers/` Component that lists every caller's patch                                                                          |
| `kubernetes/controllers/trust-roots/callers/loki/`           | Loki's patch: the bundle mounted, and its object store client told to read it                                                                                                                                                                         |
| `kubernetes/apps/lgtm/loki/`                                 | only what the patch needs to exist in the base, such as an empty list to add to                                                                                                                                                                       |
| `fixture-projects/forgejo/kubernetes/*/`                     | what `cluster sync` writes for a project with a root                                                                                                                                                                                                  |
| `web-docs/components.yaml`, `design/labelling-convention.md` | trust-manager's entry; the row of any new `autark8s.org/` key                                                                                                                                                                                         |
| docs and the release note                                    | below                                                                                                                                                                                                                                                 |

## Steps

1. **The CLI reads the roots.** Tests: two files give both certificates in order; no key gives none; a missing file, a path out of the project, a symlink out, a key block, a block that is not base64, and a block that is base64 but not a certificate each fail with the file's name. One table of bad files is shared with the test that holds the check and the inventory in step.
2. **`cluster sync` derives the roots file.** For a project with a root, the plan shows the new file and the generated kustomization listing the part; a second sync shows no change; `--check` fails when the file differs from the project's roots. For a project that dropped its root, the plan removes the file and the part, and says so as it does for TopoLVM. A project that never named one sees no change at all. Tests in `entail_test.go` for each.
3. **trust-manager.** The chart pinned, its own CRDs off and the CRDs as plain manifests in the same folder, its trust namespace its own, a policy for what it reaches. The check that builds every cluster folder passes with the Bundle's kind known to the schema check.
4. **The Bundle.** Its sources are the public roots and the derived ConfigMap; its target is a ConfigMap of one fixed name and key in every namespace. A build of the fixture shows it.
5. **Loki.** With the component, Loki's rendered values name the bundle's file for its object store and its pods mount the ConfigMap; without the component, Loki's rendered output is byte for byte what it is on main. A bats case for each.
6. **The fixture.** Every fixture cluster takes the part, written by `cluster sync`, not by hand; `cluster-files` and the image scan pass.
7. **The pages.** A new `docs/capabilities/trusted-roots.md`: what trusts the roots today and what does not yet; the setting's section in `docs/project/topology.md` gains pods; `design/trusted-roots.md` takes how the three readers and the bundle work, and the plan's `design.md` loses it; trust-manager in the component catalogue.
8. **The release note,** one file: a cluster whose project names a root gets trust-manager and the bundle at its next `cluster sync`, and Loki reads it.
9. **The live run,** by hand, output in the pull request: on a cluster of the pinned versions with the component, the bundle ConfigMap appears in a namespace made afterwards; Loki writes a chunk to an S3 store whose certificate the root signed; with the root taken away and synced, Loki's namespace loses nothing it needs to reach a public store. Say exactly what could not be shown and why.

## What could bite

- **Loki's client replaces its roots when given a CA file.** The bundle always holds the public roots too. Test: step 4 shows both sources.
- **The setting Loki's pinned chart and version take** is not confirmed. Find it in the pinned chart and Loki's source at that version before writing the patch; step 9 proves it.
- **A strategic-merge patch replaces whole lists.** Loki's base may already set extra volumes; add with a JSON patch to a list the base has. Test: step 5's "byte for byte without" and a case that the base's own mounts survive with.
- **Flux refuses a Bundle whose CRD the same layer has yet to install,** hence the plain CRDs. Step 9 is the only proof; say so if a fresh cluster was not started from nothing.
- **A pod can start before its namespace has the bundle** and then waits in creation until it appears. The page says so.
- **A generated ConfigMap's name gets a hash** that the Bundle's source does not follow. The derived file is a plain ConfigMap.
- **Text in a certificate file could hold `${`.** The derived ConfigMap is marked so Flux does not substitute in it.
- **The fixture and `examples/reference` are checked copies.** `examples/reference` names no root and must not change.
- **trust-manager's public roots come with its chart's image,** so a removed public CA reaches clusters only with a chart update. The page says so.

## Where it will be described

`docs/capabilities/trusted-roots.md`, `design/trusted-roots.md`, `docs/project/topology.md`, `docs/project/kubernetes.md` for the derived file, the component catalogue. The plan's `design.md` and README lose what this iteration built.

## Out of scope

Mimir, Tempo, the Postgres backups, the OpenBao snapshot job (iteration 3b); sign-in, routes and Alloy on a cluster (iteration 4); Flux and zot (iteration 5).

## Decisions this plan makes

1. **Iteration 3 is cut in two.** The component with Loki first, the other four callers after. Each is reviewable alone, and the first proves the mechanism on one caller before four more copy it.
2. **The roots file is per cluster,** under `controllers/generated/`, not shared under `kubernetes/settings/`: the generated folder is where `cluster sync` already adds and removes a part, and removal then needs no second place.
3. **trust-manager gets its own namespace** as its trust namespace, as every part here has one.
4. **The callers' patches are one Component folder inside the part,** with a subfolder per caller. This departs from "a patch lives in the subfolder of the component it changes": a caller's patch must come and go with the roots, not with the caller.
5. **The CLI's reader parses X.509;** the check and the other two readers do not.
