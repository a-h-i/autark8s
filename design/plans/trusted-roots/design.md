# Trusted roots: the high-level plan

Status: draft

**Outline:** [outline.md](outline.md). **Decisions:** [decisions.md](decisions.md).

## Goals

- One setting, `trust.roots`, is the only place a project names a private root. Everything else follows from it.
- Each kind of caller gets the roots the way it reads roots: a node and its API server from Talos, a host from its trust store, a pod from a bundle in its namespace.
- A caller that gets a private root keeps the public roots it trusts today.
- A project that names no root renders, applies and runs exactly as it does today.
- Taking a root away removes it from every place the platform put it.

## Architecture

```text
autark8s.yaml                trust/company-root.pem
  trust.roots: [...]  ───────────────┐
                                     │ read by
        ┌────────────────────────────┼─────────────────────────────┐
        ▼                            ▼                             ▼
 the cluster module            the inventory script          autark8s cluster sync
 (OpenTofu)                    (Ansible)                      (CLI)
        │                            │                             │ writes a file under
        ▼                            ▼                             ▼ kubernetes/<cluster>/
 talos-config renders a        the trust_roots role          the trust-roots component:
 trusted roots document        puts them in the host's       trust-manager makes one bundle,
        │                      trust store                   public roots plus the project's,
        ▼                            │                       a ConfigMap in each caller's namespace
 nodes, image pulls,                 ▼                             │
 the API server's pod          Alloy on the host                   ▼
                                                             each caller's patch points its
                                                             CA setting at the bundle
```

- **The setting.** `trust.roots` is a list of paths to PEM files inside the project. The schema of `autark8s.yaml` gains the key, and a check refuses a path that is missing, leaves the project, or is not a certificate. Nothing else validates the files, so every reader may assume they are good.
- **Three readers, no shared code.** OpenTofu, the inventory script and the CLI each read the same files in their own language, as they already each read `autark8s.yaml`. The alternative, one reader that writes generated copies for the other two, adds a step an adopter must rerun and a copy that can go stale. Cost accepted: the rule "a path is relative to the project's root" lives in three places, held together by the check.
- **Nodes and the API server.** The cluster module reads the files and passes their text to `talos-config`, which renders one trusted roots document for every node, and none when the list is empty. Talos adds them to the node's roots, which image pulls and the API server's pod read.
- **Hosts.** The inventory script passes the files' text to a new role, which writes them where the host's trust store takes anchors, rebuilds the store, and restarts Alloy when the store changed. It owns the files it wrote, so it removes one the project no longer names.
- **Pods.** Flux sees only what is under `kubernetes/`, so `cluster sync` writes the roots there, as it writes the other files it derives from `autark8s.yaml`. The `trust-roots` component is one entry that adds a part to each of the three layers: trust-manager in controllers, the bundle in configs, and a patch per caller beside the caller. A cluster takes it with `autark8s add component`, like any other.
- **What crosses a trust boundary.** A root is a public certificate, not a secret, and it travels in clear in the project's repository. Whoever can change the project can already change what its clusters run, so naming a root grants nothing new. The check is the one gate on what counts as a root.
- **Reused:** the schema and its check, the cluster module's reading of a project file (`talos/oidc.yaml`), the inventory script's group vars, `cluster sync`'s derived files, the component registry, cert-manager (always present), and the way a provider variant patches another part's HelmRelease.

## Iterations

Iteration 1 comes first: it settles the setting. 2 and 3 can then be built side by side, and 4 and 5 follow 3.

### 1. Nodes and the API server trust the roots

- **Outcome:** a new cluster whose project names a root pulls images and discovers its sign-in issuer behind that root, with no other setting.
- **Holds:** the `trust.roots` setting with its schema and check; the Talos module's document; the adopter's page for the setting; the step a cluster that already runs needs.
- **Done when:** the module's tests show the document for a project with roots and none without; a Talos cluster started with a root reaches an issuer behind it, and one started without does not.
- **Watch:** a running API server reads a new root only when its pod is replaced, and nothing replaces it today. An empty list must render no empty document. The test-only render root needs the input too, or the Talos validation never sees it.

### 2. Hosts trust the roots

- **Outcome:** a host's Alloy sends to an ingest route whose certificate comes from a private root.
- **Holds:** the inventory's new group var; the `trust_roots` role and its place in the host playbook; its line on the hosts' pages.
- **Done when:** the role's tests show a named root in the store and a dropped one gone; a host run with no roots changes nothing; the host VM run verifies the store.
- **Watch:** Alloy reads the store when it starts. The host VM fixture has no TLS ingest, so the proof with a real certificate waits for the dev platform's end-to-end run.

### 3. Pods get a bundle, and state reaches a private object store

- **Outcome:** a cluster's logs, metrics, traces and backups reach object storage behind a private root.
- **Holds:** the `trust-roots` component and its registration; the roots written by `cluster sync`; trust-manager and the bundle; the patches of Loki, Mimir, Tempo, the Postgres backups and the OpenBao snapshot job; a check that a cluster taking the component belongs to a project that names a root; the component's page.
- **Done when:** on a cluster with the component, each of those callers reads the bundle and writes to a store behind the root, and still reaches a public endpoint; the fixture project without the component renders as before.
- **Watch:** twelve callers replace their roots when given a CA, so the bundle always holds the public roots too. A strategic-merge patch replaces whole lists, such as Alloy's extra mounts. A caller must not start before its namespace has the bundle. The apps layer does not wait.

### 4. Sign-in, routes and certificates behind a private root

- **Outcome:** a person signs in to Grafana and Radar through an identity provider behind the root, a remote cluster's Alloy sends to the observability cluster, and a new cluster's OpenBao takes sign-in.
- **Holds:** the patches of Grafana, Radar, OpenBao's first-time sign-in settings, Alloy on a cluster, and the issuer's CA bundle where #147 has landed.
- **Done when:** each sign-in works against the dev platform's identity provider, and a remote cluster's logs arrive.
- **Watch:** which Grafana setting verifies the issuer's certificate is not confirmed, nor Mimir's and Tempo's at the pinned versions. OpenBao's settings are written once.

### 5. Flux, the registry and the runners behind a private root

- **Outcome:** a cluster takes the platform's artifact, its Git source and its images from parties behind the root.
- **Holds:** the CA for Flux's sources, which `cluster bootstrap` adds to the `flux-system` Secret beside the keys already there; zot's sync; the Actions runners.
- **Done when:** a cluster on the dev platform bootstraps from its local registry and Git host over HTTPS.
- **Watch:** `cluster bootstrap` adds keys to the Secret and never replaces it. Designed in detail when it is reached: the dev platform's end-to-end run decides which of these it needs first.

## Calls made without the user

1. A cluster takes the component by `autark8s add component trust-roots`, not automatically when the project names a root. Nothing today makes a cluster take a part because of a setting.
2. The check runs one way: a cluster with the component needs a project with roots. A project with roots and a cluster without the component is allowed, since nodes and hosts are served without it.
3. Three readers of the files, with no generated copy shared between them.
4. The host role removes the roots it wrote and the project no longer names.
5. The callers are split over iterations 3 to 5 by what they let a cluster do, not built in one pull request.
6. The facts stay in the dev platform's findings; only the decisions moved here.

## Left to the builder

- The file `cluster sync` writes and how the bundle reads it.
- The role's file names in the trust store.
- How each caller's chart takes a CA file, and the patch's shape.
- The names of the check and of the group var.
