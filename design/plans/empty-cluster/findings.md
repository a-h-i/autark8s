# Findings

Read on `main` at 352b4b9e and #2032 at d0607904, on 2026-12-30. The trials ran OpenTofu 1.13.13 and `siderolabs/talos` 0.12.0 in scratch folders.

## OpenTofu

- **Nothing carries `prevent_destroy`.** v0.2.0 removed it ([release notes](../../releases/v0.2.0.md)); no `.tf` file has it. The rule that took its place is in a project's `AGENTS.md`: never apply a plan that deletes a volume the person hasn't confirmed (`cli/internal/project/starter/AGENTS.md.tmpl:28`). `cluster sync` lists each such volume before it asks (`nameDeleted` in `cli/autark8s/cmd/cluster/sync.go`). #932 still states the old rule.
- **An emptied `hosts` can't tear down VMs.** The root makes one libvirt provider for each host in the file's `hosts` (`providers.tf` of each cluster root). Tried with a provider and a module that iterate as the root's do:
  - both lists emptied at once: `Error: Provider instance not present`, and nothing is destroyed;
  - only the module's list emptied: every resource is destroyed, and its destroy step runs. Emptying the providers' list afterwards changes nothing.
  - This is the order of [taking a host out of a cluster](../../../docs/procedures/take-a-host-out-of-a-cluster.md).
- **Two things in the modules refuse a cluster with no VM.** Tried with `tofu test` on `tofu/modules/cluster`, mocked providers, the fixture's `ci` applied in full and then emptied:
  1. the precondition `has no VM with role controlplane` (`tofu/modules/topology/outputs.tf`);
  2. behind it, `talos_cluster` requires `node`, which is null (`tofu/modules/talos-cluster/main.tf`).
  - With the precondition passing for `node_pools: {}` and `talos_cluster` under `lifecycle { enabled }` only for a cluster with VMs, both the file with hosts and the one without apply.
  - With `node_pools` misspelt as `node_pool`, the precondition still refuses.
- **`enabled` leaves a running cluster's plan alone, and `count` does not.** Tried on a `terraform_data` resource that exists: `enabled = true` gives `No changes`, `count = 1` gives a move to `[0]` and exit code 2, which sync reads as a change. The dev platform's tests also match the address without an index (`tests/e2e/cluster.sh:127`).
- **A module that counts VMs would take a typo for an empty cluster.** `tofu/modules/topology/main.tf` reads `try(local.raw.node_pools, {})`, so a missing or misspelt key gives no VMs.
- **Destroying the Talos resources contacts no node.** `Delete` of `talos_cluster` and `talos_image_factory_schematic` is empty, and that of `talos_machine` returns at once without `on_destroy`, which we don't set ([source](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/pkg/talos/talos_machine_resource.go#L771-L782)). So the API's DNS record can go first.
- **Shutting every VM down at once doesn't wait for a drain.** On ACPI, Talos shuts down with `Force: true`, which skips it ([source](https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/runtime/v1alpha1/v1alpha1_controller.go#L288-L295)). Read, not run.
- **What stays in the state** of an emptied cluster: `talos_image_factory_schematic` and `terraform_data.vms`. Neither is anything outside the state that has to be removed.

## The CLI

- **`cluster sync` stops at three places** on a cluster with no control plane: `apiRecord` (`cli/internal/dns/want.go`), the plan, and `holdSkew`, whose `Talosconfig` needs a first control plane (`cli/internal/access/access.go`).
- **`cluster sync` reads the file without the schema** (`topology.ReadCluster`), so it too sees no VM when `node_pools` is missing or misspelt.
- **DNS sync deletes the records its markers name and it no longer wants,** in the zones the cluster still states. It never deletes a zone or an app zone's delegation, and never revokes a grant ([DNS](../../../docs/project/dns.md#what-sync-makes-and-leaves-behind)).
- **The inventory's type assertions on `hosts` and `node_pools`** (`addCluster` in `cli/internal/ansible/inventory.go`) run after the schema. They hold while both are required, and would panic if either could be omitted.
- **An emptied cluster's vSwitch:** with #2032 `hetzner vswitch sync` relies on the schema's minimum alone. Its preview lists each server it would remove.
- **A cluster's age key is a recipient only under `kubernetes/<cluster>/`** (`cli/internal/project/sops.yaml.tmpl`), so no other secret has to be encrypted again.
- **A host file names no cluster,** so nothing is removed there, unlike what #932 says.
- **A cluster with its own `dns.tf`** has no records to state once it is empty, so its plan deletes them, and sync refuses such a plan (`refuseDNSDeletion`). Read, not run.
- **A zone the DNS sync reads must exist or be made** (`read` in `cli/internal/dns/plan.go`): one it may make is made again when it is missing, any other is an error.

## The host

- `host configure` removes the bridges and the API proxy the inventory no longer declares (roles `network` and `api_proxy`). It keeps a bridge while a VM has a port on it ([the procedure](../../../docs/procedures/put-a-cluster-on-a-vswitch.md)). It was not run on a host whose last cluster was emptied.

## Not checked

- A real teardown: no VM, state, DNS provider or Hetzner account was touched.
- `cluster tofu <cluster> -- destroy`.
