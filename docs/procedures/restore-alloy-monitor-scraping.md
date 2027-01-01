# Restore Alloy monitor scraping

Use this when `AlloyComponentUnhealthy` points to a cluster node and Alloy stopped discovering ServiceMonitor or PodMonitor targets while the Kubernetes API was unreachable. This procedure only covers the node Alloy DaemonSet. The alert's `cluster` and `node` labels identify the affected pod's cluster and node. Restarting that pod briefly interrupts all collection on the node. Samples Alloy never scraped during the gap are gone, and logs still queued in memory are also lost.

**If a step shows something else, stop there.** Keep the Alloy logs and leave the pods in place. If the Kubernetes API is still unreachable, see [API unreachable](../troubleshooting/api-unreachable.md); for anything else, there are no steps for your case yet. If the alert has no `node` label, it is not about a node's Alloy (for example, the `alloy-rules` Deployment): leave its pod in place; there are no steps for it yet.

1. Load the kubeconfig for the cluster named in the alert and check the API.

   ```sh
   cluster_kubeconfig="$(autark8s cluster kubeconfig <cluster>)" &&
     eval "$cluster_kubeconfig" &&
     kubectl get --raw='/readyz'
   ```

   Expected `ok`.

2. Find the Alloy pod on the node named in the alert.

   ```sh
   kubectl -n alloy get pods -l app.kubernetes.io/instance=alloy --field-selector spec.nodeName=<node>
   ```

   Expected one Alloy pod. Read its log.

   ```sh
   kubectl -n alloy logs <alloy-pod> -c alloy
   ```

   Continue only if the log shows `error running crd manager` and `failed to configure informers` from `prometheus.operator.servicemonitors.this_node` or `prometheus.operator.podmonitors.this_node`, with an API connection error such as `no route to host` or `i/o timeout`.

3. Delete that pod so the DaemonSet starts a fresh one on the same node.

   ```sh
   kubectl -n alloy delete pod <alloy-pod>
   ```

   Repeat the pod listing from step 2. Expected a new pod on the same node with every container Ready.

4. Open the new pod's Alloy UI through a port-forward.

   ```sh
   kubectl -n alloy port-forward pod/<new-alloy-pod> 12345:12345
   ```

   Open `http://127.0.0.1:12345` and select the affected component. Expected a healthy component listing the monitors it discovered. Close the port-forward.

5. In Grafana, select `Mimir (clusters)` and start with `up{cluster="<cluster>"}`. Narrow the query to a target that stopped reporting from each affected monitor type. Expected fresh samples at `1`.
