# Install guard fixtures

The install playbook's guard (`ansible/roles/install/filter_plugins/install_guard.py`) reads two documents:

- `observed`: `{"commands": {<key>: {"rc": <exit code>, "stdout": <raw output>, "stderr": <raw errors>}}}`, one entry per command below. The play runs the first thirteen on the server with `raw` and the last two on this machine. The guard does all the parsing. Output that fails, is empty, is missing or isn't in its format is a refusal naming the command, never "none". The one silence that is an answer: `processes` with exit code 1 (pgrep found nothing).
- `declared`: the host's inventory variables (`name`, `ansible_host`, `provider_id`, `hardware_drives`, `uplink_mac`, `storage`), `clusters` (the names of the clusters that list it), `has_passphrase`, and `passphrase_errors` (the names of the rules `luks_passphrase` breaks; the value itself never reaches the guard).

`python3 -I install_guard.py observed.json declared.json` prints `{"ok", "errors", "notes", "target", "destroys", "erases"}`. `ok` is true only when every guard ran and held. `--commands declared.json` prints the commands the play runs, `--passphrase-errors <file>` the rules a value breaks, `--marker <log>` the host key post-install printed, and `--keys` the keys below.

## Files

- `render.py <scenario.json>` prints `observed` for a server described compactly: hostname, kernel command line, root mount, the drives by by-id name with what lsblk shows under each, the system drive's wipefs signatures, NICs, PVs, VM processes, Robot's answer and the generated config, plus `rc` and `stderr` maps that override a command's exit code and errors. The tests edit a copy of a scenario with yq, then render it, and may edit the rendered observation too.
- `host-1-rescue.json`: `host-1` in the rescue system with blank drives.
- `host-1-rescue-with-signatures.json`: the same after an earlier unencrypted install: GPT, `/boot`, the volume group `system` on the system drive, and a LUKS partition on the other.
- `host-1-installed.json`: the same server running its installed system.
- `host-1.declared.json`: its inventory variables.
- `invariant.py <observed.json> <declared.json> <result.json>` checks a result's destroy list against the system drive and what lsblk shows under it, computed from the raw outputs alone. Every test result passes through it.

The outputs follow the tools' formats as documented and as printed on a workstation (util-linux 2.41, iproute2), not as captured from a rescue system.

## Observation keys

`<drive>` is `storage.system.drive`.

| Key | Command |
|---|---|
| `hostname` | `hostname` |
| `cmdline` | `cat /proc/cmdline` |
| `root` | `findmnt -n -o SOURCE,FSTYPE /` |
| `installimage` | `export PATH=$PATH:/root/.oldroot/nfs/install; command -v installimage` |
| `python3` | `python3 --version` |
| `images` | `for f in /root/.oldroot/nfs/images/*; do [ -f "$f" ] && printf '%s\n' "$f"; done; true` |
| `lsblk` | `lsblk --json --bytes --paths -o NAME,TYPE,SIZE,FSTYPE,PTTYPE,MOUNTPOINTS` |
| `by-id` | each link in `/dev/disk/by-id/` and `readlink -e` of it |
| `nics` | `find /sys/class/net -mindepth 1 -maxdepth 1 -exec test -e {}/device \; -print` |
| `addr` | `ip -j -d addr show` |
| `wipefs` | `wipefs --json /dev/disk/by-id/<drive>` |
| `pvs` | `pvs --reportformat json -o pv_name,vg_name` |
| `processes` | `pgrep -a '^(qemu|libvirtd|virtqemud|installimage)'` |
| `robot` | `scripts/robot host status <name> --no-ssh`, on this machine |
| `config` | `scripts/robot host installimage <name> --device <the drive's device>`, on this machine |
