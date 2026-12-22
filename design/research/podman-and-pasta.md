# Podman, pasta and network namespaces

What rootless Podman, pasta and a user's network namespace do that the dev platform's network rests on. Gathered 2026-12-12 to 2026-12-18 on Fedora 45 (kernel 7.3, Podman 6.2, pasta 2026-12-04) unless a fact names another system. **L** means tried by hand on a workstation.

## A namespace held by a unit

- **`podman unshare unshare -n sleep infinity`,** as a unit of the user's systemd session, holds a network namespace. Another process of the user enters it with `podman unshare nsenter --net=/proc/<pid>/ns/net`; plain `nsenter` is refused, since Podman's user namespace must be joined first. `nsenter --user --net` of the holder enters without Podman. **L.**
- **`podman unshare` forks,** so the unit's main process is not the holder. A process can name itself the unit's main process with `sd_notify`'s `MAINPID=`. **L.**
- **Inside it, with no root:** a bridge, a tap on it, addresses, forwarding, an nftables table, and `net.ipv4.ip_unprivileged_port_start`. **L.**
- **The kernel says whose a namespace is:** `NS_GET_USERNS` on it, then `NS_GET_OWNER_UID`. `lsns` names the first process it finds, so it is no check. **L.**
- **Root can make a veth pair and move one end into the namespace,** by the holder's process ID or an open descriptor. The workstation then reaches an address inside by a route over the link, also with strict reverse-path filtering on it; the link needs no place on the bridge and no firewalld zone. **L.**
- **udev sets a new link's reverse-path filter loose** on Fedora a moment after the link appears, so a strict one is set after udev is done. **L.**
- **A bridge inside has a carrier while the link is up,** with no server running. **L.**
- **A container joined to the namespace shares all of it** with the others: an address of its own is an address on the bridge. Podman joins only a network namespace made through its own user namespace. A namespace made again is another namespace: everything in the old one must be made again. **L.**
- **When the holder ends under running services,** a unit with `BindsTo=` on the holder's is stopped; one without it runs on and keeps the old namespace and root's link alive, and a link of the same name cannot be made until the last such process ends. **L.**

## pasta, the way out

- **`pasta --userns … --netns … --config-net`,** with no inbound port, gives the namespace a default route with no NAT inside. A download of 100 MB ran at 39 MB/s against 40 MB/s on the workstation. From the workstation itself, one server got 195 MB/s and four got 50 MB/s each, about 1.6 Gbit/s for the namespace. **L.**
- **pasta copies the workstation's address and default route** into the namespace unless it is given others; a subnet that overlaps the workstation's network would break. With only a gateway's address and no route, connections from outside the container time out; with a fixed link-local address they arrive. **L.**
- **pasta passes no ICMP but echo,** so `traceroute` from a server shows nothing past the workstation's router. **L.**
- **Through pasta, a server reaches the workstation's own services** at any address of the workstation's but loopback (its LAN address, Docker's bridge): pasta opens the connection as a process of the user, where firewalld does not stop it. `--map-host-loopback none` closes only the loopback. **L.**
- **Killed and started again by systemd,** pasta brings the default route back in 2 seconds and the servers go on. **L.**
- **pasta's `--dns-forward` and `--dns-host` lead to systemd-resolved's stub.** **L.**
- **A slow round trip garbles a stream in some builds:** AlmaLinux 10's passt 0^20260728 and Ubuntu 26.04's 0.0~git20260120 corrupt a TCP stream when the round trip takes about a second or more (`bad record type` from TLS; fine at 0.9 s, broken at 1.2 s). Fedora's 2026-12-04 works at 1.5 s, and so did trixie's 2025-05-03. Upstream fixed a slot of `tcp_buf` that sent the guest the first segment's payload in place of the last (b6453be, 2026-11-25), likely the cause; not bisected. **L:** `tc netem` delay, 2026-12-17.

## Containers sharing a network

- **A container that joined another's network is lost with it.** Podman refuses to remove the first while the second exists, unless told `--depend`. With `Restart=always` on the second, both are back about 4 seconds after a crash of the first. While systemd keeps trying to start the second, it keeps the first's stopped unit (named in `After=`) and refuses a new unit of that name. A container that joins one on the workstation's network is on the workstation's too, with its resolver. **L:** step-ca beside BIND, 2026-12-15.
- **A program's file capability can stop a container:** step-ca's carries one, so a container that drops `NET_BIND_SERVICE` cannot start it (`Operation not permitted`). **L.**
- **A file moved into a folder a container mounts keeps its SELinux label and is refused;** one written inside the folder is served. **L:** zot, 2026-12-16.
- **A container's environment and command line are shown by Podman,** so a secret goes in a file of mode 0600.

## Another user's sockets

- **BIND sets `SO_REUSEADDR` on its UDP sockets,** so Linux lets any user bind the same address and port, and the newest socket gets the queries: another user ID got a certificate for a name of a namespace this way. Inside a network namespace of the user's own, no other user can bind an address. **L:** 2026-12-15 and 2026-12-16.
- **A namespace's addresses are not the workstation's,** so another user cannot bind one with `IP_FREEBIND` or on every address of the workstation: they received nothing sent to a service. **L:** 2026-12-16.
