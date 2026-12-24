# Replacing a control plane while etcd has quorum

- **The goal:** a cluster with three control planes that lost one control plane's VM has three again, with no restore.
- **Triggered by:** a control plane's VM and its volumes are gone, its host lost them or they were deleted, the other two control planes run and the API answers, and that host can run the replacement. Not sure which case you are in: [a control plane has failed](../troubleshooting/control-plane-failed.md). This page was run on the dev platform, with the VM and its volumes destroyed, and the replacement on the same host.

Etcd with three members keeps its quorum on two, and the cluster's state is on the two that run: nothing is restored. **Don't follow [the restore page](restore-etcd-after-quorum-is-lost.md):** it wipes a control plane's etcd data and restores a snapshot, and here it would wipe a member that holds good data and go back to the snapshot's state. With two of the three lost, etcd has no quorum: that is not this page.

Replacing is the steps of [moving a control plane](move-a-control-plane.md), started from a member that is already gone: the new control plane joins (its step 2) and the old one leaves the topology (its step 4). Its step 3, the reset, can't run on a VM that is gone, so the dead member leaves etcd by `remove-member` instead, before the new one joins. And a host with room for one control plane takes the new one only in the commit that takes the old one out.

`<cluster>` is the cluster, `<dead>` the lost control plane, `<new>` its replacement, `<host>` their host, `<ip>` and `<other ip>` the addresses of the two control planes that run and `<dead ip>` the lost one's. An address is `10.32.<id>.<ip_last_octet>`, both values from `topology/clusters/<cluster>.yaml`. Run every command from the project's root, in one shell.

## 1. Check the case

First get the credentials of both APIs.

- **Don't use `autark8s cluster kubeconfig` while `<dead>` is in the topology:** it asks the control plane that is first by name. When that is `<dead>`, it waits five minutes and fails, so this block asks `<ip>`.

```sh
export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
config="$(autark8s cluster talosconfig <cluster>)" &&
  export TALOSCONFIG="$config" &&
  folder="$(autark8s cluster runtime-folder <cluster>)" &&
  talosctl -n <ip> kubeconfig --force --merge=false "$folder/kubeconfig" &&
  export KUBECONFIG="$folder/kubeconfig"
```

- Expected: no error.
- **If a command prints an error, run nothing below.** Run the block again with `<other ip>` as `<ip>`. If it fails again, change nothing and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), and never attach a secret there.
- The two `/dev/null` values keep `kubectl` and `talosctl` from reaching another cluster after a failure.

Then check the case. The last two commands are meant to fail.

```sh
talosctl -n <ip> etcd members
talosctl -n <ip> etcd status
talosctl -n <other ip> etcd status
kubectl get nodes
talosctl -n <dead ip> etcd status
ssh root@<host> virsh domstate <dead>
```

- Expected: three members with `LEARNER` `false`, `<dead>` among them; `<ip>` and `<other ip>` answer `etcd status`; `<dead>` `NotReady` within a minute or two; `<dead ip>` prints an error; `virsh` says there is no such domain.
- **Go on only when all of that holds.** If `<ip>` or `<other ip>` doesn't answer, `<dead ip>` answers or `virsh` shows the domain, change nothing and see [a control plane has failed](../troubleshooting/control-plane-failed.md).
- **This page puts `<new>` on `<host>`, the lost one's.** If it has to go on another host, stop here and change nothing: that has not been run. The cluster keeps working on the two control planes that run, with none to spare; ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), and never attach a secret there.
- The API answers through its name while a control plane is lost: a proxy whose control plane is gone passes a connection to a healthy one.

## 2. Don't apply a sync yet

`autark8s cluster sync <cluster>`, run while `<dead>` is lost and in the topology, shows a plan and asks `make these changes to <cluster>?`: **answer no**, since a yes applies the plan. The plan makes `<dead>`'s VM, config ISO and system volume again under the same name, and doesn't create or replace `talos_cluster`.

- **Don't apply that plan here.** This page replaces `<dead>` with a control plane of another name: go on with step 3.

## 3. The dead member leaves etcd

- **Remove the member only when `<ip>` and `<other ip>` answer `etcd status` and `<dead ip>` doesn't,** as in step 1. If not, stop, change nothing and see [a control plane has failed](../troubleshooting/control-plane-failed.md).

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

2. `autark8s cluster sync <cluster>` shows the DNS changes and the plan, then asks whether to make them. Read the plan before you answer.
   - **Answer no and stop if the plan does any of these:**
     - creates or replaces `talos_cluster`, or says it is tainted: a create aimed at an empty control plane would bootstrap a second etcd;
     - changes, replaces or destroys a `libvirt_domain` or `libvirt_volume` that exists, `updated in-place` too: the apply would shut that VM down, and the cluster needs both control planes that run;
     - creates a VM (`libvirt_domain`) or a volume (`libvirt_volume`) of any node but `<new>`.
   - When you stop, change nothing more and ask for help in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), and never attach a secret there.
   - Expected in the plan: `<new>`'s domain, system volume, config ISO and Talos machine created; `<dead>`'s Talos machine and its `terraform_data` entries destroyed. No DNS record changes, since the host keeps its control plane.
   - Also expected, and harmless: `talos_cluster`, the other nodes' Talos machines and `terraform_data.vms` updated in place. When `<new>` sorts before both other control planes by name, this moves `talos_cluster`'s `node` to `<new>`'s address.
   - Above the plan, OpenTofu may say that `<dead>`'s domain or volumes have `been deleted`: that is the loss, not something the apply does.
   - **Answer yes when the plan creates `<new>`'s domain, system volume, config ISO and Talos machine, destroys `<dead>`'s Talos machine, changes no DNS record, and does none of the three things above; otherwise answer no and stop.**
   - When the apply fails with `connection refused` to `<new ip>:50000`, the VM was still booting. The next plan shows what is left: **answer yes only when all of it is part of the first plan**, with `<new>`'s Talos machine created or replaced, and none of the three things above; otherwise, and on any other change, such as to DNS, answer no and stop.
   - Then wait a minute and run `autark8s cluster sync <cluster>` again.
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
- A control plane lost while a change was being applied.
- Two control planes lost.
