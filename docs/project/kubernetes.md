# Kubernetes

A project's `kubernetes/` folder says what each cluster runs. The platform's own manifests are not in it: they come as an OCI artifact at a pinned release, and each cluster's folder names the parts it takes and holds what is the cluster's own.

```text
kubernetes/
├── settings/                    the project's settings, the same for every cluster
│   ├── repo-vars.yaml           generated: this repository's two URLs
│   ├── image-automation-vars.yaml
│   │                            optional: where image automation pushes, and as whom
│   ├── operator-oidc-vars.yaml  the sign-in of Grafana, Radar and OpenBao
│   └── generated/               generated: observability-vars.yaml, the ingest every cluster sends to
└── <cluster>/
    ├── kustomization.yaml       the cluster's entry: the files below, and ../settings
    ├── <cluster>.autark8s.yaml  the platform's release, and what applies it
    ├── cluster-vars.yaml        generated: the cluster's name and node network
    ├── lb-pools.yaml            generated: one entry per public address block of the cluster
    ├── etcd-backup.yaml         generated: what applies etcd-backup/, while the cluster has a snapshot schedule
    ├── etcd-backup/             generated, but for the bucket's key, etcd-backup-s3.sops.yaml
    ├── controllers/             CRDs, operators and controllers
    │   ├── adi-bridge-tsig.sops.yaml
    │   │                        generated: TSIG keys for each DNS provider, when DNS writer files and opted-in ACME issuers (in topology/clusters/<cluster>.yaml) exist
    │   └── generated/           generated: Alloy, its signals and its writer, while the project has an ingest;
    │                            TopoLVM and its storage classes, while a node has a data disk;
    │                            trust-manager and your roots, while autark8s.yaml names one;
    │                            external-dns-<provider> and bridge.yaml, while the cluster has DNS writer files;
    │                            the RFC 2136 ADI bridge, when DNS writer files and opted-in ACME issuers also exist
    ├── configs/                 cluster-wide resources: issuers, the Gateway, alerts, RBAC
    │   ├── adi-bridge-tsig.sops.yaml
    │   │                        generated: the same TSIG keys for cert-manager's solvers, when DNS writer files and opted-in ACME issuers exist
    │   └── generated/           generated: clusterissuers.yaml for selfsigned or opted-in ACME issuers with DNS writer files;
    │                            the ADI network policy, only when DNS writer files and opted-in ACME issuers exist
    └── apps/                    the apps the cluster runs
```

## Making a cluster's folder

`autark8s cluster add` writes the folder with the rest of the cluster, without the files that follow from the topology. Write those once the topology says what you want, and again after each change to it:

```sh
autark8s cluster sync <cluster> --files-only
```

- `cluster add` pins the CLI's own release. `--tag @AUTARK8S_TAG@` pins another; `--artifact <oci:// address>` takes the same release from a mirror.
- It pins the release's content as well as its tag: it reads the digest of autark8s's own release and verifies its signature. For a mirror or a fork, give the digest with `--digest sha256:...`.
- `cluster-vars.yaml` (which holds `CLUSTER_NAME`, `NODE_CIDR`, `DNS_DOMAIN`, `CLUSTER_ISSUER` when `certificates.issuers` in `topology/clusters/<cluster>.yaml` has one entry or `certificates.default_issuer` is set there — see [topology.md](topology.md#certificatesissuers-which-issuers-a-cluster-runs) — and `ACME_EMAIL` when `certificates.issuers.letsencrypt-dns01.acme.email` is set) comes from the cluster's topology file and from `dns.infra.zone` and `certificates.issuers` in `autark8s.yaml`; `lb-pools.yaml` comes from its vSwitch file.
- `controllers/generated/`, `configs/generated/`, and the `adi-bridge-tsig.sops.yaml` files come from:
  - the cluster's topology file and its hosts' files;
  - `observability.ingest`, `trust.roots`, `dns`, and `certificates.issuers` in `autark8s.yaml`;
  - the cluster's `dns` and `controllers/dns-<provider>.sops.yaml` writer files, and `controllers/alloy/alloy-ingest.sops.yaml`.
- `controllers/alloy/alloy-ingest.sops.yaml` itself is made by `cluster sync` where the ingest is another cluster of the project, and its user is brought into that cluster's `apps/lgtm/ingest-htpasswd.sops.yaml` ([Observability](../capabilities/observability.md#the-clusters)).
- `apps/lgtm/generated/` of the cluster that is the project's ingest comes from every cluster's `telemetry.signals`, from `apps/lgtm/alertmanager/` and from which keys of `apps/lgtm/alertmanager-slack.sops.yaml` have a value. `cluster sync` of any cluster writes it. It lists the folder in `apps/lgtm/kustomization.yaml`, and `alertmanager-slack.sops.yaml` while the file is there.
- `apps/lgtm/generated/retention-patch.yaml` of every cluster that runs LGTM with a kustomization in `apps/lgtm/` comes from [`observability.retention`](settings.md#observabilityretention) in `autark8s.yaml` and from every cluster's `telemetry.retention`. `cluster sync` of any cluster writes it, and lists the folder.
- While `trust.roots` names a root, `cluster sync` lists the trusted roots' callers under `components:` in `controllers/kustomization.yaml`, `apps/kustomization.yaml`, and `etcd-backup/kustomization.yaml` (when the cluster states `etcd.backups`), and takes the lines out when it names none ([Trusted roots](../capabilities/trusted-roots.md)).
- `etcd-backup.yaml` and `etcd-backup/` come from [`etcd.backups`](topology.md#etcdbackups-etcd-snapshots-on-a-schedule), the admins' age keys (replaced by `etcd.backups.recipients` when set), and `trust.roots` (for the callers component in `etcd-backup/kustomization.yaml`). `cluster sync` takes them out with the setting, and leaves `etcd-backup-s3.sops.yaml`.
- While a cluster writes to a remote ingest, `cluster sync` lists `alloy/alloy-ingest.sops.yaml` under `resources:` in `controllers/kustomization.yaml`. When it stops, `cluster sync` takes the line out. It refuses first if the cluster would run no Alloy but still has resources or patches of its own for it.
- `kubernetes/settings/generated/observability-vars.yaml` comes from `observability.ingest` and `dns.infra.zone` in `autark8s.yaml`, and `kubernetes/settings/repo-vars.yaml` comes from `repo.url`.
- The `cluster-files` check fails while any of these files is out of date.
- `--files-only` runs no OpenTofu, leaves `kubernetes-ca.crt` as it is, and makes no DNS, so it works in the [`repo` role](../concepts/admin-and-repo-roles.md#repo) (the DNS providers' drivers must be installed, and an age key is needed only when updating existing TSIG files, or an empty credential; the ingest's list waits for one). Without it, `autark8s cluster sync <cluster>` plans the files, the cluster's DNS, `talos/<cluster>/kubernetes-ca.crt` and OpenTofu's plan for the cluster's VMs; on your yes, or with `--apply`, it applies the DNS, writes the files and then applies the OpenTofu plan ([OpenTofu](opentofu.md#running-a-root)). Do not edit the project while a full `autark8s cluster sync` runs: unlike `--files-only`, it writes over edits made during the run.

## How the platform and your files meet

`<cluster>.autark8s.yaml` holds three [Flux](../concepts/flux-and-the-three-layers.md) objects, and is managed by the CLI: don't edit it by hand. Both `autark8s check` and `autark8s cluster bootstrap` parse the whole file, so invalid YAML or a duplicate key anywhere in it stops them and names the line (unless `AUTARK8S_PLATFORM` is set, in which case only `cluster bootstrap`'s `flux` phase parses the file directly). `autark8s update` moves the release of its `OCIRepository` and nothing else in it.

1. An `OCIRepository` fetches the platform's artifact at the pinned release. For an artifact at `oci://ghcr.io/<owner>/<repo>/kubernetes`, its `verify` block makes Flux take the release only with a valid keyless cosign signature from that repository's release workflow, `.github/workflows/release.yaml`, run on a release tag, `vX.Y.Z` or `vX.Y.Z-rc.N`. Flux's source-controller then needs to reach `tuf-repo-cdn.sigstore.dev` and `rekor.sigstore.dev`. An artifact at any other address, such as a mirror, gets no `verify` block, and `autark8s cluster add` warns.
2. An `ArtifactGenerator` lays the platform under `kubernetes/autark8s/`, beside your repository's `kubernetes/` folder, as one tree.
3. A Flux `Kustomization` applies the platform's cluster entry from that tree, which starts the three layers below.

So a line such as `../../autark8s/controllers/cilium` in a cluster's `kustomization.yaml` names a part of the platform, and a path without `autark8s/` names a file of yours. The checks build the same tree on your machine: `mise run check` fetches the pinned artifact, verifies it with `cosign` against the same `verify` block when the file has one, builds every cluster and validates the result. For an artifact on `ghcr.io`, it also asks `api.github.com` which commit the pinned tag names, refuses the release unless that commit is on the repository's `main` branch or the release branch of its own minor line (`release/vX.Y`), and takes only a signature from the workflow run on that tag at that commit. Flux cannot check either: it checks only the workflow and the tag's name. Set `GITHUB_TOKEN` if GitHub's limit for anonymous requests is in the way.

**`kubernetes/` can hold no symbolic link.** Flux leaves every link out of the repository it fetches, so the `kubernetes-links` check fails on each one that git does not ignore, also on one that nothing uses. A cluster's folder and its layers have to be real folders. To share files between clusters, put them in a folder with its own `kustomization.yaml`, and list that folder under `resources:` in each layer that takes it.

## The three layers

| Layer               | Folder                             | Holds                                                                                              |
| ------------------- | ---------------------------------- | -------------------------------------------------------------------------------------------------- |
| `infra-controllers` | `kubernetes/<cluster>/controllers` | CRDs, operators and controllers. It is ready before the next layer starts.                         |
| `infra-configs`     | `kubernetes/<cluster>/configs`     | Cluster-wide resources: issuers, the Gateway, the address pool, platform alerts, RBAC.             |
| `apps`              | `kubernetes/<cluster>/apps`        | Workloads and what each app owns. An app that is slow to become ready doesn't hold the layer back. |

Each layer is a `kustomization.yaml` that lists parts of the platform, then the cluster's own files, secrets and patches. Every layer decrypts the cluster's secrets with the cluster's key, and fills in `${NAME}` from `cluster-vars` and the settings.

## Adding a part

```sh
autark8s cluster component add <cluster> <component>
```

It shows what it would add and asks. Then it adds the part's lines to the cluster's layers, keeping what is there. `autark8s cluster component add --help` lists the parts.

- **`infra:<name>`** is a controller or a cluster-wide config, such as `infra:cloudnative-pg`. Certificate issuers (`selfsigned` and ACME issuers) are not components: `autark8s cluster issuer add` changes [`certificates.issuers`](topology.md#certificatesissuers-which-issuers-a-cluster-runs) in `topology/clusters/<cluster>.yaml`.
- **`app:<name>`** is an app of the platform, such as `app:radar`. It also gets a folder of starter files under `apps/<name>/`, which are yours to change.
- The command prints the secrets the part needs and the values to change, all before you push. Make each secret's file with `autark8s secret new --k8s-secret <namespace>/<name> <file> <key>...`, and fill it in with the `sops edit` command it prints.
- **Storage** isn't a part you add: a cluster whose nodes have data disks runs TopoLVM, and `autark8s cluster sync` lists it and writes its storage classes. When the last data disk goes, so does TopoLVM. The command names that, and lists the TopoLVM volumes the cluster still holds when it can read them: make sure no valuable data is left on them before Flux applies the change from `main`.
- **Alloy** isn't one either: it follows the project's ingest and the cluster's signals ([Observability](../capabilities/observability.md#6-what-sends-to-the-ingest)).
- **LGTM** comes with the project's ingest: the cluster that `autark8s observability set --cluster` names gets it, with a folder of starter files under `apps/lgtm/` ([Observability](../capabilities/observability.md#1-name-the-cluster-that-holds-the-stack)). It also gets alerts under `configs/platform-monitoring/lgtm/`: [change one of those with a patch](#an-alert).

Your own app goes into `apps/` the same way as a platform app's folder: [Adding an app](../runbooks/add-an-app.md).

## Making one cluster differ

A cluster changes a part of the platform with a patch in its own layer, never in the platform:

- **Helm values of a chart:** a patch of the part's `HelmRelease`, listed under `patches` in the layer's `kustomization.yaml`. Cilium's are in `controllers/cilium/values.yaml`.
- **A resource of its own:** a file in the layer's folder, listed under `resources`.
- **A secret:** a `*.sops.yaml` file in the layer's folder, listed under `resources`. It is encrypted to the admins and this cluster's key.
- **An alert:** a patch for one of ours, a file of its own for one of yours, as below.

### An alert

Leave the alerts that came with autark8s as they are, also those in your own folder, such as `configs/platform-monitoring/lgtm/hosts/alloy.yaml`. `autark8s update` changes them there when a release does. When you have edited one of them and the same file also holds a copy of it, the update can put the release's change into the copy, without a conflict.

**To change one of ours, patch it.** This one has `AlloyLogsStopped` of the hosts wait an hour before it fires. The hosts' alerts are on the cluster that runs LGTM:

1. Write the patch, `kubernetes/<cluster>/configs/platform-monitoring/alloy-logs-stopped-hosts-patch.yaml`:

   ```yaml
   # These hosts are quiet at night.
   - op: test
     path: /spec/groups/0/rules/0/alert
     value: AlloyLogsStopped
   - op: replace
     path: /spec/groups/0/rules/0/for
     value: 1h
   ```

   The numbers are the group's place in the file and the alert's place in the group, counted from 0. Here it is the first alert of the first group.

2. List it under `patches` in the `kustomization.yaml` beside it. If the file has `patches:` already, add only the entry: a second `patches:` would replace the first, without an error.

   ```yaml
   patches:
     - path: alloy-logs-stopped-hosts-patch.yaml
       target:
         kind: PrometheusRule
         name: hosts-alloy
         namespace: monitoring
   ```

   `name` is the `metadata.name` of the alert's file. A name that matches nothing is no error either, and the patch then does nothing.

3. Run `mise run check`.

**Keep `op: test` first.** The patch finds the alert by its place only, and a release can move it. With the test, the build then fails, and `mise run check` shows it before you merge:

```text
testing value /spec/groups/0/rules/0/alert failed: test failed
```

When the place is gone altogether, the error is `test operation does not apply` instead. Count the alert's new place and correct the numbers. Without the test, the patch would change whichever alert is there now.

**An alert of your own goes into a file of your own,** a `PrometheusRule` listed under `resources` of the `kustomization.yaml` beside it:

- **About the hosts:** in `configs/platform-monitoring/lgtm/hosts/`, whose `kustomization.yaml` sets the namespace and sends it to the tenant `hosts`.
- **Any other:** in `configs/platform-monitoring/`, with `namespace: monitoring` in its `metadata`.

## Giving a team one namespace

Bind a group of your identity provider to Kubernetes' own role `edit` or `admin`, with a RoleBinding in the team's namespace. List the file in the cluster's `configs/` layer:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: team-a
  namespace: team-a
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: edit
subjects:
  - apiGroup: rbac.authorization.k8s.io
    kind: Group
    name: "${OIDC_PREFIX}team-a"
```

Both roles read Flux's objects and can't write them: Flux applies what they name with its own account, which is cluster-admin. Ways that still lead out of the namespace through Flux include:

- **Flux's namespace or a component's.** In `flux-system`, `edit` is enough to act as Flux. In a component's namespace it is enough to act as that component. So give a team a namespace of its own, and never bind `edit` or `admin` with a ClusterRoleBinding.
- **A Flux object in the team's namespace.** The team can change the ConfigMaps and Secrets it reads there, and Flux applies the result as cluster-admin. Keep Flux's objects out of the namespace, or give each a `serviceAccountName` whose rights the team may have: the team can use every right of that account.
- **A right to write Flux's objects,** which you can give on purpose. **It gives the team the whole cluster:** nothing makes their objects name a `serviceAccountName`, and without one Flux applies them as cluster-admin. Add a RoleBinding like the one above for each role they need:

  | ClusterRole             | Writes                                                                    |
  | ----------------------- | ------------------------------------------------------------------------- |
  | `flux-edit-flux-system` | Kustomizations, HelmReleases, sources, image automation and notifications |
  | `flux-operator-edit`    | ResourceSets and their input providers                                    |

## See what a cluster applies

```sh
mise run check
```

It builds every cluster as Flux would, validates the result against its schemas, and checks that the generated files are current. `autark8s check --only kustomize` runs the build alone.

## The repository Flux syncs from

Flux syncs every cluster from `repo.url` in [`autark8s.yaml`](settings.md#repo), on the branch `main`: over SSH with the cluster's deploy key ([Quickstart](../quickstart.md#3-describe-the-cluster)), or over HTTPS when the repository is public.

```sh
autark8s repo set ssh://git@git.example.com:2222/org/project
```

- **It writes `repo.url` and the host's SSH keys,** `repo.known_hosts`, after it shows the keys' fingerprints and asks. Compare them with the ones the host's admin publishes: `ssh-keyscan` can't tell the host from something that answers in its place. GitHub's keys come from GitHub's API over HTTPS. It takes only Ed25519, ECDSA and RSA keys, the types Flux reads.
- **Without a URL,** it takes the one of the git remote `origin`, or of the remote the branch follows. The deploy key is an SSH key, so a remote such as `git@host:org/project`, or a github.com one over HTTPS, becomes its `ssh://` URL. For any other HTTPS remote, give the `ssh://` URL yourself.
- **It renders `settings/repo-vars.yaml`,** as `autark8s cluster sync` does: `REPO_SYNC_URL`, the URL itself, and `REPO_URL`, its HTTPS form, which [image automation](../capabilities/image-automation.md) pushes to. Don't edit the file by hand.

When the host changes its keys, Flux stops fetching. `autark8s repo host-keys` fetches the keys again, shows what differs and asks before it writes, and `--check` fails on a difference.

**After either command, `repo.known_hosts` holds exactly the keys of the host in an `ssh://` `repo.url`.** Every other line goes: one for another host, a pattern such as `*.example.com`, a line with a marker such as `@cert-authority`, an entry that is only a `#` comment. Each is listed before the question. For a Git source of your own on another host, use a Secret of its own, not `flux-system`.

Then give the keys to each cluster that runs already:

```sh
autark8s cluster bootstrap <cluster> --only flux
```
