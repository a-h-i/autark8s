# A rescue system

A rescue system is a Linux a hosting provider boots on your server from its network, into memory, leaving the drives alone. You reach it over SSH as root. Providers offer it to repair or reinstall a server whose own system won't start.

## Why autark8s uses one

- **To install a host whose system can't be used:** the server is stuck, or its system is one the install refuses, for example one that forbids [kexec](kexec.md). The install starts from the rescue system as it would from any running Linux.
- **To install a host that may be compromised:** an install from the running system trusts that system, which could keep the passphrase. A rescue system comes from the provider, not from the drives.
- **To repair a host that doesn't boot:** open the encrypted root from the rescue system and fix files on it ([host-boot-and-unlock.md](../troubleshooting/host-boot-and-unlock.md#the-way-back)).

## Booting one

<!-- tabs -->

**At Hetzner**

```sh
autark8s hetzner host rescue <host> --reset
autark8s hetzner host rescue <host> --reset --apply
```

Check the server number and address in the preview. Even in a terminal, only `--apply` changes Robot. A main IPv4 works without a project host. Malformed host records or conflicting host records (including a non-Hetzner host with the same IP) can block selection even by IP. Robot labels cannot select a server.

Without `--reset`, activation schedules Linux rescue for the next boot. Robot must already hold every configured admin SSH key. Preview missing keys with `autark8s hetzner keys` and add them with `--apply`. To cancel pending rescue without checking keys or rebooting, preview with `autark8s hetzner host rescue <host> --off`, then repeat with `--apply`.

A hardware reset stops all workloads. The command requests it only when Robot confirms the number, IPv4, active Linux rescue and exact admin fingerprints. Robot may activate rescue without returning enough evidence for a reset. After any uncertain reply, check Robot before acting again. A refused reset leaves activation in place. A manual reset already in progress (`409 RESET_MANUAL_ACTIVE`) can still reboot the server. Even an accepted reset leaves boot unverified. Check the console before continuing.

After an accepted reset, the command suggests `autark8s hetzner host rescue <ip> --last`. Run it separately with the main IPv4 or project host name. It reads Robot's last rescue activation once without admin keys. It shows the reported OS, boot time and host fingerprints when available. Robot gives no timezone for this timestamp. The record may describe an earlier boot. Verify the running system and host key independently through the console. Do not combine `--last` with `--apply`, `--reset` or `--off`.

**Elsewhere**

The provider's panel or API, with your SSH key for root. Without a rescue system, a Linux booted from the network does the same job.

<!-- /tabs -->

## Leaving rescue at Hetzner

Save your work first. A hardware reset immediately stops all workloads. Preview with the project host name or main IPv4 and check the server number, address and pending boot settings.

```sh
autark8s hetzner host reset <ip|name>
autark8s hetzner host reset <ip|name> --apply
```

Even in a terminal, only `--apply` requests a reset. Each `--apply` run reads the current boot settings fresh (it does not reuse an earlier preview). Both commands refuse pending rescue, Linux, VNC or Windows installation, or boot settings Robot cannot confirm. Inspect Robot before proceeding. The command never cancels a boot setting, uses SSH or unlocks the host.

Clear Robot settings do not establish that the disks can boot. Settings can change after the check. If the reply is lost, check Robot and the console before considering another reset. Verify boot through the console and unlock encrypted disks separately.

## Its host key

A rescue system can have a different SSH key from the installed system. Verify the current fingerprint independently through the provider's console. Hardware discovery uses your SSH client's configured known hosts; with `--hetzner --read-hardware`, it also enforces strict noninteractive host-key checking, so it will not prompt to trust a new rescue key. The [install](../procedures/install-a-host.md#1-a-system-to-start-from) looks specifically in `~/.ssh/known_hosts` under `<ip>` for port 22 or `[<ip>]:<port>` otherwise. With the verified rescue key there, install normally. Setting `install_accept_new_host_key=true` bypasses that lookup and trusts the first key presented for the run.

## Where to go next

- [Installing a host](../procedures/install-a-host.md#1-a-system-to-start-from): installing from a rescue system and verifying its host key.
- [Describing a host](../procedures/describe-a-host.md): discovering hardware over SSH from a rescue system or a running Linux.
- [Host boot and unlock](../troubleshooting/host-boot-and-unlock.md#the-way-back): opening the encrypted root from a rescue system to repair a host.
- [kexec](kexec.md): why the install uses a rescue system when the running kernel forbids kexec.
