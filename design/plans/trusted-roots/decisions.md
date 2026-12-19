# Trusted roots: decisions

The decisions in force. A changed decision is edited in place.

## The setting and the component

### A project names its private root once, and an optional component hands it to the pods

- **Decided (Ahmed):** a project names its private roots once, for every cluster and host: a setting in `autark8s.yaml` that lists PEM files in the project. Not once for each cluster, and not once for each caller. (2026-12-17)
  - **Its name (Ahmed, 2026-12-17):** the key `trust.roots`, such as `trust.roots: [trust/company-root.pem]`. The CLI gets no `trust` command; the word is kept for CA roots, and the command that reads a Git host's SSH keys is `autark8s repo host-keys` (#440).
  - **Why once:** about fifteen callers need the root (#456), and an adopter with a company CA has one answer for all of them.
  - **Rejected:** a fixed path with no setting, which `autark8s.yaml` would not show; the PEM text inline in `autark8s.yaml`, which is long and awkward to compare.
- **Decided (Ahmed):** the pods get the root through an optional component that a cluster takes when its project names a root. A project that names none runs as it does today. (2026-12-17)
  - **Its name (Ahmed, 2026-12-17):** `trust-roots`.
  - **What it holds:** trust-manager, with one bundle of its public roots and the project's, written as a ConfigMap into every namespace (Ahmed, 2026-12-18, with the plan's approval: no namespace needs a label, and a project's own apps can read it; rejected, only namespaces that have a caller, which needs a label on each); and for each caller the patch that points its CA setting at that bundle.
  - **Why a bundle with the public roots:** twelve of the callers replace their roots when given a CA (dev platform findings.md, "Which callers add a root, and which replace their roots"). Given the private root alone, a caller whose party has a public certificate would refuse it: an internal identity provider beside a provider's object storage.
  - **Rejected, always on:** every cluster running trust-manager and every caller reading its bundle. It is one shape to test, and it changes which public roots every adopter's callers trust, for a setting most never use.
  - **Cost accepted:** each caller has two shapes, and the dev platform always runs the one fewer adopters do.
- **Outside the component:**
  - **The nodes and the API server:** the Talos module renders a trusted roots document from the same setting. It adds to the node's roots, and the API server's pod reads the node's (dev platform findings.md, "A node's trusted roots reach the API server on Talos, tried"), so the authenticator needs no `certificateAuthority`.
  - **Hosts:** a role puts the roots in the host's trust store, which Alloy reads.
  - **The workstation's tools** read the workstation's store. That stays the adopter's to set; on the dev platform the root daemon does it.
- **The first version covers every caller a project meets,** not the three that stand before a first cluster: a host's Alloy sends to the cluster's ingest, whose certificate comes from the cluster's issuer, so any project on the dev platform needs it (Ahmed, 2026-12-17).
- **Left for later:** OpenBao's sign-in on a cluster that already runs, whose settings are written only when a cluster is new.
- **A cluster that already runs** takes a root only once its API server pods are replaced: a running one does not read a root added to its node.
- **Why it is built at all:** the dev platform stands in for every outside party behind one private root, so no cluster there has sign-in, certificates or object storage without it. For an adopter it serves a company CA, and a setup with no public names; no adopter has asked.

### What a root file is, and how the nodes get it

- **Decided (the plan of iteration 1, 2026-12-18):** one trusted roots document for all the roots, named `autark8s-trust-roots`, not one per file.
  - **Why:** Talos adds every document's certificates alike, so one per file buys nothing. One fixed name is the one a project's own patch must not reuse, and renaming a file changes no document.
  - **Rejected:** one document per file, named after it.
- **Decided (the plan of iteration 1, 2026-12-18):** a file may hold several certificates.
  - **Why:** a company CA's export often holds its root with intermediates, and a node's bundle takes them all. An adopter commits the export as it is.
  - **Rejected:** one certificate per file, which makes an adopter split an export.
- **Decided (the plan of iteration 1, 2026-12-18):** `examples/reference` names no root; the fixture project does.
  - **Why:** the reference is a project on public CAs, and adopters copy it: a root there would be trusted by clusters that have no use for it.
- **Decided (the plan of iteration 1, 2026-12-18):** the topology module refuses a bad file itself, at plan time, besides the `trust-roots` check, by the same rules.
  - **Why:** the check does not run before every command, and a bad file would otherwise reach every node's config. The Go reader of iteration 3 refuses in the same way.
  - **Cost accepted:** OpenTofu cannot resolve a symlink, so only the check refuses a symlink that leaves the project.

### A cluster takes the component by itself

- **Decided (Ahmed, 2026-12-18):** `cluster sync` adds `trust-roots` to a cluster's files when the project names a root, and removes it when it names none. There is no `add component` step.
- **Why:** naming a root is then the only step, as the outcome asks. `cluster sync` already adds and removes TopoLVM by a cluster's data disks.
- **Rejected:** `autark8s add component trust-roots`, with a check that the two agree. It leaves a state the adopter must notice: roots named, component missing, and pods that trust nothing new.

### The bundle is also a Secret, in every namespace

- **Decided (Ahmed, 2026-12-19):** one Bundle, `autark8s-trust-roots`, with a ConfigMap target and a Secret target of that name, key `bundle.pem`, in every namespace. trust-manager may create, patch and delete that one Secret and no other.
- **Why:** adopters run more than Postgres: other apps, plugins, databases such as MySQL. The platform can then tell any adopter one thing to do: mount the ConfigMap, or name the Secret.
- **Cost accepted:** on a cluster whose project names a root, trust-manager's service account can read every Secret. RBAC cannot narrow that: the informer lists Secrets cluster-wide. It may create, patch and delete only Secrets named `autark8s-trust-roots`: a create of another name is refused (tried on an API server, 2026-12-19, on round 1 of the review of #777).
- **The platform patches only its own apps (the lead, for Ahmed, 2026-12-19):** the Postgres backups' patch names the platform's stores; an adopter names the Secret on their own. Rejected, a patch by kind: it would replace an `endpointCA` an adopter set, and narrow can be widened later where the reverse cannot.
- **Rejected:** a second Bundle that writes the Secret only into namespaces with a label: the same authority, and two more names an adopter types. No Secret from trust-manager, with the Secret made another way: unproven. Leaving the Postgres backups out of 3c.

## What the first version leaves out

### A running cluster's API server is restarted by hand

- **Decided (Ahmed, 2026-12-18):** a runbook names the command that replaces the API server's pods after a root changes on a cluster that already runs. The command, found by trying it, is `talosctl restart --namespace cri kube-system/kube-apiserver-<node>` on each control plane ([docs/project/talos.md](../../../docs/project/talos.md#a-cluster-that-already-runs)). Nothing does it automatically.
- **Why:** a new cluster needs nothing, and that is the dev platform's case and the common one.
- **Rejected:** `cluster sync` replacing the pods itself, which restarts a control plane as a side effect of a settings change.

### Git over HTTPS and the Actions runners

- **Decided (Ahmed, 2026-12-18):** a Git repository reached over HTTPS behind a private root, and the Actions runners' CA, are not in the first version.
- **Why:** neither can be proven: the dev platform's Git service speaks SSH only, and nothing stands in for GitHub Enterprise Server. An adopter with such a Git host uses the `ssh://` URL.
- **This narrows** "the first version covers every caller a project meets".

### #147 comes before iteration 4

- **Decided (Ahmed, 2026-12-18):** the issuer's ACME server and CA bundle as settings (#147) is built as its own piece before iteration 4.
- **Why:** the demo needs a cluster issuer that takes certificates from the dev platform's ACME service.

## Iteration 3 is cut in two (2026-12-18)

Source: the lead, in the maintainer's place, with the plan of iteration 3.

- Decision: iteration 3 brings the component and Loki; a new iteration 3b brings Mimir, Tempo, the Postgres backups and the OpenBao snapshot job.
- Why: the component, the CLI's reader and five callers are too much for one review, and one caller proves the mechanism before four copy it.
- Rejected: the component alone first. Nothing would use the bundle, and a pull request brings only what it uses.

## Each layer with a caller lists the callers' Component (2026-12-18)

Source: Ahmed, 2026-12-18, on the builder finding.

- Decision: `cluster sync` adds `../../autark8s/controllers/trust-roots/callers` under `components:` of the cluster's own `apps/kustomization.yaml` while the project names a root and the cluster has that file, and takes it out when it names none, naming both in its plan output. The controllers layer gains the same line with its first caller. trust-manager, the roots and the Bundle stay in `controllers/generated/`.
- Why: a Component patches only what the build that lists it holds; listed in the generated folder it reached no caller, not Loki in the apps layer, not Alloy in the generated folder's parent. The line matches how `cluster sync` already lists `generated`, the patches stay plain files in one platform folder that later releases extend, and `cluster sync --check` catches a cluster that lacks the line.
- Rejected: a Component in `<cluster>.autark8s.yaml` that appends `spec.patches` to the layers' Flux Kustomizations, as `helm-defaults` does: one entry for every layer, but each caller's patch becomes text inside another patch, and it changes the file the CLI manages for Flux. A generated Component folder in each layer: the same line in the layer's kustomization, and more files.

## Taking the last root away removes the bundle (2026-12-18)

Source: Ahmed, 2026-12-18, on round 1 of the review of #731.

- Decision: with the last root gone, `cluster sync` removes trust-manager, the Bundle and so the ConfigMap `autark8s-trust-roots` from every namespace. It says so before the plan applies, naming what a pod of the adopter's own that mounts it then does, and the capability page tells adopters to mount it with `optional: true`.
- Why: the design takes the component away with the roots, and a bundle left behind would hold only public roots while looking like the project's.
- Rejected: keeping the ConfigMap after the roots go, which leaves an object no part manages.

## The bundle's ConfigMap is `autark8s-trust-roots` (2026-12-18)

Source: Ahmed, 2026-12-18, on round 2 of the review of #731.

- Decision: the Bundle, and so the ConfigMap it writes into every namespace, is named `autark8s-trust-roots`; its key stays `bundle.pem`.
- Why: trust-manager takes over an unlabelled ConfigMap of the target's name that a namespace already holds, and when the root goes the garbage collector deletes it with the adopter's keys; a name that is plainly the platform's keeps that from happening by accident. The other names stay: the Bundle is a trust-manager object only the platform makes, and `project-roots` lives in the platform's own `trust-manager` namespace.
- Rejected: `trust-roots`, a generic name an adopter's app or another chart could already use.

## Iteration 3b is cut by mechanism (2026-12-18)

Source: Ahmed ("Split it, perhaps even further if it will improve code and review quality").

- Decision: 3b brings Mimir and Tempo; 3c brings the Postgres backups and the OpenBao snapshot job.
- Why: Mimir and Tempo copy Loki's patch. The other two differ: a Secret, a CA through the environment, and the first caller in the controllers layer.
- Rejected: all four in one pull request.
