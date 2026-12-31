Status: approved 2026-12-31

# 1 · Address rules in the CLI: scenarios

Outer interface: `autark8s check`, `vswitch add`, `vswitch address add` and `remove`, `vswitch cluster remove`, `cluster sync` and `hetzner vswitch sync`, as they are. No new command or flag.

## Refused

1. **`check` lists every address fault.** Given a vSwitch whose gateway is outside its subnet, and two clusters that hold one address, when I run `autark8s check`, then it fails, and names the file, the values and both faults.
2. **A reserved address is refused where it is typed.** Given a vSwitch with the subnet `192.0.2.0/28` and the gateway `192.0.2.1`, when I add `192.0.2.0`, `192.0.2.1` or `192.0.2.15` to a cluster, then it is refused as the network, gateway or broadcast address, and the file is unchanged.
3. **An address is given out once.** Given a cluster that holds `192.0.2.8/30`, when I add `192.0.2.9` to another, then it is refused, and names the cluster and the block that hold it.
4. **A new vSwitch's subnet is usable.** When I add a vSwitch whose gateway is outside its subnet, or is its network or broadcast address, or whose mask is not 24 to 30, then it is refused, and no file is written.
5. **`cluster sync` stops before it writes.** Given a vSwitch file with an address fault, in this cluster's blocks or another's, when I sync a cluster on that vSwitch, then it is refused with that fault, and no file changes.
6. **A bad subnet from Robot is not imported.** Given a Robot that returns a subnet that breaks a rule, when I run `hetzner vswitch sync --apply`, then it is refused, and neither the file nor Robot changes.
7. **Machines do not share an address.** Given two hosts with one address, or two VMs of a cluster with one `ip_last_octet`, when I run `autark8s check`, then it fails and names both.

## Allowed

8. **A vSwitch without subnets.** Given a vSwitch with no `subnets`, or an empty list, and clusters without addresses, when I add it, run `check` or sync a cluster on it, then nothing is refused. When I add an address to a cluster on it, then it is refused, and says that the vSwitch has no subnet.
9. **A /30.** When I add a vSwitch with `192.0.2.0/30` and the gateway `192.0.2.1`, and give a cluster `192.0.2.2`, then both succeed, and `autark8s check` and OpenTofu accept the project.
10. **A repair.** Given a cluster that holds the gateway's address, when I run `vswitch address remove` for it, or `vswitch cluster remove`, then it succeeds.

## The messages

Concise and helpful: one line for each fault, with the value, what is wrong with it, and what to do where that isn't plain. No rule numbers, no "invalid or duplicate". A fault names what it is, not a list of what it could be. For example:

```text
192.0.2.1 is the gateway of 192.0.2.0/28: choose another address
192.0.2.9/32 overlaps 192.0.2.8/30, which cluster blue holds
gateway 192.0.9.1 is outside its subnet 192.0.2.0/28
vSwitch public has no subnet, so small can't have a public address on it
```

`check` puts the file before each.

## How it is shown

- **1 to 10** are tests through the commands, with the fake Robot for 6. The OpenTofu tests take the /30.
- **The shared cases:** the module's fixtures for A1 to A8 run through `check` too, and each is refused or accepted alike.
- **Live:** a cluster on the dev platform's vSwitch with a /30 answers a request from outside on its one address. Not tried yet: if the dev platform can't do it, that is a stop, not a skip.

## Not covered

- Loopback, `0.0.0.0` and other special ranges, the limit on MACs (A9), capacity.
