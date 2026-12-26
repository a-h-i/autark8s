# Retiring a host

- **The goal:** a host holds none of your data, nothing in the project names it, and it is cancelled.
- **Triggered by:** a server is replaced, or leaves every cluster.

**Stop if a result is not what a step says:** change nothing more, and ask in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), never with a secret. A host that doesn't answer, with a VM of a cluster still on it, is [not covered](https://github.com/a-h-i/autark8s/issues/378).

**Can't be undone:** the wipe and the cancellation.

`<host>` names its file in `topology/hosts/`. Note the `<address>` in it: step 5 removes the file. Work in the project's root.

## 1. Move or remove its VMs

[Move](move-a-control-plane.md) each control plane on it, and [remove](../procedures/remove-a-worker.md) each worker.

## 2. Take it out of each cluster

For each cluster that lists it in `hosts`, do steps 1 and 2 of [taking a host out of a cluster](../procedures/take-a-host-out-of-a-cluster.md). Skip step 3: the wipe covers it.

## 3. Take it off its vSwitches

Only for a host on a Hetzner vSwitch. For each file in `topology/vswitches/`:

```sh
autark8s hetzner vswitch sync <vswitch>
```

It must add no server, and remove only this one, by its number in `autark8s hetzner host list`. Then, unless it says `No changes`:

```sh
autark8s hetzner vswitch sync <vswitch> --apply
```

## 4. Wipe it

1. Check that no cluster lists it:

   ```sh
   grep -rnw '<host>' topology/clusters/
   ```

   A line that names `<host>` itself, not one such as `<host>-2`, sends you back to step 2.

2. Preview the wipe:

   ```sh
   autark8s host wipe <host>
   ```

   A running VM sends you back to step 1. **Stop** on a refusal, or an address or drive you don't mean.

3. Wipe it. **This does not ask, and can't be undone.**

   ```sh
   autark8s host wipe <host> --apply
   ```

   - A large hard disk takes hours.
   - A drive it could not erase still holds data: stop before cancelling.
   - At the end, check at your provider that the server is off.

- An SSD can keep data the preview calls not encrypted: have your provider erase that drive before you cancel.
- Its own system doesn't start? A rescue system or any Linux from the network will do.

## 5. Remove its files

```sh
git rm topology/hosts/<host>.yaml ansible/inventory/host_vars/<host>.sops.yaml
autark8s check
autark8s cluster sync <cluster>
git grep -w <host>
```

- Expected: the checks pass, and the sync, run for each cluster you took it from, says `nothing changed`.
- Remove what else `git grep` shows of `<host>` itself, commit and push.

## 6. Cancel it

1. Cancel the server through your provider. First note what may go with it, such as the end date.
2. Each admin forgets its key:

   ```sh
   ssh-keygen -R <address>
   ```

`HostSilent` fires when the host stops and ends within a day: silence it if it would page someone.
