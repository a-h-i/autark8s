# A host is due for updates or a reboot

`HostSecurityUpdatesWaiting`, `HostRebootDue` or `HostUpdatesCheckFailing` fired. Each host looks once a day, and a while after it starts, and reports what it finds. The look installs nothing and restarts nothing.

## What to do

| Alert                        | It means                                                                                                 | Do                                                                            |
| ---------------------------- | -------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| `HostSecurityUpdatesWaiting` | Security updates have waited for 7 days. The alert says for how many packages.                           | [Update the host](../procedures/update-a-host.md)                             |
| `HostRebootDue`              | For a day, a process has run replaced code, or the kernel, firmware or microcode is newer than the boot. | [Reboot the host](../procedures/update-a-host.md), when it suits the clusters |
| `HostUpdatesCheckFailing`    | The look has not succeeded for two days, so the other two alerts can't be trusted to be quiet.           | Find out why, below                                                           |

A reboot stops every VM on the host until it is back and unlocked. `autark8s host update` looks again when it ends, and the next look after a reboot is within about an hour, so an alert clears by itself.

## What the host found

Run as root on the host:

```sh
cat /var/lib/autark8s-host-updates/host-updates.prom
journalctl -u autark8s-host-updates --since -3d
systemctl list-timers autark8s-host-updates.timer
```

- Healthy: `autark8s_host_updates_check_success_timestamp_seconds` is a Unix timestamp from the last day (`date -d @<value>`; `0` means no look has ever succeeded), and the journal has no `<look> failed:` line above its trailing values line. A failed look exits 0 and prints a values line omitting any `0` metric, keeping the previous `success_timestamp_seconds` (or `0`).
- To look now (not read only: refreshes `dnf` metadata and rewrites `host-updates.prom`; installs nothing): `systemctl start autark8s-host-updates.service`.
- The look lists what waits with `dnf --quiet --refresh --setopt=*.skip_if_unavailable=False --disablerepo=autark8s,grafana updateinfo list --security --available` and leaves out packages already installed (`rpm -qa --qf '%{NEVRA}\n'`). For a reboot, it runs `dnf --quiet --disablerepo=* needs-restarting -r` and checks `/proc/<pid>/maps` for deleted executable files under `/usr/`.

## Why the look fails

The journal names the look that failed and what `dnf` said.

- **A package mirror can't be reached.** Every enabled repository has to answer, one of your own too (even one with `skip_if_unavailable=True`), except `autark8s` and `grafana`, which the look leaves out. Check the name and the address with `curl -I` from the host.
- **A repository is broken,** such as one you added whose address moved. `dnf repolist` and `dnf makecache` show it.
- **A repository's key was never accepted:** `Signing key not found`, for one you added with `repo_gpgcheck`. Run `dnf makecache` on the host: it shows the key's fingerprint and asks. Answer yes once you have compared it with the one the repository's owner publishes. `dnf clean all` forgets the keys, so it asks again after that.
- **`No such command: needs-restarting`:** the package `python3-dnf-plugins-core` is missing. `autark8s host configure` installs it.
