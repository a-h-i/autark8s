# Iteration 3b: metrics and traces reach a private store

Status: approved 2026-12-18

The lines this serves: [design.md](../design.md), "3b. Metrics and traces reach a private store". Size: small to ordinary. One pull request.

## Read first

- [design/trusted-roots.md](../../../trusted-roots.md): how the bundle reaches a pod, and how a caller's patch is listed.
- `kubernetes/controllers/trust-roots/callers/loki/`: the caller this iteration copies, and `tests/scripts/trust-roots-component.bats`.
- [docs/capabilities/trusted-roots.md](../../../../docs/capabilities/trusted-roots.md): what trusts the roots today.
- [docs/contributing/live-proofs.md](../../../../docs/contributing/live-proofs.md).

## Files

| File                                                            | Responsible for                                                                                                    |
| --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `kubernetes/controllers/trust-roots/callers/mimir/`             | Mimir's patch: the bundle mounted in every pod that reaches the store, and its object store client told to read it |
| `kubernetes/controllers/trust-roots/callers/tempo/`             | the same for Tempo                                                                                                 |
| `kubernetes/controllers/trust-roots/callers/kustomization.yaml` | listing both                                                                                                       |
| `kubernetes/apps/lgtm/mimir/`, `tempo/`                         | only what a patch needs to exist in the base, such as an empty list to add to                                      |
| tests, pages, release note                                      | below                                                                                                              |

## Steps

1. **Find each setting** in the pinned chart and the pinned version's source: the key that gives the object store client a CA file, for every storage block the base sets (Mimir has more than one), and which pods read the store. Record the answer in the pull request.
2. **Mimir.** With the callers listed, Mimir's rendered values name the bundle's file for every storage block, and each pod that reaches the store mounts the ConfigMap `autark8s-trust-roots`. Without, Mimir's rendered output is what it is on main. A cluster's own keys beside the CA setting survive. A bats case for each, beside Loki's.
3. **Tempo.** The same three cases.
4. **A cluster that already took the component gets both patches** with no change to its own files: the fixture's files do not change in this pull request, and `cluster sync --check` passes on it.
5. **The pages.** The capability page's list of what trusts the roots; nothing else.
6. **The release note,** one file: Mimir and Tempo read the bundle on a cluster whose project names a root.
7. **The live proof,** under "Proven live:": a cluster with the component, against a dev platform namespace's S3 store behind its root. Mimir uploads a block and Tempo writes a trace's block to it, each seen as an object in the store; a pod of each without the patch fails with an unknown authority. Under Cilium's default deny, as iteration 3's proof ran.

## What could bite

- **Mimir has several storage blocks** that may each need the setting; one missed block fails only when that part writes. Step 1 lists them; step 7 names which wrote.
- **Some of Mimir's pods never reach the store** and need no mount. Mount where needed, and say which.
- **A block reaches the store only after its flush interval.** The live run shortens it or waits, and says which.
- **A merge patch on a map keeps a cluster's other keys; on a list it replaces.** Loki's fix in iteration 3 is the model.
- **Tempo's chart may take the CA setting under a different key than Loki's and Mimir's.** Step 1.

## Where it will be described

`docs/capabilities/trusted-roots.md`. The plan's `design.md` and README lose what this iteration built; the README's table also gets iteration 3's merged state, and the plans of merged iterations go, as [the conventions](../../../../CONTRIBUTING.md#from-idea-to-merged) say.

## Out of scope

The Postgres backups and the OpenBao snapshot job (iteration 3c); sign-in, routes and Alloy (4); Flux and zot (5).
