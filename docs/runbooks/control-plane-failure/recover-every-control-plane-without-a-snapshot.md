# Recovering every control plane without a snapshot

- **The goal:** a cluster that lost every control plane, and has no snapshot, has them again: the API answers, every node is `Ready` and Flux applies the project's layers.
- **Triggered by:** the VM and volumes of every control plane of the cluster are gone, and no snapshot exists. Their hosts answer, or are gone for good and [out of the project](../remove-a-host-that-is-gone-for-good.md). Not sure? [A control plane has failed](../../troubleshooting/control-plane-failed.md).
- **Don't:** bootstrap before you have looked for a snapshot kept elsewhere. After `bootstrap` the old state does not come back, and with a snapshot the case is the page for a control plane with one.
- **You lose:** everything that existed only in etcd: each volume's binding (the data stays on the worker's disk), the Secrets made in the cluster, and the certificates cert-manager issued with their Secrets. What the project holds comes back through Flux.
- **Time:** about 15 minutes on a small cluster.

If `talos/<cluster>/secrets.sops.yaml`, the cluster's Talos secrets bundle, or every age key that decrypts it is lost for good, the cluster cannot be recovered.

**If a result is not what a step says, stop there.** Change nothing more, and keep every VM and disk: a worker's disk holds its volumes' data. If you are still in step 1, go back to [a control plane has failed](../../troubleshooting/control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 2 on where the step itself names no way on, there are no steps for your case yet: leave everything as it is.

`<cluster>` is the cluster, `<cp>` its control plane, or the first by name if it had several, `<ip>` that one's address, `<worker>` a worker and `<worker-ip>` its address. An address is `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`. If a host's name doesn't resolve, use the `address` in its own file, `topology/hosts/<host>.yaml`.

**Coming from [recreating a cluster](recreate-a-cluster.md)?** Begin at step 2. `<cp>` is the control plane you wiped, and only the lost ones are made again.

Run every command from the project's root, in one shell.

## 1. Before

- No snapshot of the cluster exists anywhere: a private copy, one in [the bucket in `etcd.backups`](../../troubleshooting/control-plane-failed.md#3-do-you-have-a-snapshot), or one taken before a reboot, an upgrade or a move.
- Every host in the `hosts` of `topology/clusters/<cluster>.yaml` answers, and none holds a VM or a volume of a control plane of `<cluster>`. Run both commands on each host and read each output in full.
- **If a command fails, a host does not answer, or you see one,** change nothing: a control plane's disk that still exists may hold the cluster's state, and this page would throw it away.

```sh
ssh root@<host> virsh list --all
```

```sh
ssh root@<host> 'pools=$(virsh pool-list --all --name) || exit 1; for p in $pools; do echo "== $p"; virsh vol-list "$p" || exit 1; done'
```

Set the shell up:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
```

- Expected: no error.

## 2. Make the VMs again

`--verbose` shows OpenTofu's whole plan, then a short list and the question. OpenTofu first says that VMs and volumes `has been deleted`: that is the loss. **Answer `yes` only when all of this is true of the plan that follows.** Otherwise answer `no` and stop.

- Each lost control plane gets a new VM (`libvirt_domain`) and a new system disk (`libvirt_volume.system_controlplane`).
- Every line that starts with `#` and names a `libvirt_domain` or `libvirt_volume` says `will be created`, and names a lost control plane.
- `talos_cluster.this` is neither created nor replaced: that would start an etcd that step 3 then starts again.
- Nothing is destroyed or replaced but `terraform_data.config_iso` of the control planes.

Expected too: `terraform_data.vms` updated in place.

If `kubernetes_version` is not what the last sync applied, the plan also updates each `talos_machine` in place and replaces each node's `terraform_data.config_iso`; that is expected.

**After [removing a host that is gone for good](../remove-a-host-that-is-gone-for-good.md)** this fits the plan too: a VM and disks created for a worker you moved, the network and Talos ISO created on a host new to the cluster, a change of the API's DNS records, and the `talos_machine` of a worker you dropped destroyed.

The apply takes two to five minutes. **If it fails, stop.** If you come from [recreating a cluster](recreate-a-cluster.md), what that page says of a Kubernetes upgrade holds, and not the rest of this paragraph. Before it asks, sync says that it could not read the Kubernetes version of any node of the cluster: that is expected here. It checks nothing, and makes the control planes on the file's version: if a Kubernetes upgrade was not finished, `kubernetes_version` must be the version it was going to, since a kubelet must not be newer than an API server; finish the upgrade once the cluster is back.

```sh
autark8s cluster sync <cluster> --verbose
```

The new VMs install Talos and restart once. Repeat these for a minute or two. Expected, all three at once:

- `service "etcd" is not registered on any nodes`;
- `PHASE` `joining`, with or without an `ERROR` beside it;
- `STAGE` `running`; `READY` stays `false`.

On Talos 1.14 the first says `STATE` `Preparing` and the second prints an error. **Don't go on before `STAGE` is `running`:** until the restart, etcd looks ready and `bootstrap` is refused.

```sh
talosctl -n <ip> service etcd
talosctl -n <ip> get etcdmembershipstatus
talosctl -n <ip> get machinestatus
```

## 3. Bootstrap etcd

**This cannot be undone:** it starts an empty etcd. Go on only if step 1, here or on the page you came from, showed no snapshot left to try and nothing left of a lost control plane, and step 2 ended with etcd waiting. **Bootstrap `<cp>` only:** others join it by themselves, and a second bootstrap could start a second cluster. For what `bootstrap` does, read [Talos's disaster recovery](https://docs.siderolabs.com/talos/v1.15/build-and-extend-talos/cluster-operations-and-maintenance/disaster-recovery) for the version in `topology/clusters/<cluster>.yaml` (its first two parts go in the URL, such as `v1.14`).

```sh
talosctl -n <ip> bootstrap
```

Then fetch the kubeconfig:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
```

- Expected: no error. **If it prints an error, stop:** `kubectl` then reaches no cluster.

```sh
kubectl get --raw /readyz
talosctl -n <ip> etcd members
```

- Expected: `ok`, and every control plane a member with `LEARNER` `false`. Repeat for up to five minutes.
- **Still no answer after five minutes:** stop here. Don't bootstrap again, on this or another control plane, or run `cluster sync`. To see whether the way to the API is at fault, use only the checks under [Healthy](../../troubleshooting/api-unreachable.md#healthy): they change nothing. Leave the rest of that page: there are no steps for this yet.

## 4. Bring the workers back

Expected within three minutes: every control plane is listed, not yet `Ready`: Cilium comes in step 5. The workers' Node objects were in the old etcd, so a worker may be missing:

```sh
kubectl get nodes
```

Wait until all control planes are listed, then wait two minutes. If `<worker>` is still not listed, restart its kubelet. Do this for each worker; a worker's disk, config and certificates need no reset:

```sh
talosctl -n <worker-ip> service kubelet restart
```

Expected within five minutes: every node is listed:

```sh
kubectl get nodes
```

## 5. Bring Flux back

The command shows what it would do and asks. Expected, in this order: it installs Cilium, applies the security policies, installs the Flux Operator, and applies the Secrets `flux-system` and `sops-age` and the FluxInstance, which syncs the project's ref from its repository. It may also print the SSH host keys Flux gets: that is information. It waits for every node, so step 4 comes first. **Answer `yes` only to these steps;** any other step: `no` and stop.

```sh
autark8s cluster bootstrap <cluster>
```

**If it stopped halfway,** fix what its error names, then run this command again: it leaves alone what Flux manages already. [The bootstrap](../create-a-cluster.md#4-the-bootstrap) has the usual causes. Never run step 3's `talosctl bootstrap` again.

Inspect the cluster. Expected within thirty minutes: every node is `Ready` and every Kustomization is `True`. What else you find is yours to judge:

```sh
kubectl get nodes
kubectl -n flux-system get kustomizations
kubectl get deployments,statefulsets,daemonsets -A
kubectl get pods -A
```

**A Kustomization that stays `False`** may need a Secret that someone made by hand and that went with etcd. `kubectl -n flux-system get events` can name it. Make it again from your own copy, and never take out the setting that asks for it. With OpenBao, which is optional, apps wait until it is restored.

## 6. Check the state

```sh
autark8s cluster sync <cluster>
```

- Expected: `<cluster> matches its topology: nothing changed`. If it asks, answer `no`. Where the nodes run an older version than `kubernetes_version`, this sync offers the [Kubernetes upgrade](../../procedures/upgrade-kubernetes.md): if the question is only `upgrade <cluster> to Kubernetes <version>?`, answer `no` here (it ends with `nothing changed: <cluster> still runs Kubernetes <old>`) and run the upgrade after this check; if it adds `and then make these changes`, answer `no` and stop.

The cluster is recovered. What it lost, listed under "You lose", is yours to deal with.

**If you saved etcd's file** in [recreating a cluster](recreate-a-cluster.md#2-save-etcds-file), [take a new snapshot](../../procedures/take-an-etcd-snapshot.md) first. Only then, when you want nothing more from the file, delete it and every copy you made: everything in it but its Secrets can be read.

```sh
folder="$(autark8s cluster runtime-folder <cluster>)" &&
  rm -- "$folder/db"
```

- Expected: no output. `No such file or directory` means a logout already deleted this copy; the ones you made elsewhere are still yours to delete.

## Where to go next

- [What can't be recovered](../../../design/secrets.md#6-what-cant-be-recovered): the passphrases and keys with no second copy.
