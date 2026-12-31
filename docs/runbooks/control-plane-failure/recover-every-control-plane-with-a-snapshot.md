# Recovering every control plane with a snapshot

- **The goal:** a cluster that lost every control plane has them again, with the state of its last snapshot: the API answers, every node is `Ready` and every Kustomization is `True`.
- **Triggered by:** the VM and volumes of every control plane of the cluster are gone, and a snapshot exists. Not sure? [A control plane has failed](../../troubleshooting/control-plane-failed.md).
- **Don't:** run this recovery while a host does not answer, or while a control plane or its disk still exists. Change nothing then, because that disk may hold newer state than the snapshot: [a control plane has failed](../../troubleshooting/control-plane-failed.md) says which page comes next. A host that is gone for good is [taken out of the project first](../remove-a-host-that-is-gone-for-good.md).
- **You lose:** every change made since the snapshot, such as an app update or a rotated Secret. A snapshot restores no volume's contents: what a disk lost comes from each app's own backup.
- **Time:** about 10 minutes on a small cluster, on the same host.

`<cluster>` is the cluster, `<cp>` its control plane, or the first by name if it had several, `<ip>` that one's address, `<new-host>` the host it comes back on (the same host, or another) and `<old-host>` the host it ran on. An address is `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`. If a host's name doesn't resolve, use the `address` in its own file, `topology/hosts/<host>.yaml`.

Run every command from the project's root, in one shell.

**If a result is not what a step says, stop there.** Change nothing more, and keep every VM, disk and snapshot. Stay logged in: a logout can delete a snapshot in the runtime folder. If you are still in step 1, go back to [a control plane has failed](../../troubleshooting/control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 2 on, there are no steps for your case yet: leave everything as it is.

## 1. Before

- The cluster's Talos secrets decrypt: `talos/<cluster>/secrets.sops.yaml` with an admin's age key ([secrets.md](../../../design/secrets.md#6-what-cant-be-recovered)). Without them this case ends here.
- Each host a control plane comes back on is one of the cluster's `hosts`, is configured, and has room for it beside what it runs (for a move to another host, step 2 checks).
- Every host in the `hosts` of `topology/clusters/<cluster>.yaml` answers, and none holds a VM or a volume of a control plane of `<cluster>`. Run both commands on each host and read each output in full.
- **If a command fails, a host does not answer, or you see one,** change nothing: a control plane that is left, or only its disk, may hold newer state than the snapshot.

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

- Expected: no error, which shows that the Talos secrets decrypt. **If it prints an error, run nothing below.**

Then look at the snapshot, taken as [taking an etcd snapshot](../../procedures/take-an-etcd-snapshot.md) says:

```sh
snapshot=
if folder="$(autark8s cluster runtime-folder <cluster>)"; then
  snapshot="$folder/etcd.snapshot"
  test -f "$snapshot" && test -r "$snapshot" && test -s "$snapshot" && ls -l "$snapshot" || echo "STOP: no snapshot"
else
  echo "STOP: no runtime folder"
fi
```

- Expected: the snapshot is listed, with a size and a date.
- **Say which cluster it is from and when it was taken.** The date `ls` shows is not proof: a copy gets the date it was made. If you didn't take it, ask who did. If you can't say both, stop. Everything changed since it was taken is lost.
- **If you can't establish that the snapshot command finished successfully, and that any copy completed intact, stop.** A copy cut short passes this check. Keep the original as it is.
- **On `STOP: no runtime folder`, stop** and copy nothing: fix the error printed above it, then run the block again.
- **On `STOP: no snapshot`, look for a snapshot kept elsewhere:** your own private copy, or one taken before a reboot or an upgrade. Copy it to `"$snapshot"`, the path the block sets, with `cp`, and run the block again.
- **No command here shows that the file is whole.** Damage can surface late: a damaged file passes the recovery's first command and is found only by `service etcd` after it ([step 4](#4-recover)). Keep the original and the node as they are, whatever that shows.

## 2. Where it comes back

**On the same hosts** nothing changes in the project: go to step 3.

**After [removing a host that is gone for good](../remove-a-host-that-is-gone-for-good.md)** the project and the hosts are ready: go to step 3. There this fits the plan too: a VM and disks created for a worker you moved, the network and Talos ISO created on a host new to the cluster, a change of the API's DNS records, and the `talos_machine` of a worker you dropped destroyed.

**On another host while the old one still answers** has been run once by hand, with a cluster's only control plane.

- **With several control planes:** bring them back on the same hosts. If one of those can't run its control plane, there are no steps for it yet: leave the topology as it is, and keep every VM, disk and snapshot. Otherwise go to step 3.

**With one control plane:** in `topology/clusters/<cluster>.yaml`, `<cp>`'s `host` becomes `<new-host>`. Keep its `ip_last_octet`, so the address stays. Give it at least the memory it had: a smaller control plane has had the kubelet evict its own scheduler, and the cluster did not come back. Then:

```sh
autark8s cluster sync <cluster> --files-only
```

Both checks must pass. **If one fails, stop** and fix the topology: nothing below may run. Then commit.

```sh
autark8s check --only topology-schema --only host-capacity
```

**`host configure` can erase drives.** It shows the storage plan first, then what each role would change, and asks. **Answer `yes` only when the storage plan erases, resizes and creates nothing on `<new-host>` and the roles change only the API proxy, which the API name will point at.** Anything else, above all a drive: answer `no` and stop. [Reading the plan](../../troubleshooting/host-storage.md#reading-the-plan) says what its lines mean. Use only that section, and don't run the command again to apply the plan: there are no steps for this yet.

```sh
autark8s host configure <new-host>
```

In step 3 the plan then differs from the same host's:

- It moves the API name's DNS record from `<old-host>`'s address to `<new-host>`'s.
- It updates `<cp>`'s `talos_machine` in place, since the machine config changes with the host.
- It creates the cluster's network and Talos ISO on `<new-host>` if no VM of `<cluster>` ran there yet.
- If `topology/clusters/<cluster>.yaml` puts no other VM of `<cluster>` on `<old-host>`, it destroys the cluster's network and Talos ISO on `<old-host>`; if it does, it must leave both, otherwise answer `no` (keeping both was not run).

With one control plane, the worker on a third host and no VM of the cluster left on `<old-host>`, that is `Plan: 6 to add, 2 to change, 3 to destroy`.

The recovery then goes as on the same host.

## 3. Make the VMs again

`cluster sync` shows a plan and asks. OpenTofu first says that VMs and volumes `has been deleted`: that is the loss. **Answer `yes` only when all of this is true of the plan below it.** Otherwise answer `no` and stop.

- Each control plane gets a new VM (`libvirt_domain`) and a new system disk (`libvirt_volume.system_controlplane`).
- Every line that starts with `#` and names a `libvirt_domain` or `libvirt_volume` says `will be created`, and names a control plane.
- `talos_cluster.this` is neither created nor replaced: that would start an empty etcd.
- Nothing is destroyed or replaced but `terraform_data.config_iso` of the control planes.

If `kubernetes_version` is not what the last sync applied, the plan also updates each `talos_machine` in place and replaces each node's `terraform_data.config_iso`; that is expected.

On another host, or after removing one, the plan differs as step 2 says. The apply takes two to five minutes. **If it fails, stop.** Before it asks, sync says that it could not read the Kubernetes version of any node of the cluster: that is expected here. It checks nothing, and makes the control planes on the file's version: if a Kubernetes upgrade was not finished, `kubernetes_version` must be the version it was going to, since a kubelet must not be newer than an API server, and an older API server may not read what a newer one wrote to the snapshot; finish the upgrade once the cluster is back.

```sh
autark8s cluster sync <cluster>
```

The new VMs install Talos and restart once. Repeat these for a minute or two. Expected, all three at once:

- `service "etcd" is not registered on any nodes`;
- `PHASE` `joining`, with or without an `ERROR` beside it;
- `STAGE` `running`; `READY` stays `false`.

On Talos 1.14 the first says `STATE` `Preparing` and the second prints an error. **Don't go on before `STAGE` is `running`:** until the restart, etcd looks ready and the recovery is refused.

```sh
talosctl -n <ip> service etcd
talosctl -n <ip> get etcdmembershipstatus
talosctl -n <ip> get machinestatus
```

## 4. Recover

In this shell, follow all seven steps of [starting etcd from a snapshot](../../procedures/start-etcd-from-a-snapshot.md), then come back for step 5.

## 5. Check

```sh
flux reconcile kustomization apps
```

Expected: it ends with an applied revision.

`cluster sync` ends with `<cluster> matches its topology: nothing changed`, and has nothing to apply: the state needed no help. **If it asks a question, answer `no`. If it shows a change, or the apply before it failed, stop:** keep the snapshot. Where the nodes run an older version than `kubernetes_version`, this sync offers the [Kubernetes upgrade](../../procedures/upgrade-kubernetes.md): if the question is only `upgrade <cluster> to Kubernetes <version>?`, answer `no` here (it ends with `nothing changed: <cluster> still runs Kubernetes <old>`) and run the upgrade once every check in this step has passed; if it adds `and then make these changes`, answer `no` and stop.

```sh
autark8s cluster sync <cluster>
```

Every volume claim made before the snapshot is `Bound`; read a file you know in a volume, to see its data is there.

```sh
kubectl get pvc -A
```

Remove the snapshot when it is no longer needed, and only after all three checks.
