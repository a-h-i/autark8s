# Restoring a cluster's etcd from a snapshot

- **The goal:** a cluster with one control plane has the state of its last snapshot back: the API answers, every node is `Ready` and every Kustomization is `True`.
- **Triggered by:** the control plane's etcd data is lost or broken and etcd does not start, while the VM, its disk and its Talos config are fine. Not sure which case you are in, or the VM is lost: [a control plane has failed](../troubleshooting/control-plane-failed.md). This page was run on a cluster with one control plane that had a snapshot of itself. A restore after [a move](move-a-control-plane.md)'s reset of the old control plane has not been run: that snapshot comes from a cluster with two etcd members, and the node that took it is reset.

A cluster with one control plane has one etcd member, so its snapshot is the only copy of the cluster's state. A change made after the snapshot is undone: an app changed since then, a Secret rotated since then.

This page is for a cluster with one control plane, whose VM runs.

`<cluster>` is the cluster and `<ip>` its control plane's address. Run every command from the project's root, in one shell.

## 1. When to take a snapshot

A snapshot is a file of the whole cluster state: it holds every Secret. Keep it where only you read it, never in the repository, and remove it when its purpose has passed. `$XDG_RUNTIME_DIR` is cleared when you log out: copy a snapshot that must last to a private place of your own before you do.

- **Before each step that can lose etcd's data:** restarting or upgrading the control plane, and before [moving a control plane](move-a-control-plane.md). What a restore after the move's reset needs has not been run.
- **After a change you cannot make again,** such as an app's data written into the cluster by hand.

```sh
eval "$(autark8s cluster kubeconfig <cluster>)"
export TALOSCONFIG="$(autark8s cluster talosconfig <cluster>)"
talosctl -n <ip> etcd members
kubectl -n flux-system get kustomizations
talosctl -n <ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd.snapshot"
```

- Expected: one member with `LEARNER` `false`, every Kustomization `True`, and the snapshot saved with its size and key count.
- A restore needs the cluster's Talos secrets, `talos/<cluster>/secrets.sops.yaml` in the project: etcd's Secrets are encrypted with a key in it ([secrets.md](../../design/secrets.md)).

## 2. Wipe etcd's data

Skip this step when `talosctl -n <ip> service etcd` already says `Preparing`.

```sh
talosctl -n <ip> reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL
```

- It wipes the partition that holds etcd's data and nothing else: the machine config and the node's identity stay. The node reboots.
- Expected: the command ends after about a minute.

## 3. Check that etcd waits

```sh
talosctl -n <ip> service etcd
autark8s cluster sync <cluster>
```

- Expected: `STATE` is `Preparing`; repeat the command for a few minutes while the node starts. The API does not answer.
- Expected: the sync's plan neither creates nor replaces `talos_cluster`. Apply nothing, and run no `autark8s cluster bootstrap`: [what sync does](#what-sync-does).

## 4. Recover

```sh
talosctl -n <ip> bootstrap --recover-from="$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd.snapshot"
```

- Expected: it prints the snapshot's hash, revision and key count. The API answers within a minute or two: `kubectl get --raw /readyz` prints `ok`.
- The member has a new ID: the recovery makes a new etcd cluster from the snapshot's data.

## 5. Restart Cilium

After the recovery, the worker's Cilium agent has no backend for the API's Service until it restarts. Without this step, the pods that reach the API through that address (Flux's controllers, cert-manager) crash with `no route to host`, though every node and Kustomization still shows `Ready`.

```sh
talosctl -n <ip> etcd members
kubectl get nodes
kubectl -n kube-system rollout restart daemonset/cilium
kubectl -n kube-system rollout status daemonset/cilium --timeout=10m
```

- Expected: one member; every node `Ready`; the rollout finishes within a few minutes.
- The pods that crashed come back by themselves, after a restart delay of up to five minutes.

## 6. Check

```sh
kubectl get pods -A
flux reconcile kustomization apps
kubectl -n flux-system get kustomizations
autark8s cluster sync <cluster>
```

- Expected: within ten minutes every pod is `Running` or `Completed`; `flux reconcile` ends with an applied revision; every Kustomization is `True`; sync ends with `<cluster> matches its topology: nothing changed`.
- Remove the snapshot when it is no longer needed.

## What sync does

`autark8s cluster sync` bootstraps etcd through OpenTofu's `talos_cluster`, when that resource is created or replaced. With etcd down, its plan neither creates nor replaces `talos_cluster`, and after the recovery it changes nothing. Sync never starts a recovery, so it does not bootstrap a second etcd over the one being restored.

If a plan shows `talos_cluster` created or replaced, don't apply it: it would bootstrap an empty etcd.
