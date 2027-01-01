# Removing a worker from a cluster

Takes one worker out of a cluster, and deletes its VM and disks.

- **You lose** the data on the worker's disks. Step 3 lists the volumes; each is yours to decide.
- **Leaves:** the other nodes as they were, and the host in `hosts`. With no VM of the cluster left there, you can [take it out](take-a-host-out-of-a-cluster.md).
- **A control plane** is another page: [move it](../runbooks/move-a-control-plane.md).
- **Time:** about 10 minutes on a small cluster, and the time to overwrite its disks: about 35 minutes for 300 GiB on a hard disk.

This was run on the dev platform with two workers, each with a data disk: the one that left was alone on its host, or beside a control plane. Hosts running other exclusive-CPU VMs were not run (step 6 stops if another node changes). **Stop if this worker is the cluster's last, or has its last data disk:** that was not run.

**Stop means:** answer no, change nothing more and push nothing. Until step 6 you can [undo what you did](#undo-it-until-step-6), but data that the drain discarded and claims you deleted don't come back. From step 6 on there are no steps yet: leave what is left as it is. If the host doesn't answer before you start, go to [a host doesn't come back](../troubleshooting/host-boot-and-unlock.md). **Stop if a result is not what a step says, or the worker's host doesn't answer.**

`<worker>` and its `<host>` are in `topology/clusters/<cluster>.yaml`; `<host address>` is `address` in `topology/hosts/<host>.yaml`. Work in the project's root, in one shell.

## 1. Take it out of the project

Remove `<worker>` from `topology/clusters/<cluster>.yaml`, with its pool if it was the only node there. Leave `hosts` as it is. Then:

```sh
autark8s cluster sync <cluster> --files-only
autark8s check --only topology-schema --only host-capacity --only cluster-files --only kustomize
```

- Expected: every check passes. **Commit, and don't push before step 7:** the cluster needs what the push takes away.
- **`kustomize` fails with `no matches for Id StorageClass`:** only this worker offered that class, and a patch of yours in `kubernetes/<cluster>/controllers/` names it. If the patch makes it the default, the cluster needs another first: undo this step's edits, name another class in the patch, push, and start again once Flux has applied it.

## 2. Cordon it

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl cordon <worker>
kubectl get nodes
```

- Expected: every node `Ready`, `<worker>` also `SchedulingDisabled`. New pods no longer start there, so no new claim chooses it. Running pods keep running.

### Undo it, until step 6

Undo only what you did yourself:

- **If you cordoned it in this step:** `kubectl uncordon <worker>`.
- **If you edited the project in step 1:** undo the edit, or revert its commit.

What the drain discarded and a deleted claim's data don't come back.

## 3. List its volumes, and decide

**Steps 6 and 7 delete what is left, without asking:** the disks, then TopoLVM's claims that chose this worker.

1. List what is on the worker:

   ```sh
   lists="$(
     kubectl get pv --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NAMESPACE:.spec.claimRef.namespace,CLAIM:.spec.claimRef.name,CLASS:.spec.storageClassName,NODE:.spec.nodeAffinity.required.nodeSelectorTerms" &&
       kubectl get pvc -A --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NAMESPACE:.metadata.namespace,VOLUME:.spec.volumeName,CLASS:.spec.storageClassName,NODE:.metadata.annotations.volume\.kubernetes\.io/selected-node" &&
       crd="$(kubectl get crd logicalvolumes.topolvm.io --ignore-not-found -o name)" &&
       { [ -z "$crd" ] || kubectl get logicalvolumes.topolvm.io --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NODE:.spec.nodeName"; }
   )" && { printf "%s\n" "$lists" | grep -wF -- "<worker>" || [ $? = 1 ]; } && echo "all lists read"
   ```

   - Expected: it ends with `all lists read`.
   - These lines count, by their last column; leave any other:
     - `PersistentVolume`: `operator:In values:[<worker>]` alone. If it names the worker otherwise, inspect `kubectl get pv <volume> -o yaml`: it counts if its data is there. Stop if you can't tell.
     - `PersistentVolumeClaim`: `<worker>`, if its volume counts or `kubectl get storageclass` shows `topolvm.io` for its class.
     - `LogicalVolume`: `<worker>`.

2. For each that counts, move the data away by its app's own means, or agree to lose it. The lists can't show `hostPath` data, or every volume made by hand: look, and decide.
   - **Check whether only `<worker>` offered a StorageClass:** assuming step 1's commit is still the latest one, inspect it:

     ```sh
     git show HEAD -- kubernetes/<cluster>/controllers/generated/storage-classes.yaml
     ```

     Check whether any app or PVC uses a removed class. **Stop if an app needs a class that only this worker offered.**

## 4. Drain it

**This discards data in `emptyDir` and generic ephemeral volumes.**

A pod with a volume on this worker does not move: it waits as `Pending` until its claim is deleted and made again elsewhere.

```sh
kubectl drain <worker> --ignore-daemonsets --delete-emptydir-data --timeout=10m
```

- Expected: `node/<worker> drained`.
- **It refuses a pod with no controller** (`cannot delete Pods that declare no controller`): nothing starts it elsewhere. Delete it if you can spare it and drain again, or go back.

## 5. Delete its volumes

1. Delete each claim that counts. **This can't be undone:**

   ```sh
   kubectl -n <namespace> delete pvc <claim>
   ```

   - Expected: it ends, though its pod still waits. If it hangs, a pod still runs with that claim. A StatefulSet makes a new, empty claim; another app needs one from you.
   - **A volume's claim with no line of its own** may be new: delete it only if `kubectl -n <namespace> get pvc <claim>` shows that volume.

2. List again, as in step 3. A class may keep the volume, and then TopoLVM its record. Delete each, and list again after it:

   ```sh
   kubectl delete pv <volume>
   ```

   ```sh
   kubectl delete logicalvolumes.topolvm.io <volume>
   ```

**Go on only when no line counts, and the last is `all lists read`.**

## 6. Delete the VM

**This can't be undone.** `--verbose` shows OpenTofu's whole plan, then the list and the question. Answer yes only when the plan's lines that start with `# module.` are exactly these:

```text
module.cluster.module.talos_cluster.terraform_data.vms                     updated in-place
module.cluster.module.talos_cluster.talos_machine.this["<worker>"]         destroyed
module.host["<host>"].module.vm["<worker>"].libvirt_domain.this            destroyed
module.host["<host>"].module.vm["<worker>"].libvirt_volume.system[0]       destroyed
module.host["<host>"].module.vm["<worker>"].libvirt_volume.data["<disk>"]  destroyed, for each of its data disks
module.host["<host>"].module.vm["<worker>"].libvirt_volume.config_iso      destroyed
module.host["<host>"].module.vm["<worker>"].terraform_data.config_iso      destroyed
module.host["<host>"].libvirt_network.out                                  destroyed, if no VM of the cluster is left there
module.host["<host>"].libvirt_volume.talos_iso                             destroyed, if no VM of the cluster is left there
Plan: 0 to add, 1 to change, ...
```

```sh
autark8s cluster sync <cluster> --verbose
```

- Below the list, `this deletes volumes of <cluster>` names the same disks and ISOs.
- **Answer no and stop** if a line is missing, or anything else would change: another node, `talos_cluster.this`, a DNS record (`dns: would`), or something created or replaced.
- Expected: `Apply complete!`. Each disk is overwritten with zeros before it is deleted.
- **If it fails with `was not deleted`,** the disk is still there: do what the message says. If it fails otherwise, stop.

## 7. Delete the node, then push

```sh
kubectl delete node <worker> --timeout=5m
```

- Expected: `node "<worker>" deleted`. **If it doesn't end, stop, and don't push:** the push can take away what the deletion waits for.

Now push, or merge, the commit of step 1 to `main`.

## 8. Check

```sh
kubectl get nodes
kubectl -n flux-system get kustomizations
ssh root@<host address> 'virsh list --all && lvs'
```

```sh
autark8s cluster sync <cluster>
```

- Expected: the other nodes, all `Ready`. Within 10 minutes, `flux-system` at the pushed commit and every Kustomization `True`. Nothing of `<worker>` on the host. `<cluster> matches its topology: nothing changed`; if it asks instead, answer no and stop.

Last, inspect your apps.
