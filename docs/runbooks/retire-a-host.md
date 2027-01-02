# Retiring a host

- **The goal:** the host holds none of your data, the project forgets it, and it is cancelled.
- **Triggered by:** a server is replaced, or leaves every cluster.

**Stop if a result is not what a step says:** change nothing more, and don't cancel the server. [Troubleshooting](../troubleshooting/README.md#hosts) lists the pages for a host: use them to look, not to change it. A host that is gone for good has [its own page](remove-a-host-that-is-gone-for-good.md).

**Can't be undone:** the wipe and the cancellation.

Work in the project's root. Note the `<address>` in `topology/hosts/<host>.yaml`: step 5 removes that file.

## 1. Move or remove its VMs

**Check the workers before the first move. Stop if removing those on this host would leave a cluster with no worker, or take away its last data disk:** there are no steps for that yet.

[Move](move-a-control-plane.md) each control plane on it, and [remove](../procedures/remove-a-worker.md) each worker.

## 2. Take it out of each cluster

For each cluster that lists it, do [steps 1 and 2](../procedures/take-a-host-out-of-a-cluster.md) only: the wipe covers step 3.

## 3. Take it off its vSwitches

Only for a host on a Hetzner vSwitch. For each file in `topology/vswitches/`:

```sh
autark8s hetzner vswitch sync <vswitch>
```

It may remove only this server (`autark8s hetzner host list` shows its number) and add none. If it says `pending work`, wait and run it again. Unless it says `No changes` or `Check readiness with autark8s hetzner vswitch status <vswitch>`:

```sh
autark8s hetzner vswitch sync <vswitch> --apply
```

## 4. Wipe it

1. Check that no cluster lists it:

   ```sh
   grep -rnw '<host>' topology/clusters/
   ```

   A line with `<host>` itself, not `<host>-2`: back to step 2.

2. Preview the wipe:

   ```sh
   autark8s host wipe <host>
   ```

   - Expected: lists every drive, then `Nothing was changed. To erase every drive of <host> and power it off, run autark8s host wipe <host> --apply, which does not ask.`
   - A running VM: back to step 1.
   - A refusal, or an address or drive you don't mean: stop.
   - If the server's own system doesn't start, boot a rescue system first: if `known_hosts` holds the old system's key, the refusal of the rescue key says how to go on.

3. Wipe it. **This does not ask, and can't be undone.**

   `HostSilent` fires after 3 minutes once the host stops and ends within a day: silence it before wiping if it would page someone.

   ```sh
   autark8s host wipe <host> --apply
   ```

   - Expected: prints `Every drive that <host> showed was erased. The server was told to power off and no longer answers.`
   - If it fails, read what it prints: it says whether anything was erased. Don't cancel the server until every drive is.
   - It takes hours on a large hard disk.
   - A drive it could not erase, or that a warning in the preview or at the end names, can still hold data: have your provider erase or destroy it before you cancel. The same goes for an SSD that held a volume of yours without encryption, as it can keep old copies.
   - Check at your provider that the server is off.

## 5. Remove its files

```sh
git rm topology/hosts/<host>.yaml ansible/inventory/host_vars/<host>.sops.yaml
git rm --ignore-unmatch ansible/inventory/host_vars/<host>.yaml
autark8s check
autark8s cluster sync <cluster>
git grep -w <host>
```

- Expected: the checks pass.
- Run `autark8s cluster sync <cluster>` for each cluster it left; each should print `nothing changed`.
- `git grep -w <host>` printing nothing (exit 1) is the clean result.
- Remove other mentions of `<host>` itself, then re-run `autark8s check` before committing and pushing.

## 6. Cancel it

1. Cancel the server through your provider. First note what may go with it, such as the end date.
2. Each admin forgets its key:

   ```sh
   ssh-keygen -R <address>
   ```
