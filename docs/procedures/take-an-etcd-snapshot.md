# Taking an etcd snapshot

Saves etcd's whole state, which is the cluster's, in one file. Nothing takes one for you.

- **Needs:** a healthy cluster. If etcd doesn't run, don't take one over the one you have: see [a control plane has failed](../troubleshooting/control-plane-failed.md).
- **Leaves:** `$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd.snapshot`, in place of an earlier one. It holds every Secret of the cluster.

Take one before anything that can lose etcd's data, such as a reboot or an upgrade of a control plane, and after a change you can't make again. `<ip>` is a control plane's address.

1. **Get the credentials,** in the project's root:

   ```sh
   export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
   eval "$(autark8s cluster kubeconfig <cluster>)"
   config="$(autark8s cluster talosconfig <cluster>)" &&
     export TALOSCONFIG="$config"
   ```

   - Expected: no error. If there is one, stop here.
   - On macOS, then run `export XDG_RUNTIME_DIR="${TALOSCONFIG%/autark8s/*}"`.

2. **Check the cluster:**

   ```sh
   talosctl -n <ip> etcd members
   kubectl -n flux-system get kustomizations
   ```

   - Expected: every control plane is a member with `LEARNER` `false`, and every Kustomization is `True`. One that isn't doesn't stop the snapshot, which saves the cluster as it is.

3. **Take the snapshot:**

   ```sh
   talosctl -n <ip> etcd snapshot "$XDG_RUNTIME_DIR/autark8s/<cluster>/etcd.snapshot"
   ```

   - Expected: the snapshot saved, with its size and key count. If it prints an error, you have no snapshot: don't start the work you wanted it for.

4. **Copy it to a private place of your own,** never the repository, with the cluster and the time in its name. The runtime folder is emptied when you log out, on macOS at a reboot. Delete the copy when it has served.

A restore also needs `talos/<cluster>/secrets.sops.yaml` from the project, and an age key that decrypts it.
