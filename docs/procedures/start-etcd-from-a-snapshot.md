# Starting etcd from a snapshot

Makes a control plane whose etcd waits start from a snapshot, and brings the cluster's pods back.

- **Needs:**
  - a control plane that answers on its address and whose [etcd has no data](../troubleshooting/control-plane-failed.md#etcd-has-no-data): a new VM, or one whose etcd data was wiped;
  - the snapshot's path in the variable `snapshot`, as the caller's page left it;
  - the cluster's Talos secrets, `talos/<cluster>/secrets.sops.yaml` in the project: etcd's Secrets are encrypted with a key in it ([secrets.md](../../design/secrets.md)).
- **Leaves:** every control plane an etcd member, the API answering, every node `Ready`, a new pod able to start on each worker, with the state of the snapshot, and the cluster left for you to inspect.

**If you don't see what a step says, stop there.** Keep the snapshot and the node as they are. Stay logged in: a logout can delete a snapshot in the runtime folder. Unless the step names a page, there are no steps yet for going on from there: don't wipe the node, and start no other recovery.

`<cluster>` is the cluster, `<cp>` the name of the control plane that waits (or of the first by name if several do), `<ip>` its address, and `<worker-ip>` a worker's. An address is `10.32.<id>.<ip_last_octet>`, from `topology/clusters/<cluster>.yaml`.

Run every command from the project's root, in the shell the caller's page set up, with `TALOSCONFIG` from `cluster talosconfig`.

1. **Restore, on one control plane only.** Others join it by themselves; a second restore could start a second cluster. **On Talos 1.14** the command refuses: [recover by hand](#recover-by-hand-on-talos-114) instead, then go on with step 2.

   The command shows what it will do, and asks. **Answer `y` only when it names your cluster, the control plane `<cp>` and the snapshot you mean, and prints no warning.** Otherwise answer `n` and stop.

   ```sh
   autark8s cluster snapshot restore <cluster> "$snapshot"
   ```

   - Expected: `etcd of <cluster> runs on` the control plane. Sending the snapshot can take up to 30 minutes on a slow line, then etcd has five to start. Don't interrupt it.
   - **`nothing was restored` or `nothing changed`:** etcd has no snapshot yet, and yours is untried. If it names the file, or says that the path is empty, set `snapshot` again, and in a new shell `TALOSCONFIG` too (as in step 1 of the runbook): the later steps need it. Then run it again. If it says to wait, that a control plane `does not answer`, that `nothing shows whether` it has an etcd, or something about its time or clock, wait a few minutes and run it again. If it still says so, or for anything else, stop. Don't add `--gone` here.
   - **`etcd refused the snapshot`:** the control plane waits again. Don't wipe. Keep the node and every copy of the snapshot, and run this step once more with the same file, since a fault of the node ends like this too. If it is refused again, run it with another snapshot if you have one. **With none left to try, stop.** The command had checked the file, so the fault is probably the node's: keep the node and every copy, since there are no steps for this yet.
   - **`The outcome is unknown`:** don't restore again, and don't wipe. Repeat only the commands it prints, which change nothing. Go on once `service etcd` says `Running` and `OK`. If it doesn't, stop, and keep the node and every copy of the snapshot.

2. **Credentials, then the API.** Take them from the recovered cluster, never from before the loss:

   ```sh
   eval "$(autark8s cluster kubeconfig <cluster>)"
   ```

   - **Stop if `cluster kubeconfig` prints an error:** `kubectl` then reaches no cluster.

   ```sh
   kubectl get --raw /readyz
   ```

   - Expected: `ok`. Repeat it until it does, for up to five minutes; `cluster kubeconfig` waits for the credentials, not for the API.
   - **Still no answer after five minutes:** stop here. Don't wipe the node, recover again or run `cluster sync`. To see whether the way to the API is at fault, use only the checks under [Healthy](../troubleshooting/api-unreachable.md#healthy): they change nothing. Leave the rest of that page: there are no steps for this yet.

3. **Check the cluster.**

   ```sh
   talosctl -n <ip> etcd members
   kubectl get nodes
   ```

   - **A worker you dropped with a dead host is still listed,** `NotReady`: the snapshot knows it. Delete it with `kubectl delete node <name>`, once you have checked that `topology/clusters/<cluster>.yaml` no longer names it.
   - Expected within a few minutes: every control plane, and nothing else, is a member with `LEARNER` `false`, and every node is `Ready`. **If not, stop.** Keep every control plane, its disk and every copy of the snapshot, and don't recover or bootstrap another one: there are no steps for this yet.
   - **On Talos 1.14,** then [restart the kubelets and Cilium](#restart-the-kubelets-and-cilium-on-talos-114) before step 4.

4. **Check that a new pod starts on each worker.** Nodes `Ready` and old pods running prove nothing here. Run it for one worker at a time, with `<worker>` its node name and any image your cluster can pull:

   ```sh
   probe=$(kubectl -n default create -o name -f - <<'YAML'
   apiVersion: v1
   kind: Pod
   metadata:
     generateName: restart-check-
   spec:
     nodeSelector: {kubernetes.io/hostname: <worker>}
     automountServiceAccountToken: false
     restartPolicy: Never
     containers:
       - name: probe
         image: curlimages/curl:8.12.1
         command: [sleep, "300"]
         securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}, seccompProfile: {type: RuntimeDefault}, runAsNonRoot: true, runAsUser: 100}
   YAML
   ) && kubectl -n default wait --for=condition=Ready "$probe" --timeout=120s &&
     kubectl -n default delete "$probe"
   ```

   - Expected: the pod becomes `Ready` within two minutes, and is deleted. It has a name of its own, so no other pod is touched.
   - **If a command fails, the pod stays for you to look at, and nothing deletes it.** Stop before the next worker. `Pending` alone does not show that the kubelet is at fault: read `kubectl -n default describe "$probe"` for scheduling and image events. Delete the pod when you are done. When the events point at the node, there are no steps for this yet.

5. **Inspect the cluster.**

   ```sh
   kubectl get nodes
   kubectl get deployments,statefulsets,daemonsets -A
   kubectl get pods -A
   kubectl -n flux-system get kustomizations
   ```

   - Flux's controllers, cert-manager and trust-manager can crash while the API is away. They come back by themselves, within about six minutes of the restore.
   - A Kustomization that says `dependency … is not ready` becomes `True` by itself within a few minutes.
   - In the first minutes a Kustomization can still show `True` from before the loss, so look again before you call it done.
   - What else you find is yours to judge.

If a runbook sent you here, go back to it for its next step.

## Recover by hand, on Talos 1.14

Only for step 1, and only when the nodes run Talos 1.14. If the snapshot's name ends in `.age`, decrypt it first:

```sh
autark8s cluster snapshot decrypt "$snapshot"
```

- Expected: the path of the plain snapshot, beside it, which ends in `.snap`.
- **On an error, stop.** If it says that the plain file `already exists`, keep both files. Copy the encrypted one to an empty folder of your own, set `snapshot` to that copy, and decrypt that.

Then recover, on one control plane only:

```sh
autark8s cluster snapshot verify <cluster> "${snapshot%.zst.age}" &&
  talosctl -n <ip> bootstrap --recover-from="${snapshot%.zst.age}"
```

- Expected: the snapshot is whole, then `talosctl` prints its hash, revision and key count, and no error.
- **If `verify` prints the error,** etcd was asked nothing. In a new shell, set `TALOSCONFIG` and `snapshot` again as the caller's page says, then repeat this. Never run the second command without the first: without a file it starts an empty etcd.
- **Stop if `talosctl` prints an error,** even after the hash: etcd has not taken the snapshot, which is still untried. Don't recover again or wipe. Keep the node and every copy of the snapshot: there are no steps for this yet.

```sh
talosctl -n <ip> service etcd
```

- Expected: `STATE` is `Running`; repeat the command for a minute or two. Then go back to where you came from.
- **Stop if `etcd` goes to `Failed`, or is not `Running` within a few minutes.** Don't recover again or wipe here. Keep the node and every copy of the snapshot, and any other snapshot you have: there are no steps for this yet.

### Restart the kubelets and Cilium, on Talos 1.14

After step 3, before step 4. `talosctl` sends the snapshot with its old revision, so the kubelets and Cilium wait for changes that never reach them, until they restart.

1. **Restart each worker's kubelet:**

   ```sh
   talosctl -n <worker-ip> service kubelet restart
   ```

   - Expected: no error. Run it for each worker. Pods on the worker stop and start again.

2. **Restart Cilium:**

   ```sh
   kubectl -n kube-system rollout restart daemonset/cilium
   ```

   - Expected: `daemonset.apps/cilium restarted`.

3. **Wait for the rollout:**

   ```sh
   kubectl -n kube-system rollout status daemonset/cilium --timeout=10m
   ```

   - Expected: the rollout finishes within a few minutes: a new Cilium pod starts on each node.
   - Pods that crashed with `no route to host` come back by themselves, after a restart delay of up to five minutes.
   - A node can turn `NotReady` for a minute meanwhile. Go on once `kubectl get nodes` shows every node `Ready` again.
