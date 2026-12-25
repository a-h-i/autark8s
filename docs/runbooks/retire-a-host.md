# Retiring a host

- **The goal:** a host holds none of your data, nothing in the project names it, and it is cancelled.
- **Triggered by:** a server is replaced, or leaves every cluster.

Steps 3, 5 and 7 are for Hetzner. A user ran them once, on SATA SSDs, partly with releases before v0.2.

**Stop if a result is not what a step says:** change nothing more, and ask in [GitHub Discussions](https://github.com/a-h-i/autark8s/discussions), never with a secret. A host that doesn't answer, with a VM of a cluster still on it, is [not covered](https://github.com/a-h-i/autark8s/issues/378).

**Can't be undone:** the reset, the wipe and the cancellation.

`<host>` names its file in `topology/hosts/`, which holds `<address>`. `autark8s hetzner host list` shows its server `<number>`. Work in the project's root.

## 1. Move or remove its VMs

[Move](move-a-control-plane.md) each control plane on it, and [remove](../procedures/remove-a-worker.md) each worker.

## 2. Take it out of each cluster

For each cluster that lists it in `hosts`, do steps 1 and 2 of [taking a host out of a cluster](../procedures/take-a-host-out-of-a-cluster.md). Skip step 3: the wipe covers it.

## 3. Take it off its vSwitches

For each file in `topology/vswitches/`:

```sh
autark8s hetzner vswitch sync <vswitch>
```

This only previews. It must add no server, and remove none but `<number>`. Unless it says `No changes`, apply it:

```sh
autark8s hetzner vswitch sync <vswitch> --apply
```

## 4. Write down what identifies it

```sh
ssh root@<address> lsblk -d -e 1,7 -o NAME,SIZE,SERIAL
```

Outside the project, write down `<number>`, `<address>` and every drive's serial number.

## 5. Wipe its drives

1. Check that nothing uses the host:

   ```sh
   grep -rnw '<host>' topology/clusters/
   ssh root@<address> virsh list --all
   ```

   Expected: no line from the first that names `<host>` itself (it also finds names such as `<host>-2`), no VM from the second. Otherwise go back to step 1 or 2.

2. `HostSilent` fires when the host stops and ends within a day. Silence it if it would page someone.

3. Preview the rescue system:

   ```sh
   autark8s hetzner host rescue <host> --reset
   ```

   Expected: server `<number>` at `<address>`.

4. Start it. **The host stops at once.**

   ```sh
   autark8s hetzner host rescue <host> --reset --apply
   ```

   If it refuses for a missing admin key, `autark8s hetzner keys --apply` adds it.

5. After a minute or two, log in. Accept the key only if it matches [the provider's console](../concepts/rescue-system.md#its-host-key).

   ```sh
   ssh -o UserKnownHostsFile=~/.ssh/known_hosts.rescue root@<address>
   ```

6. In the rescue system, list the drives:

   ```sh
   lsblk -d -e 1,7 -o NAME,SIZE,SERIAL
   ```

   **Go on only if the serial numbers are the ones you wrote down, no more and no fewer. Otherwise wipe nothing.**

7. **This erases, and can't be undone.** Take drive names from step 6, not step 4: they can change at a boot.

   ```sh
   lsblk -e 1,7 -o NAME,FSTYPE
   ```

   Erase the keys of each `crypto_LUKS` entry, stop any array, then wipe each drive:

   ```sh
   cryptsetup erase -q /dev/<encrypted>
   vgchange -an
   mdadm --stop --scan
   blkdiscard -f /dev/<drive>
   wipefs -a /dev/<drive>
   ```

   Where `blkdiscard` refuses, as on a hard disk, run `shred -n 1 -v /dev/<drive>` instead. It takes hours.

8. Check:

   ```sh
   lsblk -e 1,7 -o NAME,FSTYPE
   ```

   Expected: no `FSTYPE` on any line. This shows that no volume is left, not that every byte is gone. If data on an SSD was ever unencrypted, ask the provider to erase the drive before you cancel.

## 6. Remove its files

```sh
git rm topology/hosts/<host>.yaml ansible/inventory/host_vars/<host>.sops.yaml
autark8s check
autark8s cluster sync <cluster>
git grep -w <host>
```

- Expected: the checks pass, and the sync, run for each cluster you took it from, says `nothing changed`.
- `git grep` shows what else names it. Remove only what names `<host>` itself, commit and push.

## 7. Cancel it

1. Cancel server `<number>` in Robot. `host list` shows it as `new` by now, so go by the number.
2. Write down the end date before you confirm: the server's record may go at once.
3. Each admin forgets its keys:

   ```sh
   ssh-keygen -R <address>
   ssh-keygen -R <address> -f ~/.ssh/known_hosts.rescue
   ```
