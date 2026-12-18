# Trusted roots: outline

Agreed with Ahmed on 2026-12-17 and 2026-12-18.

## Why

A project whose identity provider, object storage, ACME server or registry serves a certificate from a private root CA cannot run a cluster's default path: the platform has no setting for a private root, and about fifteen callers each check certificates against their own bundle ([#456](https://github.com/a-h-i/autark8s/issues/456)).

- **Who needs it now:** the dev platform. It stands in for every outside party behind one private root, so no cluster there has sign-in, certificates or object storage without this.
- **Who it serves later:** a company with its own CA, and a setup with no public names. No adopter has asked.

## Outcome

A project names its roots once, and every caller the platform runs trusts them.

- **The signal:** a fixture project comes up on the dev platform with sign-in, certificates, logs and backups, and nothing in it is patched by hand for trust.
- **A project that names no root** behaves as it does today.

## The demo moment

On a workstation with the dev platform: add one line to `autark8s.yaml`, bring up a host and a cluster, sign in to Grafana through the local identity provider, and see the host's logs there.

## The first version

Every caller a project meets, not only the three that stand before a first cluster: a host's Alloy sends to the cluster's ingest route, whose certificate comes from the cluster's issuer, so any project on the dev platform needs them all.

## Left out

- **OpenBao's sign-in on a cluster that already runs.** Its settings are written only when a cluster is new.
- **Forgejo's sign-in and object storage.** They read the system store of Forgejo's image; that trust stays the project's to set.
- **The workstation's tools.** They read the workstation's store, which is the adopter's to set; on the dev platform the root daemon does it.
- **The issuer's ACME server and CA bundle as settings,** which is [#147](https://github.com/a-h-i/autark8s/issues/147).

## Choices costly to reverse

An adopter's files carry these names:

- **`trust.roots`** in `autark8s.yaml`: a list of PEM files in the project, such as `trust.roots: [trust/company-root.pem]`.
- **`trust-roots`:** the optional component.
- **No `trust` command** in the CLI.
