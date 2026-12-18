# Trusted roots: the high-level plan

Status: approved 2026-12-18

**The outline:** [outline.md](outline.md). **The decisions:** [decisions.md](decisions.md).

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
 the topology module           the inventory script          autark8s cluster sync
 (OpenTofu)                    (Ansible)                      (CLI)
        │                            │                             │ writes them under
        ▼                            ▼                             ▼ kubernetes/
 talos-config renders a        the trust_roots role          the trust-roots component:
 trusted roots document        puts them in the host's       trust-manager makes one bundle,
        │                      trust store                   public roots plus the project's,
        ▼                            │                       a ConfigMap in each caller's namespace
 nodes, image pulls,                 ▼                             │
 the API server's pod          Alloy on the host                   ▼
                                                             each caller's patch points its
                                                             CA setting at the bundle
```

- **The setting.** `trust.roots` is a list of paths to PEM files inside the project. The schema of `autark8s.yaml` gains the key.
- **What counts as a root.** A file in which every PEM block is a `CERTIFICATE`. A check refuses a path that is missing or leaves the project, and a file with any other block, such as an export that carries its private key. The check does not run before every command, so each reader also keeps only `CERTIFICATE` blocks and refuses a file that holds anything else. The check looks at paths, block types and the base64 of each block, and adds no tool; the CLI parses each certificate where it first reads the roots, in `cluster sync`.
- **Three readers, no shared code.** OpenTofu, the inventory script and the CLI each read the same files in their own language, as they already each read `autark8s.yaml`. The alternative is the CLI reading them once and passing the text on. That would leave the OpenTofu validation, the test-only render root and a bare `ansible-playbook` run without the setting, since none of them goes through the CLI. Cost accepted: the rule "a path is relative to the project's root" lives in three places, held together by the check.
- **Nodes and the API server.** Built in iteration 1: how it works in [docs/project/talos.md](../../../docs/project/talos.md#trusted-roots), why in [decisions.md](decisions.md), "What a root file is, and how the nodes get it".
- **Hosts.** The inventory script passes the files' text to a new role, which writes them as one file where the host's trust store takes anchors, rebuilds the store, and restarts Alloy when the store changed. It owns that file, so a project that names no root leaves none.
- **Pods.** Flux sees only what is under `kubernetes/`, so `cluster sync` writes the roots there, as it writes the other files it derives from `autark8s.yaml`. The `trust-roots` component sits in the controllers layer whole: trust-manager, its CRDs as plain manifests with the chart's own turned off, the bundle, and one platform folder that lists every caller's patch, so a cluster that takes the component gets the patches a later iteration adds. It cannot sit in the configs layer: Alloy and the OpenBao snapshot job are in controllers, and configs starts only once controllers is ready. The CRDs are plain manifests because Flux refuses a bundle whose CRD the same layer has yet to install, as the Gateway API's and the Prometheus operator's are. The bundle reaches every namespace, so no namespace needs a label and a project's own apps can read it. A cluster takes it by itself: `cluster sync` adds it to the cluster's files when the project names a root and removes it when it names none, as it does TopoLVM by the cluster's data disks. Like TopoLVM it is not in the registry `autark8s add component` offers: no command takes its name. Where a caller takes its CA from a Secret, the bundle is written as a Secret in that namespace too.
- **What crosses a trust boundary.** A root is a public certificate, not a secret, and it travels in clear in the project's repository. Whoever can change the project can already change what its clusters run, so naming a root grants nothing new. What counts as a root is enforced by the check and again by each reader.
- **Reused:** the schema and its check, the topology module's reading of `autark8s.yaml`, the inventory script's group vars, `cluster sync`'s derived files and its adding of TopoLVM, cert-manager (always present), and the way a provider variant patches another part's HelmRelease.

## Iterations

The order they are built in, and the rules each one follows.

- **Iteration 1 is built:** it settled the setting. 2, 3 and 5 can be built side by side; 4 follows 3.
- **[#147](https://github.com/a-h-i/autark8s/issues/147) comes before iteration 4,** as its own piece: the demo needs a cluster issuer that takes certificates from the dev platform's ACME service.
- **Each iteration is one pull request** that changes the docs it affects and adds its release note.
- **Each "Done when" has two parts:** what the checks and tests show, and a named run on a live machine, by hand, with its evidence in the pull request. The dev platform's end-to-end run is not built, so nothing runs the live part by itself.
- **A caller that gets the bundle still reaches a public endpoint.** That is proven live once, in iteration 3, not for each caller.

### 1. Nodes and the API server trust the roots

- **Outcome:** A new cluster whose project names a root discovers its sign-in issuer behind that root, with no other setting.
- **Done when:** Checks: the module's tests show the document for a project with roots and none without, and the Talos validation accepts it. Live: a Talos cluster started with a root reaches an issuer behind it, and one started without does not.
- **Built:** the setting, its check, the topology module's reading and the Talos document. How each works is on the pages named in [the iteration's plan](iterations/1-nodes-trust-the-roots.md), "Where it will be described".

### 2. Hosts trust the roots

- **Outcome:** A host trusts a private root, so its Alloy can send to an ingest route behind one.
- **Holds:** The inventory's new group var; the `trust_roots` role and its place in the host playbook; its line on the hosts' pages.
- **Done when:** Checks: the role's tests show a named root in the store and a dropped one gone, and a run with no roots changes nothing. Live: the host VM run, whose HTTPS stand-ins already use a throwaway certificate, shows a host trusting that root.
- **Watch:**
  - Alloy reads the store when it starts, so it restarts when the store changed.
  - The role owns one file in the store, so a project that names no root leaves none.

### 3. Pods get a bundle, and logs reach a private store

- **Outcome:** A cluster's logs reach object storage behind a private root.
- **Holds:** The `trust-roots` component, all of it in the controllers layer; `cluster sync` writing the roots and adding or removing the component by the setting; trust-manager and the bundle; Loki's patch; every fixture cluster taking the component, as the fixture names a root; the component's page.
- **Done when:** Checks: the fixture's clusters render with Loki reading the bundle, and the CLI's tests cover a project with no root. Live: Loki writes to a store behind the root, and a cluster without the root still reaches a public endpoint.
- **Watch:**
  - Twelve callers replace their roots when given a CA, so the bundle always holds the public roots too.
  - Callers in the controllers layer need the bundle, and the configs layer starts only once controllers is ready: the bundle cannot sit in configs.
  - A strategic-merge patch replaces whole lists, such as Alloy's extra mounts.
  - A cluster that took the component early must get the patches a later iteration adds.
  - Taking a root away removes the component and the file `cluster sync` wrote.

### 3b. Metrics, traces and backups reach a private store

- **Outcome:** A cluster's metrics, traces, Postgres backups and OpenBao snapshots reach object storage behind a private root.
- **Holds:** The patches of Mimir, Tempo, the Postgres backups, which take the bundle as a Secret, and the OpenBao snapshot job.
- **Done when:** Checks: the fixture's clusters render with each caller reading the bundle, and unchanged without the component. Live: each of those callers writes to a store behind the root.
- **Watch:**
  - Mimir's and Tempo's CA settings are not confirmed at the pinned versions.
  - The Postgres backups read a Secret, not a ConfigMap.
  - The snapshot job's image reads a CA from its environment.

### 4. Sign-in and routes behind a private root

- **Outcome:** A person signs in to Grafana and Radar through an identity provider behind the root; a remote cluster's Alloy sends to the observability cluster; a new cluster's OpenBao takes sign-in.
- **Holds:** The patches of Grafana, Radar, OpenBao's first-time sign-in settings and Alloy on a cluster.
- **Done when:** Checks: the fixture renders each patch. Live: each sign-in works against the dev platform's identity provider, and a remote cluster's logs arrive.
- **Watch:**
  - Which Grafana setting verifies the issuer's certificate is not confirmed.
  - OpenBao's sign-in settings are written once, when the cluster is new.

### 5. Flux and the registry behind a private root

- **Outcome:** A cluster takes the platform's artifact and its images from parties behind the root.
- **Holds:** The CA for Flux's artifact sources; zot's sync.
- **Done when:** Designed when it is reached: the dev platform's end-to-end run decides what it needs first.
- **Watch:**
  - An artifact source takes its CA from a reference of its own, not from the `flux-system` Secret.

## Calls made without the user

1. Three readers of the files, with OpenTofu's in the topology module.
2. A root file holds only certificates, and every reader refuses one that holds more.
3. The whole component sits in the controllers layer.
4. The host role owns one file in the trust store.
5. The callers are split over iterations 3 to 5 by what they let a cluster do, not built in one pull request.
6. The facts stay in the dev platform's findings; only the decisions moved here.

## Left to the builder

- The file `cluster sync` writes, where under `kubernetes/` it goes, and how the bundle reads it.
- The trusted roots document's name.
- The role's file names in the trust store.
- How each caller's chart takes a CA file, and the patch's shape.
- The names of the check and of the group var.
