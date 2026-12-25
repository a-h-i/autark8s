# Taking an etcd snapshot

Saves etcd's whole state, which is the cluster's, in one file. Nothing takes one for you.

- **Needs:** a healthy cluster. If etcd doesn't run, don't take one over the one you have: see [a control plane has failed](../troubleshooting/control-plane-failed.md).
- **Leaves:** `etcd.snapshot` in the cluster's runtime folder, which `autark8s cluster runtime-folder <cluster>` prints, in place of an earlier one. It holds every Secret of the cluster.

Take one before anything that can lose etcd's data, such as a reboot or an upgrade of a control plane, and after a change you can't make again. `<ip>` is a control plane's address.

1. **Get the credentials,** in the project's root:

   ```sh
   export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
   eval "$(autark8s cluster kubeconfig <cluster>)"
   config="$(autark8s cluster talosconfig <cluster>)" &&
     export TALOSCONFIG="$config"
   ```

   - Expected: no error. If there is one, stop here.

2. **Check the cluster:**

   ```sh
   talosctl -n <ip> etcd members
   kubectl -n flux-system get kustomizations
   ```

   - Expected: every control plane is a member with `LEARNER` `false`, and every Kustomization is `True`. One that isn't doesn't stop the snapshot, which saves the cluster as it is.

3. **Take the snapshot:**

   ```sh
   folder="$(autark8s cluster runtime-folder <cluster>)" &&
     talosctl -n <ip> etcd snapshot "$folder/etcd.snapshot"
   ```

   - Expected: the snapshot saved, with its size and key count. If it prints an error, you have no snapshot: don't start the work you wanted it for.

4. **Copy `"$folder/etcd.snapshot"` to a private place of your own,** never the repository, with the cluster and the time in its name. The runtime folder is emptied when you log out, or at reboot when lingering is on (and on macOS). Delete the copy when it has served.

A restore also needs `talos/<cluster>/secrets.sops.yaml` from the project, and an age key that decrypts it.
