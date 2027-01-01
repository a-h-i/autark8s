# Replacing a control plane while etcd has quorum

- **The goal:** a cluster with three control planes that lost one control plane's VM has three again, with no restore.
- **Triggered by:** a control plane's VM and its volumes are gone, the other two control planes run and the API answers, and its host can run the replacement. Not sure? [A control plane has failed](../../troubleshooting/control-plane-failed.md).
- **Don't:** follow the restore page for lost quorum: it wipes a control plane's etcd data, and here that data is good. Follow this page from step 1 instead.
- **You lose:** nothing. Etcd keeps quorum on the two control planes that run, and one `cluster sync` makes the lost one again with the same name and address.
- **Time:** about 5 minutes on a small cluster.

This page was run with the VM and its volumes destroyed, and the replacement on the same host. With two of the three lost, etcd has no quorum: that is not this page.

You remove no etcd member, delete no node and leave the topology as it is.

**Stop means:** change nothing more, keep every disk, and leave running the control planes that run. If you are still in step 1, go back to [a control plane has failed](../../troubleshooting/control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 2 on, there are no steps for your case yet: leave everything as it is. **If a result is not what a step says, stop.**

`<cluster>` is the cluster, `<dead>` the lost control plane, `<host>` its host, `<dead ip>` its address and `<ip>` and `<other ip>` those of the two that run. An address is `10.32.<id>.<ip_last_octet>`, and `<pool>` is `<dead>`'s `storage_pool`, all from `topology/clusters/<cluster>.yaml`. If the host's name doesn't resolve, use the `address` in its own file, `topology/hosts/<host>.yaml`.

Run every command from the project's root, in one shell.

## 1. Check the case

1. Get Talos's credentials:

   ```sh
   export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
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

4. Check that the project is what was last applied. Nothing records that for you: ask whoever ran the last `cluster sync` of `<cluster>` that applied and finished for its commit, and whether the tree was clean.

   ```sh
   git log -1 --oneline
   git status --short
   ```

   - Expected: that commit, and no other output.
   - **Has anything in the project been merged or edited since that sync, or was anything uncommitted when it ran?** Yes, or not sure: **stop**. A clean tree now doesn't answer it. A sync applies the whole project, not only the replacement. A preview, or a sync answered no, is not an apply.

**This page puts the replacement on `<host>`, the lost one's.** If it has to go on another host, **stop**: that has not been run. The cluster keeps working on the two control planes that run, with none to spare.

## 2. Sync

```sh
autark8s cluster sync <cluster> --verbose
```

It shows OpenTofu's whole plan, then a short list, and asks `make these changes to <cluster>?`. **Answer yes only when the plan's changes are exactly these five and no DNS record changes:**

```text
module.cluster.module.talos_cluster.terraform_data.vms will be updated in-place
module.host["<host>"].module.vm["<dead>"].libvirt_domain.this will be created
module.host["<host>"].module.vm["<dead>"].libvirt_volume.config_iso will be created
module.host["<host>"].module.vm["<dead>"].libvirt_volume.system_controlplane[0] will be created
module.host["<host>"].module.vm["<dead>"].terraform_data.config_iso must be replaced
```

- The plan ends `4 to add, 1 to change, 1 to destroy`.
- Above the plan, OpenTofu may say that `<dead>`'s domain or volumes have `been deleted`: that is the loss.
- **Otherwise answer no and stop.** So too if one of the five is missing, or the plan changes a Talos machine, the resource `talos_cluster.this`, a file or another node or host.
- **If the apply fails, stop here,** and don't run the sync again. There are no steps for this yet: leave every control plane and disk as it is.

## 3. Check

Items 1 and 2 hold within 5 minutes of the apply's end. Until then, run a command again.

1. Ask etcd for its members:

   ```sh
   talosctl -n <ip> etcd members
   ```

   - Expected: three members, `LEARNER` `false`, `<dead>` among them with a new ID. No member has the ID you noted.
   - **Stop** if, after those 5 minutes, a member is extra or missing, the old ID is still listed or one is still a learner. Remove no member by its name, and don't run the recovery again: there are no steps for this yet.

2. Check the cluster:

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   talosctl -n <dead ip>,<ip>,<other ip> etcd status
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   ```

   - Expected: every control plane answers `etcd status`, every node is `Ready` and every Kustomization `True`.

3. Sync once more:

   ```sh
   autark8s cluster sync <cluster>
   ```

   - Expected: `<cluster> matches its topology: nothing changed`. If it asks to make changes instead, answer no and **stop**. Where the nodes run an older version than `kubernetes_version`, this sync offers the [Kubernetes upgrade](../../procedures/upgrade-kubernetes.md): if the question is only `upgrade <cluster> to Kubernetes <version>?`, answer `no` here (it ends with `nothing changed: <cluster> still runs Kubernetes <old>`) and run the upgrade after this check; if it adds `and then make these changes`, answer `no` and stop.

Last, inspect the cluster's health: deployments, pods and the rest, across the cluster. A pod on the new control plane can take a few minutes more to start.

## What was not run

- A replacement on another host than the lost one's.
- A disk that failed, rather than was deleted.
- A control plane lost while a change was being applied.
- Two control planes lost.
