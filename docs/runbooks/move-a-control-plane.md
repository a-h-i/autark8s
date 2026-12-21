# Moving a control plane to another host

- **The goal:** a cluster with one control plane has it on another host, and the old VM is gone.
- **Triggered by:** the control plane's host is being retired, or its drives are too slow for etcd.

**Unverified:** these steps were run once, on a release whose commands had other names and whose API name pointed at one chosen control plane. They have not been run in this form. The website leaves this page out until they have been.

The API follows the control planes by itself ([api-proxy.md](../../design/networking/api-proxy.md)): the API name has one address per host that runs a control plane of the cluster, and the proxy on each of those hosts passes a connection to a healthy control plane. So adding `<new>` adds its host, and removing `<old>` removes the old one.

`<cluster>` is the cluster, `<old>` and `<new>` the two control planes, `<old-host>` and `<new-host>` their hosts. Run every command from the project's root.

**Do it in one sitting.** From step 2 to step 3 etcd has two members, and losing either stops it. Don't reboot or update either host meanwhile.

## 1. Before

- The new host already runs a node of the cluster. Otherwise: [add-a-host-to-a-cluster.md](add-a-host-to-a-cluster.md).
- Check the cluster:

  ```sh
  eval "$(autark8s cluster kubeconfig <cluster>)"
  export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
  talosctl -n <old ip> etcd members
  kubectl -n flux-system get kustomizations
  kubectl get pods -A -o wide --field-selector spec.nodeName=<old>
  ```

  - Expected: one etcd member, every Kustomization `True`, and on `<old>` only control plane pods, DaemonSet pods and pods that can run elsewhere.

- `talosctl` reaches the nodes through the API name, not by their addresses: leave the talosconfig's endpoints alone and name the node with `-n`.

## 2. The new control plane joins

1. `topology/clusters/<cluster>.yaml`: the control plane pool gains `<new>`, with `host: <new-host>` and an unused `ip_last_octet`. Then `autark8s cluster sync <cluster> --files-only`, `mise run check`, and commit.
2. **The API proxy,** before the API name points at `<new-host>`:
   - `autark8s host configure <new-host>`. Read what it would change, then answer yes.
     - Expected: HAProxy installed and running, with `<new>` as its server and `<old-host>` as a backup. Until `<new>` exists, its connections go to the backup.
   - `autark8s host configure <old-host>`.
     - Expected: `<new-host>` added as a backup, and nothing else.
3. `autark8s cluster sync <cluster>`. It shows the DNS changes and the plan, and asks: read them before you answer.
   - Expected in the DNS: the API name gains `<new-host>`'s address.
   - Expected in the plan: `<new>`'s domain, volumes, config ISO and Talos machine added; every node's machine config changed in place, with a `StaticHostConfig` for `<new>`; `talos_cluster` and `terraform_data.vms` changed in place.
   - **Answer no** if `talos_cluster` is replaced: a create aimed at an empty control plane would bootstrap a second etcd.
4. Check that it joined:

   ```sh
   talosctl -n <old ip> etcd members
   talosctl -n <old ip>,<new ip> etcd status
   kubectl wait node/<new> --for=condition=Ready --timeout=5m
   talosctl -n <every node ip> get statichosts
   curl -sk --resolve <api name>:6443:<new-host address> https://<api name>:6443/version
   ```

   - Expected: two members, `LEARNER` `false` for both, and the same raft index. In the run this took under two minutes.
   - Expected: `<new>` is `Ready`, with its API server, controller manager and scheduler.
   - Expected: each node lists both control planes' addresses for the API name, and `curl` gets an answer, with status 401.

5. **Take a snapshot:**

   ```sh
   talosctl -n <old ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd-before-move.snapshot"
   ```

   - It holds the cluster's Secrets, so it stays under `$XDG_RUNTIME_DIR`.
   - It is the only way back after step 3.

## 3. The old control plane leaves

The point of no return.

1. `talosctl -n <old ip> reset --wait=false`
   - It drains the node, leaves etcd, wipes the disk and powers the VM off.
   - Expected: `talosctl -n <new ip> etcd members` shows one member. In the run that took 15 seconds.
   - Meanwhile `<old-host>`'s proxy has no healthy server of its own, and passes connections to `<new-host>`.
2. `kubectl delete node <old>`
3. **Don't start the VM again,** and run no `cluster sync` before step 4: its config ISO is still attached, so it would install and join etcd again.

## 4. The old VM leaves the topology

1. `topology/clusters/<cluster>.yaml`: `<old>` goes. `<old-host>` stays in `hosts` while it runs another of the cluster's VMs. Then `autark8s cluster sync <cluster> --files-only`, `mise run check`, and commit.
2. `autark8s cluster sync <cluster>`.
   - Expected in the DNS: `<old-host>`'s address leaves the API name, unless the host runs another control plane of the cluster.
   - Expected in the plan: `<old>`'s domain, volumes, config ISO and Talos machine destroyed; every node's `StaticHostConfig` for `<old>` removed; `talos_cluster` changed in place, and its `node` too when `<old>` was first by name.
   - Before it asks, it lists `<old>`'s system disk among the volumes the plan deletes, and names `<old>` as a control plane whose etcd member the disk holds. Step 3 already took that member out of etcd, so answer yes.
   - **Answer no** if it names any other control plane, or if `talos_cluster` is replaced.
3. Wait for the API name's TTL. Then the proxies:
   - `autark8s host configure <old-host>`.
     - Expected: the cluster leaves its HAProxy config, and HAProxy is removed when no other cluster has a control plane there.
   - `autark8s host configure <new-host>`.
     - Expected: `<old-host>` leaves its backups.
4. Check:

   ```sh
   autark8s cluster sync <cluster>
   kubectl get nodes
   kubectl -n flux-system get kustomizations
   autark8s cluster tofu <cluster> -- output dns_records
   ```

   - Expected: sync ends with `<cluster> matches its topology: nothing changed`; every node is `Ready`; every Kustomization is `True`; `dns_records` lists only `<new-host>`.

## 5. After

- Some hours later, count etcd's warnings:

  ```sh
  talosctl -n <new ip> logs etcd | grep -c 'slow fdatasync'
  talosctl -n <new ip> logs etcd | grep -c 'took too long'
  ```

  - Warnings during the join are expected. A steady stream after it means the drives are too slow for etcd, and the control plane moves again the same way.

- Remove the snapshot of step 2.
- When the API doesn't answer: [the API is unreachable](../troubleshooting/api-unreachable.md).
