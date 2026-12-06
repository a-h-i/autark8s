# Network role fixtures

The network role's filters (`ansible/ansible_collections/autark8s/host/plugins/filter/network.py`) read `network_probe`, the raw outputs of the probe (`tasks/probe.yml`):

| Key           | Command                                                                                                                         |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `devices`     | `nmcli -t -f GENERAL.DEVICE,GENERAL.TYPE,GENERAL.CON-UUID device show`                                                          |
| `connections` | `nmcli -t -f NAME,UUID,TYPE,DEVICE,FILENAME connection show`                                                                    |
| `checkpoints` | `busctl get-property org.freedesktop.NetworkManager /org/freedesktop/NetworkManager org.freedesktop.NetworkManager Checkpoints` |
| `links`       | `ip -j -d addr show`                                                                                                            |
| `routes`      | `ip -j -4 route show default`                                                                                                   |
| `physical`    | `find -L /sys/class/net -mindepth 2 -maxdepth 2 -name device -printf '%h\n'`                                                    |
| `files`       | the role's `autark8s-*.nmconnection` files in `network_connections_dir`                                                         |

## Files

- `render.py <scenario.json> <connections dir>` prints `network_probe` for a host described compactly: its devices (kind, MACs, MTU, master, lower device, VLAN id, STP, IPv4 addresses, physical or not, the active profile), its profiles (one may name a device of its own, which the links need not list), its checkpoints, the default route's device and the role's files on disk. `@DIR@` in a path stands for the connections dir. The tests edit a copy of a scenario with yq, then render it.
- `host-first-run.json`: a host before the role's first run: the uplink and the install's profile.
- `host-second-run.json`: the same after it: `br-vlan4000` with no address and its own MAC, and `vlan4000` on the uplink, sharing the uplink's MAC.
- `host.vars.json`: the host's inventory variables the role reads (`clusters`, `uplink_mac`, `ansible_host`).

The outputs follow the tools' formats as observed with NetworkManager 1.56.1 and iproute2 on a workstation, not as captured from a host. iproute2 prints `permaddr` only when it differs from `address`.
