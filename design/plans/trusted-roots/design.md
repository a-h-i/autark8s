# Trusted roots: the high-level plan

Status: draft

**The plan:** [README.md](README.md). **The iterations:** [iterations.md](iterations.md). **The decisions:** [decisions.md](decisions.md).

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
- **What counts as a root.** A file in which every PEM block is a `CERTIFICATE`. A check refuses a path that is missing or leaves the project, and a file with any other block, such as an export that carries its private key. The check does not run before every command, so each reader also keeps only `CERTIFICATE` blocks and refuses a file that holds anything else. The check parses in Go, in the CLI; no tool is added.
- **Three readers, no shared code.** OpenTofu, the inventory script and the CLI each read the same files in their own language, as they already each read `autark8s.yaml`. The alternative is the CLI reading them once and passing the text on. That would leave the OpenTofu validation, the test-only render root and a bare `ansible-playbook` run without the setting, since none of them goes through the CLI. Cost accepted: the rule "a path is relative to the project's root" lives in three places, held together by the check.
- **Nodes and the API server.** The topology module, which already reads `autark8s.yaml` for a cluster and for the test-only render root, reads the files; the cluster module passes their text to `talos-config`, which renders one trusted roots document for every node, and none when the list is empty. Talos adds them to the node's roots, which image pulls and the API server's pod read.
- **Hosts.** The inventory script passes the files' text to a new role, which writes them as one file where the host's trust store takes anchors, rebuilds the store, and restarts Alloy when the store changed. It owns that file, so a project that names no root leaves none.
- **Pods.** Flux sees only what is under `kubernetes/`, so `cluster sync` writes the roots there, as it writes the other files it derives from `autark8s.yaml`. The `trust-roots` component sits in the controllers layer whole: trust-manager, its CRDs as plain manifests with the chart's own turned off, the bundle, and one platform folder that lists every caller's patch, so a cluster that takes the component gets the patches a later iteration adds. It cannot sit in the configs layer: Alloy and the OpenBao snapshot job are in controllers, and configs starts only once controllers is ready. The CRDs are plain manifests because Flux refuses a bundle whose CRD the same layer has yet to install, as the Gateway API's and the Prometheus operator's are. The bundle reaches every namespace, so no namespace needs a label and a project's own apps can read it. This is proposed: the decision says each namespace that has a caller. A cluster takes it by itself: `cluster sync` adds it to the cluster's files when the project names a root and removes it when it names none, as it does TopoLVM by the cluster's data disks. Like TopoLVM it is not in the registry `autark8s add component` offers: no command takes its name. Where a caller takes its CA from a Secret, the bundle is written as a Secret in that namespace too.
- **What crosses a trust boundary.** A root is a public certificate, not a secret, and it travels in clear in the project's repository. Whoever can change the project can already change what its clusters run, so naming a root grants nothing new. What counts as a root is enforced by the check and again by each reader.
- **Reused:** the schema and its check, the topology module's reading of `autark8s.yaml`, the inventory script's group vars, `cluster sync`'s derived files and its adding of TopoLVM, cert-manager (always present), and the way a provider variant patches another part's HelmRelease.

## Calls made without the user

1. Three readers of the files, with OpenTofu's in the topology module.
2. A root file holds only certificates, and every reader refuses one that holds more.
3. The whole component sits in the controllers layer, and the bundle reaches every namespace.
4. The host role owns one file in the trust store.
5. The callers are split over iterations 3 to 5 by what they let a cluster do, not built in one pull request.
6. The facts stay in the dev platform's findings; only the decisions moved here.

## Left to the builder

- The file `cluster sync` writes, where under `kubernetes/` it goes, and how the bundle reads it.
- The trusted roots document's name.
- The role's file names in the trust store.
- How each caller's chart takes a CA file, and the patch's shape.
- The names of the check and of the group var.
