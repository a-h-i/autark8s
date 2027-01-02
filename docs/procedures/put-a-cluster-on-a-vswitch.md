# Putting a cluster on a vSwitch

Connects a cluster's hosts through a vSwitch, a provider's private network between servers, so its nodes on different hosts share one network, and so it can hold public addresses from the vSwitch's subnets.

- **Needs:** each of the cluster's hosts has a host file ([describe-a-host.md](describe-a-host.md)) and is listed in `topology/clusters/<cluster>.yaml`.
- **Leaves:** `topology/vswitches/<vswitch>.yaml` naming the cluster, every host of the cluster connected to the vSwitch, and, for a running cluster, its VMs on the vSwitch's bridge.
- **A new cluster** stops after step 3: each host's bridge appears with its next `autark8s host configure <host>`, before any VM exists. **A running cluster** also takes step 4, which moves its VMs off their old bridge, and is down for about a minute in it.

Run every command from the repo root. `<cluster>` is the cluster, `<id>` its ID, `<vswitch>` the vSwitch and `<vlan>` its VLAN. [docs/project/topology.md](../project/topology.md#vswitchesnameyaml-one-per-vswitch) has every field of the file. What the `network` role does, step by step: [host#network](../reference/playbooks/host.md#network).

## 1. The vSwitch

Treat clusters on one vSwitch as if they trusted each other's machines: give a cluster that runs untrusted workloads, such as CI, [a vSwitch of its own](../../design/networking/firewalls.md#5-clusters-that-share-a-vswitch).

<!-- tabs -->

**Your provider**

Create the private network in the provider's panel or API, on a VLAN from 4000 to 4091, then write its file:

```sh
autark8s vswitch add <vswitch> --vlan <vlan> --subnet <network>/<mask>=<gateway>
```

`--subnet` is a public subnet the provider routes to it, with its gateway: repeat it for each one, or leave it out when there is none. Their order sets the routing tables on the nodes. For a vSwitch that has a file already, add a subnet at the end of `subnets` by hand.

**At Hetzner**

Use the [Hetzner guide](hetzner-vswitch.md) to declare a new network locally or import an existing one. Attach the cluster before syncing. An explicit empty cluster map disconnects all servers on apply.

<!-- /tabs -->

## 2. The cluster

Put the cluster on the vSwitch, with no public addresses:

```sh
autark8s vswitch cluster add <vswitch> <cluster>
```

It adds `<cluster>: { addresses: [] }` under `clusters` in the file. For a cluster that hands out public addresses, add blocks from the vSwitch's subnets:

```sh
autark8s vswitch address add <vswitch> <cluster> <address>/<prefix>...
```

A bare address is one address, `/32`. `autark8s vswitch address remove <vswitch> <cluster> <address>/<prefix>...` takes blocks away again.

To take a cluster off again, run `autark8s vswitch cluster remove <vswitch> <cluster>`. To move it to another vSwitch, take it off the old one first: a cluster is on one at most.

These commands write the file anew: its spacing, comments and order may change.

Check it: `autark8s check --only topology-schema`. For a cluster already in the repo, run `mise run check` too.

After adding or removing public addresses, also by taking a cluster off its vSwitch, run `autark8s cluster sync <cluster> --files-only` and commit its `lb-pools.yaml`: the `cluster-files` check fails while it is out of date.

## 3. The hosts

<!-- tabs -->

**Your provider**

In the provider's panel or API, connect each host of the vSwitch's clusters to the private network, on the uplink in its host file. A provider firewall must pass the VLAN's packets.

**At Hetzner**

[Preview membership and apply](hetzner-vswitch.md#review-membership-and-apply). Review every removal, including unmanaged servers. Check readiness with `autark8s hetzner vswitch status <vswitch>`. Robot's firewall applies to vSwitch traffic too. Verify that it is off for each server.

<!-- /tabs -->

## 4. A running cluster's VMs

**Moving from another vSwitch,** a move nobody has run yet: the cluster can go down from step 4.1, not only in 4.3. Where no other cluster on a host uses the old vSwitch, 4.1 removes the old bridge's VLAN port, and the nodes lose each other across hosts until their NICs move. So tell the users (4.2) first, and go straight on to 4.3. At Hetzner, sync the old vSwitch only after this section: that sync disconnects the servers it no longer needs.

1. **The new bridges:** `autark8s host configure <each host>`. It shows the storage plan and its changes, then asks: answer yes only when the plan's `actions` are empty and the changes are the new network's.
   - Expected: `br-vlan<vlan>` exists, with the port `vlan<vlan>` on the uplink, MTU 1400.
   - The old bridge, such as `br-local-<id>`, stays: the role keeps a bridge the topology dropped while VMs have ports on it, and only removes its addresses. It has none, so the running VMs and the forwarded API ports are untouched.
2. Tell the cluster's users that it goes down for about a minute (allow a few minutes' margin).
3. **The NICs:** `autark8s cluster sync <cluster> --verbose`. It shows OpenTofu's whole plan, then a short list, and asks: read the plan before you answer.
   - Expected: each VM changes in place, and only its node NIC's bridge, from the old bridge to `br-vlan<vlan>`. `terraform_data.vms` changes in place too. Any other change to the cluster in the same commit, such as new VMs, shows up beside them.
   - **Answer no** if a volume is destroyed or replaced, or a VM is on another host's provider.
4. **The check:** on each host, `ssh root@<ip> virsh domiflist <vm>` shows each VM's node NIC on `br-vlan<vlan>`. The sync restarts each running VM to move its NIC. When one still shows the old bridge, restart the VMs one at a time, the control plane first.
5. **The nodes:**

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   kubectl wait node --all --for=condition=Ready --timeout=10m
   kubectl -n kube-system rollout status ds/cilium
   kubectl -n kube-system rollout status ds/cilium-envoy
   ```

   - Expected: every node `Ready` and both DaemonSets rolled out. The workers showed `NotReady` for about a minute while their NICs moved; that is the downtime.
   - `kubectl -n kube-system exec <cilium pod> -c cilium-agent -- cilium-dbg status` shows WireGuard with one peer for each other node.

6. **The old bridge:** `autark8s host configure <each host>` deletes it, as no VM uses it any more. Answer yes only when the storage plan's `actions` are empty and the changes are the old bridge's removal. Without this, it stays, empty.
7. **Public addresses,** when the cluster takes them from the vSwitch: `autark8s cluster prove public-reply <cluster> <hostname>` prints `PASS` for each; [public-address-not-answering.md](../troubleshooting/public-address-not-answering.md) says what a healthy address looks like and how to read a capture.

When it doesn't work: [cross-vswitch-connectivity.md](../troubleshooting/cross-vswitch-connectivity.md).
