# Packaging the host's collectors: plan

A plan, not a description of the repo: nothing here is built yet. Phase 1, the collectors' SELinux policy and the package repository, is built: [design/security/host-selinux.md](../../security/host-selinux.md).

**Goal:** the software Ansible installs on a host from outside AlmaLinux's repositories comes from the autark8s package repository as signed packages, each depending on its policy subpackage.

## Phase 2

- **What moves:** the smartctl exporter (today a tarball copied to `/usr/local/bin`), the libvirt exporter (today an unsigned upstream RPM), and the rest of that list, settled when the phase starts.
- **Each package depends on its collector's policy subpackage,** so the policy is there before the collector runs.
- **Each package is built, signed and published** as the policy packages are.
- **Not covered by [#174](https://github.com/a-h-i/autark8s/issues/174):** its `autark8s-host` package requires what a host needs, and leaves the libvirt exporter's downloaded RPM in its role.

## Open questions

- **A published, ready-to-go variant of the build images:** to study later.
