# talos-cluster

Applies each node's machine config, upgrades Talos, and bootstraps etcd and Kubernetes, once the VMs exist. It doesn't upgrade Kubernetes. The Talos client certificate and the drain kubeconfig are write-only, so neither reaches state.

- **Inputs:**
  - `cluster` and `vms`: the topology module's outputs;
  - `machine_configs` and `machine_secrets`: the talos-config module's outputs, both sensitive;
  - `installer_image`: the Image Factory installer for the Talos version in the topology;
  - `client_configuration`: a short-lived Talos client certificate from `autark8s cluster tofu`, ephemeral;
  - `vm_ids`: talos-vm's `domain_id`s, keyed by VM name.
- **Output:** `cluster_id`.
- **Provider:** `siderolabs/talos` 0.12.0.

## What it does

- **Orders the nodes after their VMs.** No `talos_machine` argument takes a VM ID, so `terraform_data.vms` holds `vm_ids`, and every `talos_machine` depends on it. The IDs are domain UUIDs, which survive restarts.
- **`talos_machine`, one per VM:**
  - applies the config through the Talos API, with the cluster's `api_host` as the endpoint and the VM's IP as the node;
  - compares the rendered config with the one in the state, not with the node, and applies a change in place. A plan doesn't show a change made on a node by hand: it stays until a change in git to that machine's config, other than the Kubernetes version, sends the whole config again ([how a node is changed](../../../docs/concepts/talos-linux.md#the-machine-config));
  - upgrades the node when `installer_image` changes, draining it first with a 1-hour admin kubeconfig signed from the cluster's secrets (the ephemeral `talos_cluster_kubeconfig`);
  - doesn't treat the node's Kubernetes version as drift (`ignore_kubernetes_upgrade_drift`).
- **`talos_cluster`:** bootstraps etcd on the first control plane, once, and waits until the cluster is healthy. Its health check requires the etcd members to be exactly the control-plane nodes.
  - ignores changes of `kubernetes_version`, so an apply doesn't upgrade Kubernetes; `talosctl` does, run by `autark8s cluster sync` or `autark8s cluster upgrade` ([upgrading Kubernetes](../../../docs/procedures/upgrade-kubernetes.md)).

## Tests

It has no `tofu test`: every resource talks to a live node. Only a live apply exercises it:

- `autark8s cluster tofu <cluster> -- plan -detailed-exitcode` exits 0 after an apply, and again after a VM restart.

## Known gaps

- No test runs without a cluster. A mistake here shows up only on a real apply.
