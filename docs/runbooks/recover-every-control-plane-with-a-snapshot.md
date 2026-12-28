# Recovering every control plane with a snapshot

- **The goal:** a cluster with one control plane, whose VM and volumes are gone, has a control plane again, on the same host or on another, with the state of its last snapshot: the API answers, every node is `Ready` and every Kustomization is `True`.
- **Triggered by:** the cluster's only control plane's VM and volumes are gone, and a snapshot of it exists. Not sure? [A control plane has failed](../troubleshooting/control-plane-failed.md).
- **Don't:** run this recovery while a host does not answer, or while a control plane or its disk still exists. Change nothing and ask for help instead, because that disk may hold newer state than the snapshot. A host that is gone for good is [taken out of the project first](remove-a-host-that-is-gone-for-good.md).
- **You lose:** every change made since the snapshot, such as an app update or a rotated Secret. A snapshot restores no volume's contents: what a disk lost comes from each app's own backup.
- **Time:** about 10 minutes on a small cluster, on the same host.

This page was run with the VM and its volumes destroyed on a host that kept running, and the control plane made again on the same host. On another host it was run once by hand (step 2).

`<cluster>` is the cluster, `<cp>` its control plane, `<ip>` the control plane's address, `<new-host>` the host it comes back on (the same host, or another) and `<old-host>` the host it ran on. An address is `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`. If a host's name doesn't resolve, use the `address` in its own file, `topology/hosts/<host>.yaml`.

Run every command from the project's root, in one shell.

If a result is not what a step says, stop, ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), and never attach a snapshot or a secret there.

## 1. Before

- The cluster's Talos secrets decrypt: `talos/<cluster>/secrets.sops.yaml` with an admin's age key ([secrets.md](../../design/secrets.md#6-what-cant-be-recovered)). Without them this case ends here.
- `<new-host>` is one of the cluster's `hosts`, is configured, and has room for the control plane beside what it runs (step 2 checks).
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

Then look at the snapshot, taken as [taking an etcd snapshot](../procedures/take-an-etcd-snapshot.md) says:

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

**On the same host** nothing changes in the project: go to step 3.

**After [removing a host that is gone for good](remove-a-host-that-is-gone-for-good.md)** the project and the hosts are ready: go to step 3, where the plan is as below but destroys nothing: `Plan: 6 to add, 2 to change, 0 to destroy` for a host new to the cluster. For each worker you dropped, one more is destroyed: its `talos_machine.this["<worker>"]`, which only takes it out of the state.

**On another host** has been run once by hand, not by the test. In `topology/clusters/<cluster>.yaml`, `<cp>`'s `host` becomes `<new-host>`. Keep its `ip_last_octet`, so the address stays. Give it at least the memory it had: a smaller control plane has had the kubelet evict its own scheduler, and the cluster did not come back. Then:

```sh
autark8s cluster sync <cluster> --files-only
```

Both checks must pass. **If one fails, stop** and fix the topology: nothing below may run. Then commit.

```sh
autark8s check --only topology-schema --only host-capacity
```

**`host configure` can erase drives.** It shows the storage plan first, then what each role would change, and asks. **Answer `yes` only when the storage plan erases, resizes and creates nothing on `<new-host>` and the roles change only the API proxy, which the API name will point at.** Anything else, above all a drive: answer `no` and stop.

```sh
autark8s host configure <new-host>
```

In step 3 the plan then differs from the same host's:

- It moves the API name's DNS record from `<old-host>`'s address to `<new-host>`'s.
- It updates `<cp>`'s `talos_machine` in place, since the machine config changes with the host.
- It creates the cluster's network and Talos ISO on `<new-host>` if no VM of `<cluster>` ran there yet.
- If `topology/clusters/<cluster>.yaml` puts no other VM of `<cluster>` on `<old-host>`, it destroys the cluster's network and Talos ISO on `<old-host>`; if it does, it must leave both, otherwise answer `no` (keeping both was not run).

With one control plane, the worker on a third host and no VM of the cluster left on `<old-host>`, that is `Plan: 6 to add, 2 to change, 3 to destroy`.

After the plan, sync also prints this line, which is expected here: no node answers yet, so sync could not check which version the cluster runs.

```text
could not read which Kubernetes version <cluster> runs: <reason>
```

The apply takes about two minutes, and the recovery then goes as on the same host.

## 3. Make the VM again

`cluster sync` shows the plan and asks. Sync refreshes first, finds the VM and its volumes gone and says so under "Objects have changed outside of OpenTofu".

- **On the same host,** expected in the plan: `<cp>`'s domain, system volume and config ISO created, on its host; `<cp>`'s config ISO step replaced, and `terraform_data.vms` changed in place (`Plan: 4 to add, 1 to change, 1 to destroy`). On another host the plan has more, as step 2 says.
- **Answer `no` and stop if `talos_cluster` is created or replaced:** it would bootstrap an empty etcd. It is in the state, so the plan leaves it alone, and the apply never starts etcd: the new VM waits. Answer `no` too when the plan shows anything else.
- **Answer `yes` only when the plan matches.** The apply takes about two minutes. **If it fails, stop.**

```sh
autark8s cluster sync <cluster>
```

The new VM installs Talos and restarts once. Repeat these for a minute or two. Expected, all three at once:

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

In this shell, follow all seven steps of [starting etcd from a snapshot](../procedures/start-etcd-from-a-snapshot.md), then come back for step 5.

## 5. Check

```sh
flux reconcile kustomization apps
```

Expected: it ends with an applied revision.

`cluster sync` ends with `<cluster> matches its topology: nothing changed`, and has nothing to apply: the state needed no help. **If it asks a question, answer `no`. If it shows a change, or the apply before it failed, stop:** keep the snapshot.

```sh
autark8s cluster sync <cluster>
```

Every volume claim made before the snapshot is `Bound`; read a file you know in a volume, to see its data is there.

```sh
kubectl get pvc -A
```

Remove the snapshot when it is no longer needed, and only after all three checks.
