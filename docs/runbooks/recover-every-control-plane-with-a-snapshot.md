# Recovering every control plane with a snapshot

- **The goal:** a cluster with one control plane, whose VM and volumes are gone, has a control plane again, on the same host or on another, with the state of its last snapshot: the API answers, every node is `Ready` and every Kustomization is `True`.
- **Triggered by:** the control plane's VM is gone and a snapshot of it exists ([a control plane has failed](../troubleshooting/control-plane-failed.md) says which case you are in). This page was run, by the test that proves it, with the VM and its volumes destroyed on a host that kept running and the control plane made again on the same host. On another host it was run once by hand ([step 2](#2-where-it-comes-back)).

The snapshot is the only copy of the cluster's state: an app changed or a Secret rotated since it is undone. The workers keep their disks: a volume claim made before the snapshot comes back bound, and the data on the worker's disk stays. That was tried with a volume on the worker's disk; a snapshot of etcd restores no volume's contents, so each app's own backup still covers what a disk lost. Without a snapshot, [a control plane has failed](../troubleshooting/control-plane-failed.md) says what is possible.

`<cluster>` is the cluster, `<cp>` its control plane and `<ip>` the control plane's address, `<new-host>` the host it comes back on (the same host, or another) and `<old-host>` the host it ran on. Run every command from the project's root, in one shell.

If a result is not what a step says, stop and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions). Never attach a snapshot or a secret there.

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

Set the shell up. Both variables point at nothing until each command has worked, so a failure cannot leave `talosctl` on another cluster's config:

```sh
export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
config="$(autark8s cluster talosconfig <cluster>)" &&
  export TALOSCONFIG="$config"
```

- Expected: no error. **If it prints an error, run nothing below.**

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
- **Say which cluster it is from and when it was taken.** The date `ls` shows is not proof: a copy gets the date it was made. If you can't say both, stop. Everything changed since it was taken is lost.
- **If you can't establish that the snapshot command finished successfully, and that any copy completed intact, stop.** A copy cut short passes this check. Keep the original as it is.
- **On `STOP: no runtime folder`, stop** and copy nothing: fix the error printed above it, then run the block again.
- **On `STOP: no snapshot`, look for a snapshot kept elsewhere:** your own private copy, or one taken before a reboot or an upgrade. Copy it to `"$snapshot"`, the path the block sets, with `cp`, and run the block again.
- **No command here shows that the file is whole.** Damage can surface late: a damaged file passes the recovery's first command and is found only by `service etcd` after it ([step 4](#4-recover)). Keep the original and the node as they are, whatever that shows.

## 2. Where it comes back

**On the same host** nothing changes in the project: go to step 3.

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

In step 3 the plan then differs from the same host's: it also moves the API name's DNS record from `<old-host>`'s address to `<new-host>`'s, and destroys the cluster's network and Talos ISO on `<old-host>`, which runs no other VM of it. The apply takes about two minutes, and the recovery then goes as on the same host.

## 3. Make the VM again

`cluster sync` shows the plan and asks. Sync refreshes first, finds the VM and its volumes gone and says so under "Objects have changed outside of OpenTofu".

- **On the same host,** expected in the plan: `<cp>`'s domain, system volume and config ISO created, on its host; `<cp>`'s config ISO step replaced, and `terraform_data.vms` changed in place (`Plan: 4 to add, 1 to change, 1 to destroy`). On another host the plan has more, as step 2 says.
- **Answer `no` and stop if `talos_cluster` is created or replaced:** it would bootstrap an empty etcd. It is in the state, so the plan leaves it alone, and the apply never starts etcd: the new VM waits. Answer `no` too when the plan shows anything else.
- **Answer `yes` only when the plan matches.** The apply takes about two minutes. **If it fails, stop.**

```sh
autark8s cluster sync <cluster>
```

Then, expected: `service "etcd" is not registered on any nodes` from the first and `PHASE` `joining` from the second. On Talos 1.14, `STATE` `Preparing` from the first and an error from the second. Repeat them for a minute or two while the node starts. **Don't go on until you see it.**

```sh
talosctl -n <ip> service etcd
talosctl -n <ip> get etcdmembershipstatus
```

## 4. Recover

Follow [starting etcd from a snapshot](../procedures/start-etcd-from-a-snapshot.md).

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

Remove the snapshot when it is no longer needed, and only after both checks.
