# Iteration 2: `cluster sync` makes a cluster's DNS

Status: approved 2026-12-18, with Ahmed's answers to the names below.

Serves [outline.md](../outline.md) and the README's "How it works". Decisions in force: "cluster sync learns DNS: the first version covers infra and app zones", "App zones are stated once for the project; clusters name them", "Capabilities: a required core, the rest optional with a fallback", "The bridge's names", "bridge.yaml is a hash-named ConfigMap", "Each driver runs as a sidecar serving gRPC on a Unix socket".

**Done when:**

- `autark8s cluster sync <c>` shows, by provider, the zones, delegations, records and writers it would make, and each fallback it takes; `--apply` makes them before the OpenTofu plan. Run twice, the second run changes nothing.
- It never deletes a zone, and never writes or deletes a record without its marker. A wanted record that exists unmarked, or marked for another cluster, stops the run before anything is applied.
- `cluster sync --check` (so the `cluster-files` check) and the dry run refuse a topology that needs a capability the driver lacks with no fallback.
- `cluster sync` writes `controllers/generated/` with an external-dns per provider, each with its driver sidecar, the bridge's Deployment with a sidecar per provider, `bridge.yaml`, and the issuer's solvers; a writer credential a driver returns lands encrypted in `controllers/dns-<provider>.sops.yaml`.
- `project.schema.json` and `cluster.schema.json` hold the keys; the reference and fixture projects use them, with no `dns.tf`; `docs/` says how an adopter states DNS.
- Proven live (below), with 2a's Azure CI job green.

## Pull requests: two, stacked

- **2a, `a-h-i/adi-dns-2`: sync makes DNS at the providers.** Config, schema, drivers over exec, the reconcile, writers, the capability refusal, `cluster add` without `dns.tf`, the reference and fixture, docs. Usable alone: a cluster's zone, delegation, API record and app zones with no `dns.tf`.
- **2b, `a-h-i/adi-dns-2b`, stacked on 2a (`gh stack`), and on iteration 1 for the images:** sync renders the bridge, the TSIG secrets and the issuer. Usable: external-dns and DNS-01 for those zones.

Splitting by outcome, not layer: each is reviewable alone and 2b needs iteration 1's sidecar shape, which 2a doesn't.

## Names, decided (Ahmed, 2026-12-18)

1. **The cluster file's `dns`** becomes `{resolvers: {primary, secondary}, app_zones: [...], writers: {...}}`. The resolvers move under `dns.resolvers`; a v0.2.0 update step moves them in an adopter's cluster files, and the reference and fixture move too. The topology module reads `dns.resolvers`.
2. **Writers:** topology `dns.writers.<provider>: <principal>`. The operator makes the identity and states its credential in `dns-<provider>.sops.yaml`; sync only grants. No `writer-ensure` now.
3. **TSIG files:** `kubernetes/<c>/controllers/adi-bridge-tsig.sops.yaml` and `kubernetes/<c>/configs/adi-bridge-tsig.sops.yaml`.
4. **`kubernetes/<c>/configs/generated/`** for the issuer's solvers.
5. **Iteration 1's pod shape,** final at `6dda7158` on `a-h-i/adi-dns-1` ("The pod's shape"): emptyDir `adi-sockets` at `/run/adi`, every container user 65532, per provider a native sidecar `driver-<provider>` from `ghcr.io/a-h-i/autark8s/adi-driver-<driver>:X.Y.Z` serving `/run/adi/<provider>.sock`. Sync tags the image with the installed driver's `driver_version`. Credentials naming a file are not mounted in this iteration.

## How it works

- **The wanted state** comes from `autark8s.yaml`'s `dns`, the cluster's topology and each provider's `capabilities` (settings only, no credentials):
  - infra zone `<cluster>.<dns.infra.zone>` at `dns.infra.provider`, parent `dns.infra.zone`;
  - the API record: `api_hostname`, which must be below the infra zone, an A set of the public addresses of the hosts that run a control plane (what the cluster module's `dns_records` gives today);
  - each name in `dns.app_zones`, as `dns.zones` states it; a zone with `parent` gets a delegation, the parent must be in `dns.zones`;
  - a writer per provider the cluster writes to.
- **Without `zones`:** the cluster gets no zone of its own, for good: its records go into `dns.infra.zone`, and the bridge serves that zone, with external-dns's domain filter and the DNS-01 solver's `dnsZones` limited to `<cluster>.<infra>`. Sync refuses a delegation of `<cluster>.<infra>` in `dns.infra.zone`, which would hide the records. The dry run says the cluster's writer covers the whole parent zone. An app zone with a `parent` on such a driver must exist; `check` refuses one that doesn't only at apply time (`records-list` needs credentials), so `--check` refuses `parent` on a zone whose provider lacks `zones`.
- **No `dns.infra.provider`:** the dry run prints the infra records for the operator; nothing is written.
- **Markers.** A TXT set beside each record, in the same zone: `_autark8s-<type>-<first label>.<rest>`, value `heritage=autark8s,cluster=<c>`; a delegation of an app zone has `heritage=autark8s,project`. A zone sync made gets `_autark8s-zone.<zone>` with `heritage=autark8s`. The sibling form keeps a delegation's marker out of the occluded space below the cut. A first label longer than 48 is refused.
- **Diff:** in each zone the cluster writes, records with this cluster's marker that are not wanted are deleted (a control plane host gone); a wanted record that exists unmarked or with another owner stops the run naming it. Records of app-zone delegations marked `project` are only created or updated, never deleted.
- **Apply order:** per zone the zone, its records, then its delegation; then writers, then the files. The DNS step runs before the OpenTofu plan; with `--files-only` and `--check` only the files.
- **Writers:** the operator's `controllers/dns-<provider>.sops.yaml`, a Secret `dns-<provider>` in `external-dns`. With `writer-grants` and `dns.writers.<provider>`, a grant per zone the cluster writes at that provider. Without the file, external-dns and the solver for that provider are left out, and the dry run says so. Grants are never revoked in this iteration.
- **Credentials:** `dns/<provider>.sops.yaml`, a flat map of the driver's keys, decrypted whole into memory and passed on stdin. `.sops.yaml`'s admins-only rule gains `dns`.

## Files (2a)

- `cli/go.mod`: requires `github.com/a-h-i/autark8s/adi` with `replace => ../adi`, as the drivers take the SDK.
- `cli/internal/project/dns.go`: reads and checks `autark8s.yaml`'s `dns.infra`, `dns.providers`, `dns.zones`.
- `cli/internal/topology/topology.go`: `Cluster.DNS` with `AppZones`, `Writers`.
- `tofu/modules/topology/`: the resolvers from `dns.resolvers`; its tests and README.
- `cli/internal/update/`: a v0.2.0 step moving a cluster file's `dns.primary`/`secondary` under `dns.resolvers`.
- `cli/internal/dns/` (new), the package comment saying what it owns:
  - `want.go`: `Want(project, cluster, caps) (Wanted, []Fallback, error)`;
  - `driver.go`: `Open(ctx, env, name, provider) (Driver, error)`: finds `autark8s-dns-<driver>` on the env's PATH (stops naming the mise line when absent), checks `version` speaks 1.0, reads `capabilities`; credentials loaded only for `List`/`Apply`;
  - `markers.go`: marker names and values, and ownership;
  - `plan.go`: `Diff(wanted, listed) Plan`, `Plan.Print(w)`, `Plan.Apply(ctx)`;
  - `writers.go`.
- `cli/internal/secrets/secrets.go`: `Values(ctx, env, rel) (map[string]string, error)`.
- `cli/autark8s/cmd/cluster/sync.go`: the DNS step and its help.
- `cli/internal/project/clusteradd.go`, `cmd/cluster/add.go`: `--dns`, `--dns-zone-id`, `--dns-zone` and `--dns-resource-group` removed, with the `dns-*.tf` templates: no cluster gets `dns.tf` or `dns.sops.yaml`, so the API record never has two owners. A Breaking release note.
- `cli/internal/project/sops.yaml.tmpl`: `dns` in the admins-only rule.
- Schemas: `autark8s-tools/share/schemas/project.schema.json`, `cluster.schema.json`.
- `examples/reference/`, `fixture-projects/forgejo/`: `dns` in `autark8s.yaml`, `dns/main.sops.yaml` (the encrypted Route 53 credentials their ci root held, moved: nobody holds the keys to fill a new file), `app_zones` on one cluster, `dns.tf` and `dns.sops.yaml` removed, drivers in `mise.toml`.
- Docs: `docs/project/` page for DNS (`groundwork:repo-docs` decides where), `docs/runbooks/create-a-cluster.md`, `docs/cli/autark8s.md` (generated), `design/` DNS page, the plan's README.
- Release note in `docs/releases/unreleased/`.

## Files (2b)

- `kubernetes/controllers/external-dns/instance/`: a HelmRelease base for one provider's external-dns (`releaseName` set per instance), so a cluster lists it once per provider; the old `helmrelease.yaml` and provider Components stay for projects on `dns.tf` (iteration 3).
- `cli/internal/entail/dns.go`: renders, from `dns.Wanted` and the writers: `controllers/generated/external-dns-<p>/kustomization.yaml` (instance, `nameSuffix: -<p>`, provider/adi, patches: `--provider=<p>`, the driver sidecar, `dns-<p>` mount, `domainFilters`, `txtOwnerId: <c>-<p>`), `controllers/generated/bridge.yaml` and the `configMapGenerator`, the Deployment patch with a sidecar per provider, `configs/generated/kustomization.yaml` (letsencrypt-dns01, provider/adi, a solver per provider with its `dnsZones`).
- `cli/internal/entail/tsig.go`: makes a missing `adi-bridge-tsig.sops.yaml` key (random 64 bytes, base64) straight into `secrets.Encrypt`, in both layers; the files are changes of the cluster's `entail.Plan`, written by `Plan.Write(ctx, env)`.
- `autark8s-tools/lib/check.d/`: `cluster-files` covers it through `sync --check`.

## Steps

0. **Resolvers move.** Schema, topology module and its tests, the update step with its test (a file with `dns: {primary, secondary}` and comments moves, one already moved is left), docs/project/topology.md, the reference and fixture. Commit.
1. **Schema and config.** The keys in both schemas; `project.ReadDNS`, `topology` fields. Tests: the reference's `dns` parses; refused: a zone in `app_zones` not in `dns.zones`; a `parent` not in `dns.zones`; a provider not in `dns.providers`; `api_hostname` not below `<c>.<infra zone>`; `topology-schema` check passes on the fixture. Commit.
2. **Drivers over exec.** `dns.Open` with a fake driver: the test binary re-executed as `autark8s-dns-fake` (`TestMain` and `sdk.Main`), its zones and records in a JSON file the test names, its capabilities from an environment variable. Tests: a driver not on PATH stops naming `autark8s-dns-<driver>`; protocol `2.0` only is refused; credentials reach stdin, not argv (the fake records its argv). Commit.
3. **Want and markers.** Table tests: zones capability → infra zone with delegation; without → existing infra zone used, no delegation; without and absent → `infra.example.com`, Fallback named; app zone without parent → records only, no apex marker; marker names for `k8s.ci.infra.example.com A` → `_autark8s-a-k8s.ci.infra.example.com`; a 51-character first label refused. Commit.
4. **Diff, print, apply.** Against the fake: a fresh project makes zone, delegation, API record and markers, second run "nothing changed"; a host removed deletes its address only; an unmarked `k8s…` A record stops the run before any write; another cluster's marker likewise; a zone is never deleted (a removed app zone leaves it and its delegation). Commit.
5. **Writers.** Fake with `writer-grants` and `dns.writers.main` → a grant per zone, a second run grants nothing new; without the principal → the dry run says none is granted; a writer stated for a provider the cluster doesn't write to is refused. Commit.
6. **Sync wiring and check.** DNS before the OpenTofu plan in `sync.run`; `--check` refuses `parent` on a provider without `zones`, and `--check` never decrypts (no age key in the test). `cmd/cluster_sync_test.go`: dry run output, `--apply`. `cluster add` without its `--dns` flags. Commit.
7. **Projects and docs.** Reference and fixture; `scripts/check-fixture`; docs, release note. Commit, push, PR 2a with `DO NOT MERGE`.
8. **(2b) Instance base and rendering.** `kustomize build` of a rendered two-provider cluster shows `external-dns-main`, `external-dns-aws`, each with `driver-<p>` and its `adi-bridge-<hash>`; the Deployment with both sidecars; the issuer with two solvers. Golden-file tests in `entail`; `kustomize` check on the fixture. Commit.
9. **(2b) TSIG.** Made once, kept after; both files decrypt to the same key; `--files-only` makes it with no age key (encrypting needs only recipients). Commit, push, PR 2b with `DO NOT MERGE`.

## What could bite

- **`--check` now runs drivers** (`capabilities`, no credentials): a project's CI needs `mise install` of them, as it does for `autark8s`. Tested: a missing driver fails `--check` naming the mise line.
- **A delegation that resolves before the zone holds the API record** lets a resolver cache the miss. So per zone: the zone, its records, then its delegation. Step 4 asserts the order in the fake's log.
- **Route 53 and Google batch atomically, Azure and RFC 2136 don't:** a rerun finishes a half-applied batch; the diff carries on from what exists.
- **The kustomize nameReference** of the hashed ConfigMap must reach each `nameSuffix`ed instance: step 8's build is the proof.
- **Two clusters sharing an app zone:** each writes only its own marked records; the delegation is the project's, written by whichever runs first. Test with two clusters on the fake.

## Proven live

- **2a, in CI:** a job in the `adi-live` environment runs sync's DNS part against the Azure sandbox: a child zone under the sandbox's parent, its delegation, a grant to the CI's writer identity; then it removes them through the driver. In 2a's Done when.

On gobag, a throwaway project (`autark8s init`), a dev platform namespace of my own, removed after:

- Its DNS service is BIND with the namespace's TSIG key; the RFC 2136 driver has no `zones` capability. Zones `infra.<suffix>`, `ci.infra.<suffix>`, `dev.<suffix>` made with `autark8s-dev zone add`. `cluster sync ci` dry run and `--apply`: the API record and markers in `ci.infra`, records into an existing app zone, the writer stated by the operator; a second run changes nothing; `dig` against the service shows them.
- **What the dev platform doesn't prove:** zone making and delegations (the RFC 2136 driver has no `zones`): the Azure job does.
- **2b:** the rendered `generated/` applied to the bridge's kind harness (`adi/bridge/live/run`'s cluster, swapped for sync's files) against the namespace's DNS service and its ACME service (step-ca, DNS-01), or Pebble if the kind network can't reach the namespace: a certificate issued for a name in `dev.<suffix>`, and external-dns writing an HTTPRoute's record.

## Out of scope

Moving a project off `dns.tf` (iteration 3); `writer-ensure`; revoking grants when a cluster goes; mounting token files for federated credentials; `cluster bootstrap` waiting for the API name to resolve.

## Decisions this plan makes

1. Two stacked PRs, 2a and 2b, as above.
2. The marker scheme: sibling TXT `_autark8s-<type>-<label>`, values `heritage=autark8s,cluster=<c>` or `,project`.
3. Without `zones`, the cluster's records, external-dns and DNS-01 use `dns.infra.zone` for good, limited to names under `<cluster>.<infra>` (Ahmed, 2026-12-19, on 2b's review).
4. The CLI imports the `adi` module by a `replace`, and calls drivers over exec only.
5. The image tag is the installed driver's own `driver_version`.
6. Grants are only added, never revoked, in this iteration.
7. A new `external-dns/instance` base beside the old one, which stays until iteration 3.
