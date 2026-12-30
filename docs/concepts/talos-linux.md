# Talos Linux

Every node of a cluster is a VM that runs Talos Linux: an operating system for Kubernetes and nothing else. [design/control-plane.md](../../design/control-plane.md#2-what-runs-there) says what runs on a control plane.

## No SSH

- A node has no shell and no SSH. It is managed through the Talos API, on port 50000.
- `talosctl` is the client. `autark8s cluster talosconfig <cluster>` makes it a talosconfig: a client certificate from the cluster's OS CA, valid 12 hours (`--hours` changes it), written to the cluster's runtime folder (`autark8s cluster runtime-folder <cluster>` prints it). The command prints the file's path.
- It needs your age key, because the CA is in `talos/<cluster>/secrets.sops.yaml`. A certificate can't be revoked, so the short life is how access ends ([design/sign-in-and-roles.md](../../design/sign-in-and-roles.md#4-admins)).
- The API's name, `api_hostname`, reaches a host's proxy first ([networks](networks.md#the-api-name-and-the-api-proxy)).

## The machine config

- A node's settings are its machine config. OpenTofu renders one per VM from the topology and the cluster's Talos secrets, and the apply gives each VM its config.
- Change it in git and through `autark8s cluster sync <cluster>`, never by hand on the node with `talosctl edit` or `talosctl patch`. For settings of your own, add a patch under `talos/<cluster>/patches/` ([Talos](../project/talos.md#clusterpatches-the-clusters-own-patches), [OpenTofu roots and state](opentofu-roots-and-state.md)).
- The Talos and Kubernetes versions are the cluster's file, `talos_version` and `kubernetes_version` ([Topology](../project/topology.md)). Moving a running cluster's `kubernetes_version` is an [upgrade](../procedures/upgrade-kubernetes.md), one component and one node at a time, which `autark8s cluster sync <cluster>` runs before its other changes; `autark8s cluster upgrade <cluster>` runs it alone.
- The Talos secrets bundle is made once per cluster, by `autark8s cluster add`, and is encrypted to the admins.

## Where to go next

- [Talos](../project/talos.md): the folder, the patches, and reaching a cluster.
- [Hosts, clusters and nodes](hosts-clusters-and-nodes.md): where a node sits.
