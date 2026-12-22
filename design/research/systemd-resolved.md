# systemd-resolved and the workstation's names

How a workstation sends one domain to one resolver on one link, which the dev platform needs for a namespace's names. Gathered 2026-12-10 to 2026-12-17 on Fedora 45 and an AlmaLinux 10.3 VM. **L** means tried.

- **Split DNS needs no privileged port.** `resolvectl dns <link> <address>:<port>` with `resolvectl domain <link> ~<suffix>` and `default-route false` sends only those names to a server run as the user, and other names resolve as before; SSH to a host by its name worked. The rule goes with the link. **L.**
- **A link with no carrier loses its DNS scope,** though its server and domains stay set. A bridge that never had a port counts as having a carrier; one whose last port went does not. **L:** 2026-12-15.
- **A missing name is kept 60 seconds** (the zones' negative lifetime), so a name looked up just before its record is added stays unknown that long. **L:** 2026-12-15.
- **AlmaLinux 10 leaves it installed and off** (preset `disable *`); NetworkManager at `dns=default` writes the upstream servers into `/etc/resolv.conf` and glibc asks them, with nothing to send one domain to one server. **L:** 2026-12-17.
  - **NetworkManager's dnsmasq plugin can:** with `dnsmasq` installed, `dns=dnsmasq` in a `conf.d` file and `server=/<suffix>/<address>@<link>` under `/etc/NetworkManager/dnsmasq.d/`, the names resolve through the link and the rest as before. Writing the file and restarting NetworkManager takes root. **L.**
  - **`dns=dnsconfd`** (dnsconfd 1.7.5, BaseOS) is a local unbound cache with a D-Bus API. Not tried.
- **Debian does not install it by default;** it is a package of its own that takes over the workstation's DNS. Ubuntu installs and runs it. **L:** 2026-12-17.
