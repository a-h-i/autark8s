# Replacing a control plane while etcd has quorum

- **The goal:** a cluster with three control planes that lost one control plane's VM has three again, with no restore.
- **Triggered by:** a control plane's VM and its volumes are gone, its host lost them or they were deleted, the other two control planes run and the API answers, and that host can run the replacement. Not sure which case you are in: [a control plane has failed](../troubleshooting/control-plane-failed.md). This page was run on the dev platform, with the VM and its volumes destroyed, and the replacement on the same host.

Etcd with three members keeps its quorum on two, and the cluster's state is on the two that run: nothing is restored. **Don't follow [the restore page](restore-etcd-after-quorum-is-lost.md):** it wipes a control plane's etcd data, and here that data is good. With two of the three lost, etcd has no quorum: that is not this page.

One `cluster sync` makes the lost control plane again, with the same name and address. You remove no etcd member, delete no node and leave the topology as it is.

**Stop means:** change nothing more, keep every disk, and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions). Never attach a secret there. **If a result is not what a step says, stop.**

`<cluster>` is the cluster, `<dead>` the lost control plane, `<host>` its host, `<dead ip>` its address and `<ip>` and `<other ip>` those of the two that run. An address is `10.32.<id>.<ip_last_octet>`, and `<pool>` is `<dead>`'s `storage_pool`, all from `topology/clusters/<cluster>.yaml`. Run every command from the project's root, in one shell.

## 1. Check the case

1. Get Talos's credentials:

   ```sh
   export TALOSCONFIG=/dev/null
   config="$(autark8s cluster talosconfig <cluster>)" &&
     export TALOSCONFIG="$config"
   ```

2. Ask each control plane that runs about etcd:

   ```sh
   talosctl -n <ip> etcd status
   talosctl -n <other ip> etcd status
   talosctl -n <ip> etcd members
   talosctl -n <other ip> etcd members
   ```

   - Expected: both answer `etcd status`, each with its own ID under `MEMBER`, nothing under `ERRORS` and the same ID under `LEADER`, which is the `MEMBER` of one of the two. Both list the three control planes, with the same ID for each, `LEARNER` `false`.
   - **Stop** on no answer within a minute, a disagreement, of IDs too, or anything unclear. A command can hang: end it with Ctrl-C. A sync runs without quorum too, and says nothing about it.
   - Note the ID of `<dead>`'s member.

3. Check that all of `<dead>` is gone. The second command is meant to fail.

   ```sh
   ssh root@<host> 'virsh list --all && virsh vol-list images && virsh vol-list <pool>'
   talosctl -n <dead ip> etcd status
   ```

   - Expected: the three lists, none with a line that names `<dead>`, and an error from `<dead ip>`.
   - **Stop** if a VM or a volume of `<dead>` is left, or the host doesn't answer.

4. Check that the project is what you last applied: your own record names the commit of your last `cluster sync` of `<cluster>` that applied and finished, from a clean tree.

   ```sh
   git log -1 --oneline
   git status --short
   ```

   - Expected: that commit, and no other output.
   - **Has anything in the project been merged or edited since your last successful sync of this cluster, or was anything uncommitted when you ran it?** Yes, or not sure: **stop**. A sync applies the whole project, not only the replacement. A preview, or a sync you answered no to, is not an apply.

**This page puts the replacement on `<host>`, the lost one's.** If it has to go on another host, **stop**: that has not been run. The cluster keeps working on the two control planes that run, with none to spare.

## 2. Sync

```sh
autark8s cluster sync <cluster>
```

It shows a plan and asks `make these changes to <cluster>?`. **Answer yes only when the plan's changes are exactly these six and no DNS record changes:**

```text
module.cluster.module.talos_cluster.terraform_data.vms will be updated in-place
module.host["<host>"].module.vm["<dead>"].libvirt_domain.this will be created
module.host["<host>"].module.vm["<dead>"].libvirt_volume.config_iso will be created
module.host["<host>"].module.vm["<dead>"].libvirt_volume.system_controlplane[0] will be created
module.host["<host>"].module.vm["<dead>"].terraform_data.config_iso will be replaced due to changes in replace_triggered_by
module.host["<host>"].module.vm["<dead>"].terraform_data.system_disk will be updated in-place
```

- The plan ends `4 to add, 2 to change, 1 to destroy`.
- Above the plan, OpenTofu may say that `<dead>`'s domain or volumes have `been deleted`: that is the loss.
- **Otherwise answer no and stop.** So too if one of the six is missing, or the plan changes a Talos machine, the resource `talos_cluster.this`, a file or another node or host.
- **If the apply fails, stop.** Don't run the sync again.

## 3. Check

Items 1 and 2 hold within 5 minutes of the apply's end. Until then, run a command again.

1. Ask etcd for its members:

   ```sh
   talosctl -n <ip> etcd members
   ```

   - Expected: three members, `LEARNER` `false`, `<dead>` among them with a new ID. No member has the ID you noted.
   - **Stop** on an extra or a missing member, the old ID, or a learner still there after 5 minutes. Remove no member by its name, and don't run the recovery again.

2. Check the cluster:

   ```sh
   export KUBECONFIG=/dev/null
   eval "$(autark8s cluster kubeconfig <cluster>)"
   talosctl -n <every control plane's ip> etcd status
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   ```

   - Expected: every control plane answers `etcd status`, every node is `Ready` and every Kustomization `True`.

3. Sync once more:

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: `<cluster> matches its topology: nothing changed`. If it asks to make changes instead, answer no and **stop**.

Last, inspect the cluster's health: deployments, pods and the rest, across the cluster.

## What was not run

- A replacement on another host than the lost one's.
- A disk that failed, rather than was deleted.
- A control plane lost while a change was being applied.
- Two control planes lost.
