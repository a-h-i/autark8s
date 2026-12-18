# Trusted roots: plan

A plan, not a description of the repo. Nothing is built.

**Goal:** a project names its private CA roots once, and its hosts, nodes and pods trust them.

**Tracked in:** [#456](https://github.com/a-h-i/autark8s/issues/456).

**State:** the problem, the outcome and the names are agreed; the design and the iterations are a draft, with open questions at the end. The design: [design.md](design.md). The iterations: [iterations.md](iterations.md). The decisions: [decisions.md](decisions.md).

## The problem

A project whose identity provider, object storage, ACME server or registry serves a certificate from a private root CA cannot run a cluster's default path. The platform has no setting for a private root, and about fifteen callers each check certificates against their own bundle ([#456](https://github.com/a-h-i/autark8s/issues/456)).

- **Who needs it now:** the dev platform. It stands in for every outside party behind one private root, so no cluster there has sign-in, certificates or object storage without this.
- **Who it serves later:** a company with its own CA, and a setup with no public names. No adopter has asked.

## The outcome

A project names its roots once, and every caller the platform runs trusts them.

- **The signal:** a fixture project comes up on the dev platform with sign-in, certificates, logs and backups, and nothing in it is patched by hand for trust.
- **The demo:** on a workstation with the dev platform, add one line to `autark8s.yaml`, bring up a host and a cluster, sign in to Grafana through the local identity provider, and see the host's logs there.
- **A project that names no root** behaves as it does today.

## The first version

Every caller a project meets, not only the three that stand before a first cluster: a host's Alloy sends to the cluster's ingest route, whose certificate comes from the cluster's issuer, so any project on the dev platform needs them all.

## The names

An adopter's files carry these, so they are costly to change:

- **`trust.roots`** in `autark8s.yaml`: a list of PEM files in the project. A file can sit anywhere in the project; `trust.roots: [trust/company-root.pem]` is one example.
- **`trust-roots`:** the optional component.
- **No `trust` command** in the CLI.

## Out of scope

- **OpenBao's sign-in on a cluster that already runs.** Its settings are written only when a cluster is new.
- **Forgejo's sign-in and object storage.** They read the system store of Forgejo's image; that trust stays the project's to set.
- **The workstation's tools.** They read the workstation's store, which is the adopter's to set; on the dev platform the root daemon does it.
- **The issuer's ACME server and CA bundle as settings,** which is [#147](https://github.com/a-h-i/autark8s/issues/147).

## What it rests on

The facts were looked up for the dev platform and stay with it, in its [findings.md](../dev-platform/findings.md): "Which parts of autark8s need a private root", "Which callers add a root, and which replace their roots" and "A node's trusted roots reach the API server on Talos, tried".

## Open questions

1. **Does a cluster take the component by itself?** `cluster sync` already adds and removes TopoLVM from a cluster's files by its data disks. It could add `trust-roots` when the project names a root and remove it when it names none, with no `add component` step. Proposed: yes.
2. **Is #147 built before iteration 4?** The demo needs a cluster issuer that takes certificates from the dev platform's ACME service, which is #147. Proposed: yes, as its own piece.
3. **How are the API server's pods replaced on a cluster that already runs?** Nothing does it today. Proposed: iteration 1 finds the command, and a runbook names it; nothing automatic.
4. **The Postgres backups take their CA from a Secret.** The decision says the bundle is a ConfigMap. Proposed: the bundle is also written as a Secret in that namespace.
5. **Git over HTTPS and the Actions runners.** The dev platform's Git service speaks SSH only, and nothing stands in for GitHub Enterprise Server, so neither can be proven. Proposed: both leave the first version.
