# Replacing a lost control plane

- **The goal:** a cluster with three control planes that lost one control plane's VM has three again, with no restore.
- **Triggered by:** a control plane's VM and its volumes are gone, its host lost them or they were deleted, and the other two control planes run and the API answers. Not sure which case you are in: [a control plane has failed](../troubleshooting/control-plane-failed.md). This page was run on the dev platform, with the VM and its volumes destroyed, and the replacement on the same host.

Etcd with three members keeps its quorum on two, and the cluster's state is on the two that run: nothing is restored. **Don't follow [the restore page](restore-etcd-from-a-snapshot.md):** it wipes a control plane's etcd data and restores a snapshot, and here it would wipe a member that holds good data and go back to the snapshot's state. With two of the three lost, etcd has no quorum: that is not this page.

Replacing is the steps of [moving a control plane](move-a-control-plane.md), started from a member that is already gone: the new control plane joins (its step 2) and the old one leaves the topology (its step 4). Its step 3, the reset, can't run on a VM that is gone, so the dead member leaves etcd by `remove-member` instead, before the new one joins. And a host with room for one control plane takes the new one only in the commit that takes the old one out.

**Not covered yet: a lost control plane that is first by name.** Compare the control planes' names in `topology/clusters/<cluster>.yaml`, character by character: `cp-10` comes before `cp-2`. If `<dead>` sorts before both others, stop here: `autark8s cluster kubeconfig` asks the first control plane by name, so it waits and fails, and no run has shown the way round. Until a page covers it, don't follow these steps, don't follow the restore page, and don't apply a `cluster sync`: the two control planes that run hold the cluster's state.

`<cluster>` is the cluster, `<dead>` the lost control plane, `<new>` its replacement, `<host>` their host, `<ip>` the address of a control plane that runs and `<dead ip>` the lost one's. Run every command from the project's root, in one shell.

## 1. Check the case

```sh
export KUBECONFIG=/dev/null
eval "$(autark8s cluster kubeconfig <cluster>)"
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> etcd members
talosctl -n <ip> etcd status
kubectl get nodes
ssh root@<host> virsh domstate <dead>
```

- **If `cluster kubeconfig` or `cluster talosconfig` prints an error, stop.** `KUBECONFIG=/dev/null` makes every `kubectl` fail after a failed `cluster kubeconfig`, instead of reaching another cluster.
- Expected: three members with `LEARNER` `false`, `<dead>` among them; `etcd status` answers for the two control planes that run, and the other node's row is an error; `<dead>` `NotReady` within a minute or two; `virsh` says there is no such domain.
- The API answers through its name while a control plane is lost: a proxy whose control plane is gone passes a connection to a healthy one.

## 2. Don't apply a sync yet

`autark8s cluster sync <cluster>` shows what it would do, then asks `make these changes to <cluster>?`: **answer no**, since a yes applies the plan. It shows that while `<dead>` is lost and in the topology. It doesn't bootstrap etcd, and it doesn't replace `talos_cluster` or any Talos machine. It does plan to make `<dead>`'s domain, config ISO and system volume again, and to replace its `terraform_data` entries: a VM with no machine config, since the plan leaves its Talos machine as it is, and a node that can't join while etcd still lists the old member.

- **Don't apply that plan.** Steps 3 and 4 make the change that works.

## 3. The dead member leaves etcd

```sh
talosctl -n <ip> etcd members
talosctl -n <ip> etcd remove-member <member id of <dead>>
kubectl delete node <dead>
```

- Expected: `etcd members` lists two members, `LEARNER` `false`, and the API answers. `kubectl get nodes` lists no `<dead>`.
- `remove-member` is for a member in a broken state: with a node that still answers, `talosctl etcd leave` is the command. [Talos's page on scaling down](https://docs.siderolabs.com/talos/v1.14/deploy-and-manage-workloads/scaling-down) says what a graceful removal does; [its disaster recovery page](https://docs.siderolabs.com/talos/v1.14/build-and-extend-talos/cluster-operations-and-maintenance/disaster-recovery) covers losing the quorum.

## 4. The new control plane joins

1. `topology/clusters/<cluster>.yaml`: `<dead>` goes and `<new>` joins in the same commit, with `host: <host>` and an unused `ip_last_octet`. Then:

   ```sh
   autark8s cluster sync <cluster> --files-only
   autark8s check --only topology-schema --only host-capacity
   ```

   - Expected: both checks pass. Commit.
   - To put `<new>` on another host, follow [moving a control plane](move-a-control-plane.md) step 2 for that host.

2. `autark8s cluster sync <cluster>` shows the DNS changes and the plan, then asks whether to make them. Read them. When they are what this step expects, answer yes; otherwise answer no and stop.
   - Expected in the plan: `<new>`'s domain, volumes, config ISO and Talos machine added; `<dead>`'s Talos machine and its `terraform_data` entries destroyed; `talos_cluster` changed in place; no change to the DNS records, since the host keeps its control plane.
   - **Don't apply** if `talos_cluster` is replaced, or is tainted so that the plan must replace it: a create aimed at an empty control plane would bootstrap a second etcd.
   - When the apply fails with `connection refused` to `<new ip>:50000`, the VM was still booting: wait a minute and run `autark8s cluster sync <cluster>` again. It shows what is left and asks: answer yes when that is only what remains of the list above; otherwise answer no and stop. **Don't apply** if `talos_cluster` is created or replaced.
3. `autark8s host configure <host> --apply`
   - Expected: the host's proxy has `<new>` as its server in place of `<dead>`.

## 5. Check

```sh
talosctl -n <ip> etcd members
talosctl -n <every control plane's ip> etcd status
kubectl get nodes
kubectl -n kube-system exec ds/cilium -c cilium-agent -- cilium-dbg service list
kubectl -n flux-system get kustomizations
autark8s cluster sync <cluster>
```

- Expected: three members, `LEARNER` `false`, `<new>` among them and `<dead>` not; every control plane answers `etcd status`; every node `Ready`; every Kustomization `True`; sync ends with `<cluster> matches its topology: nothing changed`. If it asks to make changes instead, answer no.
- Pods stay ready: in the run, no pod stopped being ready and no container restarted for a minute after the join.
- **Cilium** lists the API's Service address, `10.96.0.1:443`, with a backend at each control plane that runs, and none at `<dead>`. The fault of [#1027](https://github.com/a-h-i/autark8s/issues/1027), a worker's agent with no backend after etcd was restored, did not appear here: nothing was restored, and the agent kept its backends.
- On `<host>`, `virsh list --all` and `lvs` show nothing of `<dead>`.

## What was not run

- A replacement on another host than the lost one's.
- A lost control plane that was etcd's leader, and one lost while a change was being applied.
- Two control planes lost.
