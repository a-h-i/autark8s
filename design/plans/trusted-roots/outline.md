# Trusted roots: outline

Agreed with the maintainer on 2026-12-17 and 2026-12-18.

## The problem

A project names a private root in `trust.roots`, but not every caller reads it yet. The sign-in of Grafana, Radar and OpenBao, a cluster's Alloy, Flux's artifact sources and zot's sync each check certificates against their own roots, so each refuses a party behind the project's root ([#456](https://github.com/a-h-i/autark8s/issues/456)).

- **Who needs it now:** the dev platform. It stands in for every outside party behind one private root, so a cluster there needs a patch by hand for each caller that is left.
- **Who it serves later:** a company with its own CA, and a setup with no public names. No adopter has asked.

## The outcome

A project names its roots once, and every caller the platform runs trusts them.

- **The signal:** a fixture project comes up on the dev platform with sign-in, certificates, logs and backups, and nothing in it is patched by hand for trust.
- **The demo:** on a workstation with the dev platform, add one line to `autark8s.yaml`, bring up a host and a cluster, sign in to Grafana through the local identity provider, and see the host's logs there.
- **A project that names no root** behaves as it does today.

## The first version

Every caller a project meets except those [out of scope](#out-of-scope), not only the three that stand before a first cluster: a host's Alloy sends to the cluster's ingest route, whose certificate comes from the cluster's issuer, so any project on the dev platform needs them all.

## Out of scope

- **OpenBao's sign-in on a cluster that already runs.** Its settings are written only when a cluster is new.
- **Forgejo's sign-in and object storage.** They read the system store of Forgejo's image; that trust stays the project's to set.
- **The workstation's tools.** They read the workstation's store, which is the adopter's to set; on the dev platform the root daemon does it.
- **A Git repository reached over HTTPS behind a private root.** Nothing on the dev platform needs it or can prove it: its Git service speaks SSH only. An adopter in that case uses the `ssh://` URL.
- **BuildKit in the Actions runners,** whose pulls and pushes are the project's to set.
- **The Actions runners' CA,** which serves GitHub Enterprise Server only; nothing stands in for it.
