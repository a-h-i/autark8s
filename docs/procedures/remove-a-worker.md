# Removing a worker from a cluster

Takes one worker out of a cluster. Its pods move to the others, and its VM and disks are deleted.

- **You lose** the data on the worker's disks. Step 3 lists the volumes: what becomes of each is yours to decide.
- **Leaves:** the other nodes as they were, and the host in `hosts`.
- **A control plane** is another page: [move it](../runbooks/move-a-control-plane.md).
- **Time:** about 10 minutes on a small cluster.

This was run on the dev platform with two workers, each with a data disk. The one that left was once alone on its host, once beside a control plane. **Stop if this worker is the cluster's last, or has its last data disk:** that was not run.

**Stop means:** answer no, change nothing more, push nothing, and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), never with a secret. **Stop if a result is not what a step says, or the worker's host doesn't answer.**

`<worker>` is the worker and `<host>` its host, from `topology/clusters/<cluster>.yaml`. Work in the project's root, in one shell.

## 1. Take it out of the project

Remove `<worker>` from `topology/clusters/<cluster>.yaml`, with its pool if it was the only node there. Leave `hosts` as it is. Then:

```sh
autark8s cluster sync <cluster> --files-only
autark8s check --only topology-schema --only host-capacity --only cluster-files --only kustomize
```

- Expected: every check passes. **Commit, and don't push before step 5:** the cluster needs what the push takes away.
- **`kustomize` fails with `no matches for Id StorageClass`:** only this worker offered that class, and a patch of yours in `kubernetes/<cluster>/controllers/` names it. If the patch makes it the default, the cluster needs another first: undo this step's edits, name another class in the patch, push, and start again once Flux has applied it.

## 2. Move its pods away

**This discards what the pods keep in `emptyDir` and in generic ephemeral volumes.** Step 3 doesn't list data on a `hostPath`: look for it now, and decide.

```sh
export KUBECONFIG=/dev/null
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get nodes
```

- Expected: every node `Ready`.

```sh
kubectl drain <worker> --ignore-daemonsets --delete-emptydir-data --timeout=10m
```

- Expected: it ends with `node/<worker> drained`. A pod whose volume is on the worker now waits as `Pending`.
- **It refuses a pod that `declare no controller`:** nothing starts it again elsewhere. Delete it if you can do without it and drain again, or go back.

**To go back, until step 4:** `kubectl uncordon <worker>` lets pods run there again, and reverting the commit restores the project. Neither brings back what the drain discarded, or a deleted claim's data.

## 3. Decide on its volumes

**Steps 4 and 5 delete what is left here, and don't ask about it:** step 4 the disks, step 5, through TopoLVM, each claim that chose this worker.

1. List what is on the worker:

   ```sh
   lists="$(
     kubectl get pv --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NAMESPACE:.spec.claimRef.namespace,CLAIM:.spec.claimRef.name,CLASS:.spec.storageClassName,NODE:.spec.nodeAffinity.required.nodeSelectorTerms" &&
       kubectl get pvc -A --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NAMESPACE:.metadata.namespace,VOLUME:.spec.volumeName,CLASS:.spec.storageClassName,NODE:.metadata.annotations.volume\.kubernetes\.io/selected-node" &&
       crd="$(kubectl get crd logicalvolumes.topolvm.io --ignore-not-found -o name)" &&
       { [ -z "$crd" ] || kubectl get logicalvolumes.topolvm.io --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NODE:.spec.nodeName"; }
   )" && { printf "%s\n" "$lists" | grep -wF -- "<worker>" || [ $? = 1 ]; } && echo "all lists read"
   ```

   - Expected: it ends with `all lists read`. If not, run it again, and stop if it still fails.
   - These lines count; leave any other:
     - `PersistentVolume`: the last column has `operator:In values:[<worker>]`.
     - `PersistentVolumeClaim`: the last column is `<worker>`, and its volume (fourth column) counts, or `kubectl get storageclass` shows its class (fifth) with `topolvm.io`, or not at all.
     - `LogicalVolume`: the last column is `<worker>`.

2. For each that counts, move the data away, or agree to lose it. To copy it out of a running app, go back first (step 2).

   - **Stop if only this worker offered the class** and the app still needs a volume: it needs another class first.
   - **A volume's line can name a claim that was since made again elsewhere.** Delete a claim without a line of its own only if `kubectl -n <namespace> get pvc <claim>` shows that volume.

   **Deleting the claim can't be undone:**

   ```sh
   kubectl -n <namespace> delete pvc <claim>
   ```

   - A StatefulSet makes a new, empty claim. Another app needs one from you.

3. List again. Where the class keeps volumes, the volume is still there, then TopoLVM's record of it. Delete each once its data may go, and list again after each:

   ```sh
   kubectl delete pv <volume>
   ```

   ```sh
   kubectl delete logicalvolumes.topolvm.io <volume>
   ```

**Go on only when no line counts, and the last is `all lists read`.**

## 4. Delete the VM

**This can't be undone.** Answer yes only when the plan's lines that start with `# module.` are exactly these:

```text
module.cluster.module.talos_cluster.terraform_data.vms                     updated in-place
module.cluster.module.talos_cluster.talos_machine.this["<worker>"]         destroyed
module.host["<host>"].module.vm["<worker>"].libvirt_domain.this            destroyed
module.host["<host>"].module.vm["<worker>"].libvirt_volume.system[0]       destroyed
module.host["<host>"].module.vm["<worker>"].libvirt_volume.data["<disk>"]  destroyed, for each of its data disks
module.host["<host>"].module.vm["<worker>"].libvirt_volume.config_iso      destroyed
module.host["<host>"].module.vm["<worker>"].terraform_data.config_iso      destroyed
module.host["<host>"].module.vm["<worker>"].terraform_data.system_disk     destroyed
module.host["<host>"].libvirt_network.out                                  destroyed, if no VM of the cluster is left there
module.host["<host>"].libvirt_volume.talos_iso                             destroyed, if no VM of the cluster is left there
Plan: 0 to add, 1 to change, ...
```

```sh
autark8s cluster sync <cluster>
```

- Below it, `this deletes volumes of <cluster>` names the same disks and ISOs.
- **Answer no and stop** if a line is missing, or anything else would change: another node, `talos_cluster.this`, a DNS record (`dns: would`), or something created or replaced.
- Expected: `Apply complete!`. If it fails, stop.

## 5. Delete the node, then push

```sh
kubectl delete node <worker> --timeout=5m
```

- Expected: `node "<worker>" deleted`. **If it doesn't end, stop, and don't push:** the push can take away what the deletion waits for.

Now push, or merge, the commit of step 1 to `main`.

## 6. Check

```sh
kubectl get nodes
kubectl -n flux-system get kustomizations
ssh root@<host> 'virsh list --all && lvs'
autark8s cluster sync <cluster>
```

- Expected: the other nodes, all `Ready`. Within 10 minutes, `flux-system` at the pushed commit and every Kustomization `True`. Nothing of `<worker>` on the host. `<cluster> matches its topology: nothing changed`; if it asks instead, answer no and stop.

Last, inspect your apps.
