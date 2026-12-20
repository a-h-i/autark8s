# autark8s-tools

The commands that come with autark8s beside the `autark8s` command. `autark8s init` adds them to the project's `mise.toml`, so they are on the path in the project's folder. Each entry here is the header at the top of the tool's script.

## This machine

### autark8s-ramdisk

```sh
autark8s-ramdisk [SIZE_MIB]
```

macOS only. Makes a RAM disk for decrypted files, which macOS can't keep on
tmpfs (`design/secrets.md`): `diskutil image attach --noMount ram://`,
erased as HFS+ `autark8s-runtime`, mounted at `/Volumes/autark8s-runtime` with mode
0700. No root needed. `SIZE_MIB` is 64 by default. It lasts until
`diskutil eject /Volumes/autark8s-runtime` or a reboot. `autark8s` makes the
same disk itself when it needs one; the tests use this one.
`RAMDISK_VOLUMES` replaces `/Volumes`, for the tests.

## Hosts

### autark8s-robot

```sh
autark8s-robot host list
autark8s-robot host status <name> [--no-ssh]
autark8s-robot host probe <ip> --name <name> [--write]
autark8s-robot host probe <name> [--write --force]
autark8s-robot host verify <name>
autark8s-robot host name [--apply]
autark8s-robot host rescue <ip|name> [--reset [--confirm <name>] | --off]
autark8s-robot keys [--apply]
autark8s-robot vswitch list
autark8s-robot vswitch status <vswitch>
autark8s-robot vswitch pull <vswitch> [--force]
autark8s-robot vswitch sync <vswitch> [--apply]
autark8s-robot vswitch create <vswitch> --vlan <4000-4091>
autark8s-robot vswitch add|remove <vswitch> <host>...
autark8s-robot vswitch delete <vswitch> --confirm <vswitch>
```

Works on Hetzner Robot through its webservice
(https://robot.hetzner.com/doc/webservice/en.html), with the credentials in
`accounts/hetzner-robot.sops.yaml`. A host is named by its file in `topology/hosts/`, a
vSwitch by its Robot name.

- `host list`: every Robot server against the host files, by main IP: known,
  new, or cancelled (not in topology); and each Hetzner host
  file Robot doesn't have: gone. LAST-PAYMENT is Robot's
  `paid_until` date. SYSTEM is what answers SSH there now: rescue,
  installed or unreachable.
- `host status`: one server's state in Robot, found from its host file: its
  status, whether it is cancelled, whether the rescue system
  is armed for its next boot, and what answers SSH there now.
  `--no-ssh` reads Robot only.
- `host probe`: reads a server's hardware over SSH and prints its host
  file: a draft for a new server in the rescue system, or the existing
  file with what the probe owns replaced: `provider_id`, `region`,
  `address` and the `hardware` block. `--write` writes a
  new `topology/hosts/<name>.yaml`, and refuses an existing one
  without `--force`. It is the only `autark8s-robot` command that writes host files.
- `host verify`: reads the host's hardware again and compares it with the
  `hardware` block in its file, memory excepted: exits 1 and shows
  the difference when they differ. It writes nothing.
- `host name`: sets each known server's name in Robot to its host file's
  name. Without `--apply`, it shows the changes and makes none.
- `host rescue`: turns on the rescue system with the admins' keys, for the next
  boot. `--reset` also resets the server; a server with a host
  file needs `--confirm <its name>`. `--off` turns rescue off.
- `keys`: adds the admins' SSH keys in `autark8s.yaml` to Robot's key
  store, and lists keys only Robot has. Without `--apply`, it
  changes nothing.
- `vswitch list`: every vSwitch in Robot: VLAN, whether it is cancelled, subnets,
  and its servers by host file name.
- `vswitch status`: each server on the vSwitch, with Robot's status for it.
- `vswitch pull`: writes `topology/vswitches/<vswitch>.yaml` with what Robot owns:
  `provider_id`, `vlan` and `subnets`. Refuses an existing file
  without `--force`, which replaces those three and keeps the rest.
- `vswitch sync`: pulls into the existing file, then makes the vSwitch's servers
  the hosts of the file's clusters. Without `--apply`, it shows
  the changes and makes none.
- `vswitch create`: a vSwitch with this name and VLAN; refuses a name or VLAN an
  active vSwitch has.
- `vswitch add`, `vswitch remove`: connects or disconnects the hosts in one call; skips hosts
  already on it, or not on it.
- `vswitch delete`: cancels the vSwitch now; needs `--confirm <its name>`.

The credentials are decrypted into memory only, and reach `curl` on stdin.

### autark8s-hetzner-auction-watch

Watch the Hetzner Server Auction for servers that are good value by your own measure.

Its guide: [autark8s-hetzner-auction-watch](autark8s-hetzner-auction-watch.md).
