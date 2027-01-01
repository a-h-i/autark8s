# Trusted roots

How a project's private CA roots reach the hosts, and the nodes and the pods of its clusters, and why it is built this way. How to name a root: [Project settings](../docs/project/settings.md#trustroots). What trusts it today: [the Trusted roots capability](../docs/capabilities/trusted-roots.md).

## 1. One setting, read by each tool that needs it

`trust.roots` in `autark8s.yaml` lists PEM files in the project. It is the only place a project names a root distributed to hosts, nodes, and pods. An ACME issuer can name its own roots in `certificates.issuers.<name>.acme.ca_roots`.

```text
autark8s.yaml: trust.roots ──► trust/company-root.pem
        │
        ├── the inventory (autark8s host) ───► the trust store of every host
        ├── the topology module (OpenTofu) ──► a TrustedRootsConfig on every node
        └── autark8s cluster sync (CLI) ─────► kubernetes/<cluster>/controllers/generated/trust-roots.yaml
                                                └► trust-manager ──► the ConfigMap and Secret autark8s-trust-roots in every namespace
```

- **Reading certificates.** The CLI shares PEM cleaning and block-syntax checks in `cli/internal/trustroots` across host inventory (`trust.roots`), cluster sync (`trust.roots`), and `project.ReadCertificates` (`certificates.issuers.<name>.acme.ca_roots`). Inventory checks block syntax only; `trustroots.Bundle` and `trustroots.Read` (used by `cluster sync`, `cluster add`, and `ReadCertificates`) also parse X.509. OpenTofu reads `trust.roots` independently for validation and rendering. All readers resolve paths relative to the project root and resolve YAML aliases (`*roots`).
- **What a root file is,** for every reader: one or more `CERTIFICATE` blocks, each base64, with text around them allowed and nothing else. A path that leaves the project, a missing file and a file with any other block, such as an export that carries its private key, are refused.
- **A file may hold several certificates,** since a company CA's export often has its intermediates beside the root, and an adopter commits the export as it is.
- **Rejected:** a fixed path with no setting, which `autark8s.yaml` would not show, and the PEM text inline in `autark8s.yaml`, which is long and awkward to compare.
- **`examples/reference` names no root,** because adopters copy it, and their clusters would trust a root they have no use for.
- **What holds them together:** `#/$defs/rootFiles` in `project.schema.json` and the `trust-roots` check (`explode(.)` for aliases, missing files reported per field, existing-file problems deduplicated per path) refuse the same files by the same rules, and tests in `mise-tasks/tests/manage-projects/inventory` hold the inventory, `cluster sync`, and the check to the same problems for `trust.roots`, and hold `cluster sync` and the check to the same problems for `acme.ca_roots`. The check does not run before every command, so each reader refuses a bad file itself.
- **Only `trust.roots` deploys `trust-manager`.** Roots listed solely under `certificates.issuers.<name>.acme.ca_roots` are base64-inlined into `ClusterIssuer.spec.acme.caBundle` ([DNS](dns.md#5-what-the-cluster-runs)); mounting `autark8s-trust-roots` into `cert-manager` would deadlock bootstrap because `trust-manager` `dependsOn: cert-manager` (`kubernetes/controllers/trust-roots/helmrelease.yaml:10-12`).
- **Where they differ:** OpenTofu cannot resolve a symlink, so it alone follows one that leaves the project. The CLI also parses each certificate as X.509, where it first reads the roots for the pods.

## 2. Nodes and the API server

The topology module renders one `TrustedRootsConfig`; Talos adds its certificates to the node's roots, which image pulls and the API server's pod read. How it works and what a running cluster needs: [docs/project/talos.md](../docs/project/talos.md#trusted-roots).

- **One document holds every root,** under one fixed name. Talos adds every document's certificates alike, so one for each file would bring nothing, and renaming a file would change the document.
- **On a cluster that runs, a person restarts the API server's pods** after a root changed.
  - **Rejected:** `cluster sync` restarting them, which would take down a control plane's API server as a side effect of a settings change.

## 3. Pods: one bundle in every namespace

Flux applies only what is under `kubernetes/`, so `cluster sync` writes the roots there, as it writes the other files it derives from the project.

| Where                                                   | What                                                                                                                            | Written by     |
| ------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | -------------- |
| `kubernetes/<cluster>/controllers/generated/`           | `trust-roots.yaml`, the ConfigMap `project-roots` in `trust-manager`, and the line that lists the platform's `trust-roots` part | `cluster sync` |
| the platform's `controllers/trust-roots/`               | trust-manager, its `Bundle` CRD, its namespace and policy, and the Bundle `autark8s-trust-roots`                                | the platform   |
| `kubernetes/<cluster>/<layer>/kustomization.yaml`       | under `components:`, `../../autark8s/controllers/trust-roots/callers`, in the `controllers` and `apps` layers                   | `cluster sync` |
| the platform's `controllers/trust-roots/callers/<app>/` | one caller's patch: the bundle mounted, and the app's CA setting pointed at it                                                  | the platform   |

- **A cluster takes it by itself.** `cluster sync` adds all of it while the project names a root and takes it out when it names none, as it adds and removes TopoLVM by a cluster's data disks. No command adds it by name: an adopter would otherwise have to notice roots named and the part missing. The plan output names the change both ways, and `cluster sync --check`, which the `cluster-files` check runs, fails while the files and the setting disagree.
- **Rejected: trust-manager on every cluster.** It would be one shape to test, but it changes which public roots every adopter's apps trust, for a setting most never use.
- **The bundle holds the public roots too.** Most callers trust only the file they are given, Loki among them, so a bundle of the private roots alone would cut a caller off from every public endpoint. The Bundle's sources are trust-manager's default package and `project-roots`.
- **It reaches every namespace.** No namespace needs a label, and a project's own apps can mount it. trust-manager writes it into a namespace made later, within seconds.
- **It is a ConfigMap and a Secret,** both `autark8s-trust-roots`, key `bundle.pem`. An app that reads a CA file mounts either; an app or operator whose CA setting is a Secret reference, such as the Barman Cloud plugin's `endpointCA`, names the Secret. One Bundle writes both, so the platform tells every adopter the same two names.
- **Writing the Secret is new authority for trust-manager.** On a cluster whose project names a root, its service account reads every Secret, and may create, patch and delete only Secrets named `autark8s-trust-roots` (the HelmRelease's `secretTargets.authorizedSecrets`). It creates its Secret by server-side apply, which the API server authorizes as a `create` of that name; a create of any other name is refused. RBAC cannot narrow the read: trust-manager lists Secrets cluster-wide to find its targets. Flux, cert-manager and CloudNativePG already read every Secret. A cluster that names no root runs no trust-manager.
  - **Rejected:** a second Bundle that writes the Secret only into labelled namespaces, which needs the same authority and adds a label and a second Secret name an adopter must know.
- **trust-manager, the CRD and the Bundle sit in the controllers layer.** The callers in that layer need the bundle, and the configs layer starts only once controllers is ready. The CRD is a plain manifest beside the chart, with the chart's own turned off: Flux applies a layer's CRDs before the rest of it, but a CRD a HelmRelease installs comes too late for a Bundle in the same layer.
- **The roots ConfigMap has a fixed name and no generated hash,** because the Bundle names its source and would not follow a hash. Flux substitutes nothing in it, since a certificate file's text could hold `${`.
- **Removing it** deletes trust-manager, its CRD and the Bundle; the Bundle owns its ConfigMaps and Secrets, so they go too.
  - **Rejected:** leaving the ConfigMap after the last root, which no part would manage, and which would hold only public roots while looking like the project's.
- **Its name is plainly the platform's.** trust-manager takes over an unlabelled ConfigMap of the same name in any namespace, and it is deleted with the last root. `trust-roots` was rejected as a name an app or a chart may already use.

### Callers in other layers

A Kustomize Component patches only what the build that lists it holds, and each layer is a build of its own: the generated folder's build holds neither Loki, in the apps layer, nor Alloy, in its parent. So each layer that has a caller lists the callers' Component in the cluster's own kustomization of that layer.

- **One Component for every caller,** with a subfolder per caller. Each patch names its target, so in a layer or a cluster without that caller it changes nothing. A release that adds a caller reaches every cluster that took the part, with no new line.
- **The snapshot schedule lists it too,** in `kubernetes/<cluster>/etcd-backup/`, which is a build of its own.
- **The controllers and apps layers list it,** each while the cluster has that layer's file: the OpenBao snapshot job is the controllers layer's caller, and Loki, Mimir, Tempo and the Postgres backups are the apps layer's. A layer gains the line with its first caller.
- **The platform patches its own apps, and a Postgres object store that asks for it.** The Postgres backups' patch selects every `ObjectStore` labelled `autark8s.org/trust-roots: "true"`, of any name and namespace. A starter app's store comes with the label, in the project ([how we ship apps](apps.md)); an adopter adds it to a store of their own, or removes it to set an `endpointCA`. On a labelled store the bundle replaces an `endpointCA` written on it; that CA belongs in `trust.roots`.
  - **Rejected:** one patch by kind, which needs no label but silently replaces an `endpointCA` on an adopter's own store.
  - **Rejected:** a patch by name and namespace, which reaches into a file that is the project's with nothing there saying so.
- **trust-manager's webhook fails open** (`failurePolicy: Ignore`, by a post-renderer of the HelmRelease). The Bundle sits in the webhook's own layer, and the API server calls the webhook in Flux's dry run even for an unchanged Bundle, so with `Fail` a webhook it cannot reach stops the layer, the change that would fix it included. The one Bundle is the platform's, built by the checks before a release.
- **A caller's patch is in the part, not in the subfolder of the app it changes,** unlike every other patch ([settings and configuration](settings-and-configuration.md)): it must come and go with the roots, not with the app.
- **It adds to the app's settings, never replaces them.** The base sets an empty list where the patch adds an entry, such as Loki's `extraVolumes`, and a JSON patch appends to it, so a volume of the cluster's own stays; the chart renders an empty list as it renders none. A setting in a map, such as Loki's `http_config.ca_file`, comes by a merge patch, so the keys the cluster sets beside it stay. A bats case holds each.
- **Rejected:** a Component that patches the layers' Flux Kustomizations, which would bury each caller's patch as text inside another patch and change the file the CLI manages for Flux; and a generated folder in each layer, which needs the same line in the layer's kustomization and adds files.

### What it costs

- **A pod can start before its namespace has the bundle.** It waits in `ContainerCreating` until trust-manager writes it, then starts.
- **The public roots come from trust-manager's default package,** an image its chart pins. A public CA removed upstream leaves a cluster only with a chart update.
- **A Postgres pod takes the CA only when it is made.** The Barman Cloud plugin mounts the Secret into its sidecar when it creates an instance's pod, so a cluster that already runs needs a rolling restart of its Postgres clusters. A change to the bundle's content needs none: each backup command reads the file anew.
- **Each caller has two shapes,** with and without the patch, and most adopters run the one without.
