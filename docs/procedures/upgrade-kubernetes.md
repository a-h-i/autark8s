# Upgrading Kubernetes

Brings a running cluster to a newer Kubernetes version. No node reboots and none is drained.

- **Needs:** the cluster running, every node `Ready` and etcd healthy on every control plane ([what is checked](#what-is-checked)), and no change of `talos_version` waiting for a sync ([upgrading Talos](upgrade-talos.md)). Your age key, at least one admin age key in `autark8s.yaml` and a writable current folder with room for an etcd snapshot.
- **Before a new minor:** check that Cilium and the platform's other components, such as cert-manager, ExternalDNS, TopoLVM and Envoy Gateway, support it. No command checks that.
- **Leaves:** every node on the new version, and each VM's config ISO holding it.
- **Tested with:** patch upgrades within 1.37, and from 1.36 to 1.37. The minor was run on three control planes and a worker; a single control plane, and apps serving during the upgrade, were not tried. Several components the platform ships don't list 1.38 yet. The version is your choice.
- **With one control plane,** the API doesn't answer while its API server restarts.

> **Warning:** once a change of `kubernetes_version` is merged, the cluster's next `autark8s cluster sync` upgrades Kubernetes, and `--apply` does it without asking. That includes a sync you run for another change, and a job that runs one on a merge. Within a minor, a sync that changes a machine config or makes a node does not upgrade first. It gives running nodes whose config it changes the new version at once, with no order, and names them before it asks. A node it makes joins on the file's version, and sync names only the answering nodes left behind.

1. **Change `kubernetes_version`** in `topology/clusters/<cluster>.yaml`, and commit it.

   - To go back a patch on purpose, lower the version and run [`cluster upgrade`](#upgrading-without-a-sync): a sync never runs an upgrade to an older version.

2. **Sync,** in the project's root:

   ```sh
   autark8s cluster sync <cluster>
   ```

   The list starts with these two steps. Under `Machines` it names the nodes that get the version written to their machine config and config ISO.

   ```text
    1. etcd snapshot, saved encrypted in the current folder
         create <cluster>-<time>.snap.zst.age
    2. Kubernetes <old> -> <version>, one component and one node at a time    after 1
   ```

   After the list and before the question, `talosctl`'s dry run pulls the new images onto every node and applies each control plane's machine config again. The dry run changes no version. Answer `n` if a line says `RESTART <node>, to install` a Talos image: that is a Talos upgrade. Answer `y` to save a snapshot, upgrade and then make the other changes. Outside a terminal, `--apply` does this without asking.

   - The first step prints the path of a fresh [etcd snapshot](take-an-etcd-snapshot.md) in the current folder, encrypted to the admins. Keep it somewhere safe. Check it with `autark8s cluster snapshot verify <cluster> '<file>'`.
   - Expect the upgrade's progress, then `all <n> nodes of <cluster> are Ready on Kubernetes <version>` (omitted when a node is not `Ready`, `kubectl get nodes` fails, or a node reports no kubelet version; see [What is checked](#what-is-checked)), `upgraded <cluster> to Kubernetes <version>: now the plan's changes` and the apply.
   - A sync with nothing else to apply, because an earlier one wrote the version to the config ISOs, upgrades and ends at `upgraded <cluster> to Kubernetes <version>`.
   - A line `<node> (<ip>) runs Kubernetes <version>` on stderr means its kubelet reports a version other than the target, and the sync fails: it makes the DNS and writes the files, and holds the machines. Run the commands its last line names. If it fails at that node again, see [When it stops](#when-it-stops).
   - `<n> of <m> changes done`, with `done` at the Kubernetes line: the upgrade is done, and a later change is not. Fix the reason below the line marked `FAILED`, or below one marked `held`, then sync again, which lists only what is left.

3. **Check the nodes:**

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl get nodes
   ```

   - Expected: every node `Ready`, with the new version under `VERSION`.

**To see each component's change and change nothing,** run `autark8s cluster sync <cluster> --verbose` and answer `n`. It shows OpenTofu's whole plan too, and the dry run, with a line such as `update kubelet: 1.37.3 -> 1.37.4` for each component on each node. `autark8s cluster upgrade <cluster>` shows the two steps and then the dry run without an OpenTofu plan.

## Upgrading without a sync

`cluster upgrade` upgrades Kubernetes and applies nothing else:

```sh
autark8s cluster upgrade <cluster>
autark8s cluster sync <cluster>
```

It requires the same healthy majority of etcd voters as sync. If quorum is lost or cannot be verified, it stops before the dry run. Otherwise it lists the steps, shows the dry run and asks its own question. A yes or `--apply` saves a fresh snapshot before the upgrade. Its last line is ``upgraded <cluster> to Kubernetes <version>: run `autark8s cluster sync <cluster>` next``. That sync writes the version to each config ISO and restarts nothing.

## When a sync does not upgrade

It says what it does before it asks, or refuses the plan:

- **A VM is stopped.** The upgrade's dry run needs to reach it. Sync lists `START` under `Machines` and leaves the upgrade for the next sync. If the plan also changes the stopped node's machine config and sync refuses the resulting mix of versions, set `kubernetes_version` as the refusal says and sync again. For a control plane, [check that it is safe to start](../troubleshooting/control-plane-vm-stopped.md) before applying the plan. Run `autark8s cluster sync <cluster>` again once all nodes are ready.
- **A VM or its system disk is missing.** Sync leaves the upgrade out while it brings the node back. If a new system disk or a machine config change would give the node a Kubernetes version incompatible with the running nodes, sync refuses. Follow [When it stops](#when-it-stops).
- **Etcd has lost its quorum.** Check the other control planes before recovery. A node cut off from the others can see no leader while the others still have one.
- **Sync could not verify etcd's quorum.** Check the control planes or voter IDs it names, then sync again. On a voting control plane, use `talosctl -n <ip> etcd members` to match a voter ID to a hostname or peer URL and `talosctl -n <ip> etcd status` to see the local member and leader. A voter still counts after its machine leaves the cluster's file.
- **The file is two minors or more ahead:** no minor is skipped. Set a version of the next minor, run `autark8s cluster sync <cluster>` and go on from there.
- **A node is newer than the file:** sync runs no upgrade to an older version. A plan that makes and changes no node is refused, in a dry run too: so is one of only DNS, files or host changes, and one that only starts a lost VM on its old disk. Set `kubernetes_version` to the newest the nodes run, commit it and sync again. To go back a patch instead, with no node lost, run `autark8s cluster upgrade <cluster>`.
- **A node was taken out of the file and Kubernetes still lists it:** the dry run fails, and sync says to run `kubectl delete node <name>` if the node is gone for good.

The rules are in [what sync does with a version](../../design/kubernetes-upgrades.md#what-sync-does-with-a-version).

## When it stops

**If the snapshot fails,** Kubernetes has yet to start. Sync still makes the DNS and writes the files, and holds the machines. Fix the cause and repeat the same command. Every attempt takes a new snapshot.

**If the upgrade starts and stops,** the closing lines name the saved snapshot again. Run `autark8s cluster upgrade <cluster>` and then `autark8s cluster sync <cluster>`. A sync alone can miss an unfinished upgrade once the machine configs name the new version.

A step that takes more than 10 minutes is stopped, and the command says which one. A failure or an interrupt stops it too. When it is the upgrade that stops, not its dry run, the command lists the components that this run finished on each node. What an earlier run finished may be missing from the list. A node that was in the middle of a step may still finish it by itself. After a failure, a sync still makes the DNS and writes the files, and holds the machines; after an interrupt it starts nothing more.

When the dry run keeps failing and another change can't wait, and every node still runs the old version, as after a dry run that fails from the start, set `kubernetes_version` back to it, commit it and sync. When the nodes run two versions, a change that makes or changes no node waits until the upgrade is finished or the node repaired, and so does a machine config change of a node already on the newer minor. `autark8s cluster sync <cluster> --files-only` still writes the rendered files then; it runs no OpenTofu and makes no DNS.

If an upgrade stopped halfway and can't go on because a node's VM is lost, and etcd still has quorum, make the node again on its host:

1. Set `kubernetes_version` back to what the refusal names, or to what the last sync applied, and commit it.
2. Make the node again. Its plan then changes no machine config, and the node joins on the version in the file.
   - For a control plane, follow [replacing a control plane](../runbooks/control-plane-failure/replace-a-control-plane-while-etcd-has-quorum.md).
   - For a worker, run `autark8s cluster sync <cluster>`, and answer `y` only when `Machines` makes nothing but that worker, and no line says `DELETE`, `START` or `RESTART`:
     - with its disk kept: `make the VM of <worker> on <host> again, with the system disk it has`;
     - with its disk lost: `make <worker> on <host> again, with an empty system disk`, and a line for each data disk that is lost too, ``make <worker>'s data disk `<disk>` on <host>``.
   - If the sync refuses, set `kubernetes_version` to the version the refusal says to set, commit it, and sync again. If `kubernetes_version` is not what the last sync applied, the list also says `change the config of` every node; that is expected.
3. Set `kubernetes_version` forward again, commit it, and sync.

Where a lost control plane can't be made again on its host and the host is gone for good, go to [removing a host that is gone for good](../runbooks/remove-a-host-that-is-gone-for-good.md), with `kubernetes_version` as step 1 above set it; this was not run after a stopped upgrade. Otherwise there are no steps yet: leave the control planes that run as they are, and don't take the lost one out of the file.

When `talosctl` itself fails, the command's last line says only that. What `talosctl` said is above it, with the node's address when it is about one node. If that is about a node's kubelet, look at the kubelet, `<ip>` being the node's address:

```sh
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> service kubelet
talosctl -n <ip> logs kubelet
```

Fix what they show, then run the command again. If they show nothing you can fix, stop there, and leave every node and `kubernetes_version` as they are: there are no steps for this yet.

### A removed feature gate, flag or API version

Each Kubernetes minor removes some. `talosctl`'s dry run fails on a removed feature gate, flag, admission plugin or API version, and prints a table with the node's address, the component and the setting, or the API version and how many objects use it. The list stays visible and sync applies none of the planned changes.

- **Objects of a removed API version:** move them to a newer one, then run the sync again.
- **A setting from a patch of yours** can't be taken out by the next sync alone: the plan that holds the fix waits for the upgrade, which the old setting fails. Where the plan changes a machine config and the answering nodes all run one version, sync says so under the dry run's failure.

  1. Set `kubernetes_version` back to what the nodes run, and commit it.
  2. Take the setting out of the patch, commit it, and run `autark8s cluster sync <cluster>`.
     - Expected: no `Kubernetes` step in the list, and its changes are made.
  3. Set `kubernetes_version` forward again, commit it, and sync.
     - Expected: the upgrade, as under **Sync** at the top of this page.

### What is checked

The dry run refuses a node that doesn't answer, and one whose kubelet is not healthy. After it, the command checks that every node is `Ready` and that etcd is healthy on every control plane, and names what is not, above its question:

```text
etcd is not healthy on small-cp-2 (10.32.1.12)
an upgrade can stop halfway while this lasts
```

This later health check only warns. Answer `n`, fix what it names, and run the command again. With `--apply` it upgrades all the same, and an upgrade started on such a fault can stop after some minutes with part of the cluster on the new version. After a dry run or an upgrade that failed, it checks again and names what it finds.

After an upgrade that succeeded it checks once more, with each node's kubelet version. A node that is not `Ready` or an etcd that is not healthy is named, and the command goes on: the upgrade happened and need not be run again. When `etcd` is unhealthy while all listed nodes are `Ready` on the target version, `all <n> nodes of <cluster> are Ready on Kubernetes <version>` is still printed below the `etcd is not healthy` line. When a node is not `Ready`, `kubectl get nodes` fails (`could not read whether the nodes of <cluster> are Ready: ...`), or a node reports no kubelet version, `upgraded ...` is printed without the `all <n> nodes of <cluster> are Ready on Kubernetes <version>` line. Look into it as below once the command has ended.

A fault is named once etcd or Kubernetes has noticed it, which can take about half a minute. A `could not read` line means the command could not tell. To look yourself, `<ip>` being a control plane's address:

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
kubectl get nodes
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> service etcd
```

- Expected: every node `Ready`, and etcd running and healthy on each control plane.

Once the fault is gone, run the command again: it carried on and finished on Talos nodes in containers, not tried on VMs.
