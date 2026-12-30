# Outline

Decided by the maintainer on 2026-12-30.

- **A cluster file with no host is valid everywhere:** inventory, `check`, `cluster sync`, `hetzner vswitch sync` and OpenTofu.
- **Its results are intended.** The inventory gives the cluster no bridge and no API proxy. `hetzner vswitch sync` detaches the servers no cluster lists any more. OpenTofu tears down the VMs.
- **The refusal in `host remove`** to leave a cluster with no host or VM ([#2032](https://github.com/a-h-i/autark8s/pull/2032)) is a stopgap, and is lifted here.
- **Validation in tiers** goes only as far as this needs: a file can be valid for `host remove` to leave and for `check` to pass with a warning, while a command that needs more says so.

**Why:** nothing removes a cluster today. A cluster file that was emptied fails `check` and stops every host playbook of the project, and `cluster sync` refuses it.

**Out of scope:** removing the cluster that receives the other clusters' telemetry, and moving a cluster's data elsewhere.
