# OpenTofu

Why the repo creates its VMs and clusters with OpenTofu and not Terraform, what it uses of it, and what that costs.

OpenTofu is the open-source fork of Terraform, run by the Linux Foundation. The two share the language, the providers, the state format and the workflow, which is why names such as `.terraform/` and `terraform_data` appear here. Each has since added features of its own.

## 1. The rules

| Rule                                          | Enforced by                                                                                                                          |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| State and plans are never written unencrypted | `autark8s tofu`, `cluster tofu` and `cluster sync`, which set `enforced = true` for both ([secrets.md](secrets.md#5-opentofu-state)) |
| A root needs OpenTofu 1.11 or later           | `required_version` in each `tofu/clusters/<cluster>/versions.tf`                                                                     |

## 2. The reason: state encryption

- **The cluster's keys are in state, and nothing can keep them out.** The Talos secrets bundle holds the CA keys for Talos, Kubernetes and etcd. The providers store the decrypted bundle, and every machine config rendered from it, in state.
- **OpenTofu encrypts state and plans on the workstation,** before they reach the bucket ([docs](https://opentofu.org/docs/language/state/encryption/)). The bucket then holds only ciphertext.
- **Terraform leaves encryption to the backend** ([docs](https://developer.hashicorp.com/terraform/language/state/sensitive-data)), so anyone who can read the bucket could read those keys.

## 3. What else the repo uses

- **A provider with `for_each`:** `tofu/clusters/<cluster>/providers.tf` creates one libvirt provider per host of the cluster, from the topology. Terraform's provider block has no `for_each`, so each host would need a block written by hand.
- **Ephemeral values and write-only arguments:** the short-lived Talos credentials an apply needs never enter state (`tofu/modules/talos-cluster`). Terraform has these too; they are why the roots need 1.11.

## 4. What it costs

- **A root here doesn't run on Terraform:** it uses what only OpenTofu has.
- **Vendor docs say "Terraform".** They apply unchanged to what the two tools share.
- **Providers come from OpenTofu's registry,** `registry.opentofu.org`: `siderolabs/talos`, `dmacvicar/libvirt` and `carlpett/sops`.
- **A new root's lock file is a copy the CLI brings,** `cli/internal/project/tofu/.terraform.lock.hcl`, so `cluster add` downloads no provider. Renovate renews it in the pull request that moves `versions.tf.tmpl` beside it and the modules. The test of `cluster add` (`mise-tasks/tests/manage-clusters/cluster-add`) fails when they name different versions.
- **`update` moves the three providers of an existing root** in `versions.tf` and the lock file together, from the same copy (`cli/internal/tofu/move_providers.go`). The modules pin exact versions, so a root on others can't be initialised, and its number is never an adopter's choice to keep. An entry that is at its version already stays, also a short one.
  - **The binary that does it is the target release's own:** `update` hands off to that CLI, so the copy is that release's.
  - **The cost:** it runs in the target's commit alone. An update that ends early, at a version that must be deployed on its own, leaves the providers of that version to `autark8s update --to <that version>`.
  - **Rejected:** running `tofu init -upgrade` in the update, which needs every provider's download, and moves an adopter's own providers.
- **No hosted service** comes with the project. None is needed: encrypted state can sit in any bucket.

[research/opentofu-providers.md](research/opentofu-providers.md) has the providers' facts.
