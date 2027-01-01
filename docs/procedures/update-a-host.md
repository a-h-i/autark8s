# Updating a host

Updates every package on a host with the `update` playbook. What it and the `reboot` playbook do, step by step: [update](../reference/playbooks/update.md), [reboot](../reference/playbooks/reboot.md).

- **Needs:** the host running, and its host file in `topology/hosts/`.
- **Leaves:** the host on the latest packages, rebooted into them, and Alloy on the version the release you run names.

With LGTM, an alert says when a host is due ([host-updates.md](../troubleshooting/host-updates.md)). Do it when the host's clusters are least used: the reboot stops every VM on the host until it is back and unlocked.

```sh
autark8s host update <host> -- --diff -vvv   # shows which packages would be updated, and to what
autark8s host update <host> --apply          # updates them
autark8s host reboot <host> --apply          # reboots the host, waits for it and unlocks it
```

On a host that starts with BIOS and with UEFI, the update also brings both boot loaders to the new packages, on each system drive. It fails, and names the drive, when it can't write one ([what to do then](../troubleshooting/host-boot-and-unlock.md#autark8s-boot-loadersservice-has-failed)). After a plain `dnf update` the next boot does it.

Reboot after every update: a new kernel, qemu or libvirt only runs after one.

Alloy is the one package an update of every package leaves alone: the platform writes its configuration, so the two move together, with a release. The playbook's second play installs the version the release names, and restarts an Alloy that runs when its version changed. One that is off stays off: only `autark8s host configure` turns Alloy on or off and writes its configuration.
