# Iteration 3c: backups and snapshots reach a private store

Status: approved 2026-12-19

The lines this serves: [design.md](../design.md), "3c. Backups and snapshots reach a private store". Size: ordinary. One pull request.

## Read first

- [design/trusted-roots.md](../../../trusted-roots.md): how the bundle reaches a pod, and how `cluster sync` lists the callers in a layer.
- [decisions.md](../decisions.md): "The backups' namespace gets the bundle as a Secret too".
- `kubernetes/controllers/trust-roots/callers/` with `tests/scripts/trust-roots-component.bats`, and `cli/internal/entail/trust.go` with its tests.
- `kubernetes/controllers/openbao/snapshot-cronjob.yaml` and `kubernetes/apps/forgejo/db-postgres/objectstore.yaml`: the two callers.
- [docs/contributing/live-proofs.md](../../../../docs/contributing/live-proofs.md) and [dev-platform-tests.md](../../../../docs/contributing/dev-platform-tests.md).

## Files

| File                                                           | Responsible for                                                                                                                |
| -------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `kubernetes/controllers/trust-roots/callers/openbao-snapshot/` | the snapshot job's upload container mounts the bundle and its S3 client reads it                                               |
| `kubernetes/controllers/trust-roots/callers/postgres-backup/`  | each platform Postgres object store names the bundle's Secret as its endpoint CA                                               |
| `kubernetes/controllers/trust-roots/` (Bundle, HelmRelease)    | the bundle also written as a Secret, where a caller needs one, and trust-manager allowed to write that one Secret and no other |
| `cli/internal/entail/trust.go`                                 | `cluster sync` lists the callers in `controllers/kustomization.yaml` too, and takes the line out when the roots go             |
| tests, pages, release note                                     | below                                                                                                                          |

## Steps

1. **Find each setting** at the pinned versions, from the chart and source, and record it in the pull request: the Barman Cloud plugin's field for an endpoint CA (a Secret name and key); what trust-manager needs to write a Secret target (its chart values and RBAC) and how a Bundle limits the namespaces a target is written to; the variable the snapshot job's S3 client reads a CA file from.
2. **`cluster sync` lists the callers in the controllers layer.** While the project names a root, the cluster's `controllers/kustomization.yaml` has the callers under `components:`, as `apps/kustomization.yaml` has; without a root, neither. `--check` flags a cluster that lacks the line. The adopter's comments and order in the file survive. Go tests beside the apps ones; the fixture's file is written by sync, not by hand.
3. **The snapshot job.** With the callers listed, the upload container mounts the ConfigMap `autark8s-trust-roots` and its client reads `bundle.pem`; without, the CronJob renders as on main. The container that talks to OpenBao is not touched: that address is the cluster's own.
4. **The Secret.** The bundle is also a Secret, key `bundle.pem`, in the namespaces that need it, and trust-manager may write Secrets of that one name only. How the namespaces are chosen is step 1's finding; **ask the lead before fixing a name an adopter types** (a namespace label, the Secret's name). Default to propose: the Secret is named `autark8s-trust-roots`, like the ConfigMap.
5. **The Postgres backups.** With the callers listed, every `ObjectStore` the platform ships names that Secret as its endpoint CA; without, they render as on main. The patch targets the platform's stores by name and namespace; a database the platform adds later gets its target there, and an adopter's own store is not touched (the lead, 2026-12-19: a patch by kind would replace an `endpointCA` an adopter set).
6. **Removal.** When the roots go, sync removes the controllers line as well, and the Secret goes with the Bundle. The capability page's warning about an adopter's own mounts covers the Secret too.
7. **The pages:** `docs/capabilities/trusted-roots.md` (what trusts the roots; the Secret, for an adopter's own database) and `design/trusted-roots.md` (the Secret target and the controllers line). **The release note:** fold into the unreleased note of trusted roots; one feature, one release.
8. **The live proof,** under "Proven live:" with commands and results: the CLI part on a throwaway project (name a root, sync, see both layer files; drop it, sync, see `kubernetes/` as before). The manifests on a cluster under Cilium's default deny, against a dev platform namespace's S3 store behind its root: an OpenBao snapshot lands in the store; a Postgres base backup and a WAL segment land in the store; each fails with an unknown authority without the callers. Network policies for any new traffic are part of the proof.

## What could bite

- **trust-manager writing Secrets is new authority.** It is limited to the one name; a test or the render shows no wider rule. A finding that it cannot be limited comes to the lead before it is built.
- **The Secret's namespaces.** In every namespace it is simple and the content is public; limited to some, something must mark them. Step 4.
- **The upload image's client** may read the CA from a variable that also replaces its public roots; the bundle holds both, as for Loki.
- **The plugin reads the CA when the backup runs,** in a sidecar: an existing cluster may need its pods restarted to take it. The page says what to run, as for Mimir.
- **A JSON patch on a list** in the CronJob adds, never replaces: a cluster's own volumes and variables stay.
- **OpenBao must be unsealed and have a snapshot role** for the live run; iteration 3's route had no OpenBao.

## Where it will be described

`design/trusted-roots.md` and `docs/capabilities/trusted-roots.md`. The plan's `design.md` and README lose what this iteration built, the README's row for 3b says merged, and this file goes when it merges.

## Out of scope

Sign-in, routes and Alloy (4); Flux and zot (5); an adopter's own databases beyond the page's lines.
