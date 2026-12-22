# What a workstation's distribution changes

What differs between Fedora, AlmaLinux, Debian and Ubuntu for the dev platform's package and its network. Gathered 2026-12-11 to 2026-12-17: Fedora 45; AlmaLinux 10.3 (kernel 6.12, systemd 257, Podman 6.1.4, SELinux enforcing); Debian 13.8 (kernel 6.12, systemd 257.13, Podman 5.4.2, AppArmor 4.1.0); Ubuntu 26.04 (kernel 7.0, systemd 259.9, Podman 5.7.0, AppArmor 5.0.2). All **L**, from the generic cloud images in a QEMU VM with nested KVM.

## Network and kernel

- **The reverse-path filter's default differs.** Fedora sets `default` and `*` to 2 (loose) and leaves `all` at 0; AlmaLinux sets `default` and `*` to 1 (strict, `/usr/lib/sysctl.d/50-redhat.conf`), so a new network namespace, which takes the workstation's IPv4 defaults, dropped a server's reply that came back by another interface; a namespace therefore sets its own filter loose. Ubuntu's procps (`55-network-security.conf`) sets `net.ipv4.conf.all.rp_filter=2`, which wins over each link's strict filter. A new link's filter is also loosened by udev on Fedora a moment after it appears.
- **`/dev/kvm` is open to everyone on Fedora and AlmaLinux;** on Debian and Ubuntu to the group `kvm`.
- **Ubuntu restricts unprivileged user namespaces** (`kernel.apparmor_restrict_unprivileged_userns=1`) but ships profiles that allow them for `podman`, `crun` and `pasta`; a plain `unshare --user` is denied `CAP_SYS_ADMIN` in the new namespace.
- **`nft` and the other tools in `/usr/sbin` are not on a user's `PATH`** on Debian and Ubuntu.
- **Firewalls (Fedora, 2026-12-10/11):** Docker sets the `FORWARD` policy to drop and accepts only its own bridges, with `DOCKER-USER` as the place for exceptions. A firewalld reload drops the runtime binding of interfaces to a zone, and only that. With `br_netfilter` loaded, frames switched on a bridge pass through the firewall too, and Docker's IPv6 forward policy drops them. `modprobe -r br_netfilter` also unloads the `bridge` module and deletes every bridge on the machine, Docker's included; `rmmod br_netfilter` leaves them. Firewalld takes a wildcard: `--add-interface=a8s+` becomes a match on `a8s*`.
- **A single ping right after an unanswered one can fail falsely:** the first leaves a neighbour entry resolving for about 3 seconds.

## Services and logs

- **AlmaLinux's systemd ships no `/var/log/journal`:** the journal is in memory, and only `wheel`, `adm` and `systemd-journal` read a volatile journal, so a user cannot read their own engine's log. Making the folder needs `journalctl --flush`; restarting journald alone was not enough.
- **A user's last logout stops their systemd manager's units unless lingering is on;** with lingering on, a logout no longer restarts the manager, so a group joined afterwards does not reach it until `user@<uid>.service` is restarted. A user's systemd session keeps the groups it started with.
- **`systemctl daemon-reload` waits 3 minutes for a user manager that hangs,** whatever `SYSTEMD_BUS_TIMEOUT` says. `systemd-socket-activate` has no `--now` at systemd 257. A client command can fail while the user manager re-executes (2 of 91 in each upgrade).
- **A systemd unit cannot be given one sysctl path:** `ReadWritePaths=/proc/sys/net/ipv4/ip_forward` beside `ProtectKernelTunables=yes` is refused by SELinux (`mounton` on `sysctl_net_t`) and the unit fails with `226/NAMESPACE`.

## Packaging

- **rpm does not run `sysusers.d` files itself** (`%__systemd_sysusers` is unset): systemd's file trigger makes the group at the end of the transaction, after `%post`, so a socket owned by the group failed to start on install. The RPM's `%post` runs `systemd-sysusers`.
- **`dnf remove` also removes what the package pulled in** (dnf 4's `clean_requirements_on_remove`).
- **debhelper does not start a user unit** at its stable level; it only enables it. `deb-systemd-invoke --user start` and `restart` carry one user's result over to the next (init-system-helpers 1.69), so scripts call `systemctl --user -M` for each user. Debian enables units from the package's scripts, not by a preset: `apt remove` keeps which sockets are on and `apt purge` forgets it.
- **Ubuntu's lintian refuses a changelog that names a Debian release;** its container image has dpkg leave documentation out (`/etc/dpkg/dpkg.cfg.d/excludes`), which `dpkg --verify` reports as missing files; and Canonical's image carries `/usr/bin/pebble` outside dpkg, built with an older Go and `golang.org/x/net` that an image scan fails on.
- **AlmaLinux's cloud image has no firewalld;** a workstation install has it.
