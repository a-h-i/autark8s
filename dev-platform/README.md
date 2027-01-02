# The dev platform

Runs an autark8s project on a Linux workstation, the only platform it supports, with local VMs as its hosts. It is one Go module, apart from the `autark8s` CLI in `cli/`, which does not import it.

**It is for local development, by users you trust.** Do not install it on a machine you share with people you do not trust: a member of its group can make OpenSSL-based programs of every user, root included, accept a false certificate for a public site ([The CA](#the-ca), under "What the limits do not hold").

Three parts exist:

- **The network daemon, `autark8s-dev-netd`,** the one part that runs as root: it makes the link between the workstation and a namespace, and makes each user's root CA, which it puts in the workstation's system trust store and keeps no key of.
- **The engine, `autark8s-dev-engined`,** run as the user: it keeps the record of the user's namespaces, servers, vSwitches, services and CA, makes each namespace's network with no root, asks the network daemon for its link and for the user's root, and has systemd run each server's VM and each service's container.
- **The CLI, `autark8s-dev`,** which operates the engine.

## Install it

For amd64, from the packages' repository. On Fedora:

```sh
sudo dnf config-manager addrepo --from-repofile=https://rpm.autark8s.org/fedora/autark8s.repo
sudo dnf install autark8s-dev
sudo gpasswd -a "$USER" autark8s-dev
```

[The host design](../design/hosts.md) names the fingerprint to check when `dnf` asks to import the packages' key.

On AlmaLinux 10, which needs no repository but its own and autark8s's, and has systemd-resolved off:

```sh
sudo dnf config-manager --add-repo https://rpm.autark8s.org/almalinux/autark8s.repo
sudo dnf install autark8s-dev
sudo gpasswd -a "$USER" autark8s-dev
sudo systemctl enable --now systemd-resolved
sudo ln -sf ../run/systemd/resolve/stub-resolv.conf /etc/resolv.conf
sudo systemctl restart NetworkManager
```

The last three have systemd-resolved answer the workstation's DNS, which the dev platform needs: without it, `namespace create` fails, naming systemd-resolved.

AlmaLinux keeps the journal in memory, where only the groups `wheel`, `adm` and `systemd-journal` read it. To read your engine's and your servers' logs as yourself, below, keep it on disk:

```sh
sudo mkdir -p /var/log/journal
sudo systemd-tmpfiles --create --prefix /var/log/journal
sudo journalctl --flush
```

On Debian 13, trixie, and Ubuntu 26.04, resolute:

```sh
sudo apt install curl gpg
curl -fsSL https://deb.autark8s.org/autark8s.asc | sudo tee /etc/apt/keyrings/autark8s.asc >/dev/null
gpg --show-keys /etc/apt/keyrings/autark8s.asc
```

Check the fingerprint it prints against the one [the host design](../design/hosts.md) names: nothing asks you again. Then:

```sh
. /etc/os-release # debian and trixie, or ubuntu and resolute
echo "deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/$ID $VERSION_CODENAME main" | sudo tee /etc/apt/sources.list.d/autark8s.list
sudo apt update
sudo apt install autark8s-dev
sudo gpasswd -a "$USER" autark8s-dev
sudo gpasswd -a "$USER" kvm
```

Then log out of every session, or reboot: the engine has the groups your systemd user session started with. At your next login, check that you have the group, and let your servers run on after you log out:

```sh
id -nG                          # names autark8s-dev
loginctl enable-linger "$USER"  # optional: see below
autark8s-dev namespace ls
```

- **Your servers stop at your last logout,** as at a power cut, unless lingering is on for you. The dev platform does not turn it on. In a remote session, `server create` and `server start` say so while it is off.
- **Join the group before you turn lingering on.** With lingering on, a logout no longer restarts your systemd user session, so a group you join afterwards does not reach the engine, though `id` names it. A reboot brings it, or this, which stops everything your systemd user session runs, servers included:

  ```sh
  sudo systemctl restart "user@$(id -u).service"
  ```

- **The package turns on two sockets:** the network daemon's, and the engine's for every user. A user's first command starts their engine.
- **The group `autark8s-dev` is the package's, its members are yours.** A member can make links to network namespaces of their own, have a root CA of their own trusted by the workstation, and remove both. Add only people you trust: that root can be used against every user of the workstation ([The CA](#the-ca)). Without the group, a request that needs the network daemon answers that you may not open its socket.
- **Servers need KVM open to you** (`/dev/kvm`): on Fedora and AlmaLinux it is, and on Debian and Ubuntu it is open to the group `kvm`.
- **AlmaLinux's QEMU has no NVMe drives,** so a server there is ordered with `ssd` and `hdd` drives (under [Servers](#servers)).
- **On Debian the package brings systemd-resolved,** which then answers the workstation's DNS. Installing it removes `resolvconf`, if you have that. Ubuntu has it already.
- **AlmaLinux 10's pasta garbles what comes back on a connection whose round trip takes a second or more:** with a second added to each round trip of a namespace's way out, HTTPS replies came back garbled and TLS failed. At 0.9 seconds they did not, and Fedora's newer pasta did not either. `registry-live` slows its way out by 1.5 seconds, and fails three checks there.
- **On Ubuntu 26.04, a connection out of a namespace breaks when its round trip takes over about a second:** its pasta, 0.0~git20260120, corrupts the stream, and TLS reports `bad record type`. Fedora's pasta of 2026-12-04 does not. A connection that fast or faster works. `registry-live` slows its way out that much, and fails three checks there.

`journalctl --user -u autark8s-dev-engined.service` shows each request to your engine and how it ended, and `journalctl -u autark8s-dev-netd.service` each one to the network daemon, and who sent it.

**When the network daemon's socket refuses every connection,** the daemon failed to start five times in a row, and systemd stopped the socket: `systemctl status autark8s-dev-netd.socket` says `failed`. Read why in the journal, fix it, then start the socket again:

```sh
journalctl -u autark8s-dev-netd.service -n 20
sudo systemctl restart autark8s-dev-netd.socket
```

## A new version

`sudo dnf upgrade`, or `sudo apt upgrade`, brings it, and nothing needs doing after it. It turns DNS over TLS and DNSSEC off on every namespace's link, naming any it could not set, and restarts the network daemon and each user's engine, if they run; the next request starts the new one.

- **What runs goes on:** namespaces, their networks, servers and services are units of their own, and are not restarted. A server or a service has what a new version changed in it from its next start.
- **A request under way is finished first,** for up to 90 seconds; one that takes longer is cut off, and can be repeated.
- **A command can fail in the half second in which systemd restarts itself,** with `systemctl --user show: exit status 1`. Run it again.

## Remove it

Remove each namespace first, with `autark8s-dev namespace rm <name>`, which removes its services, servers and vSwitches, then the CA. Every user of the workstation does so for theirs:

```sh
autark8s-dev ca rm
sudo dnf remove autark8s-dev # on Debian and Ubuntu: sudo apt purge autark8s-dev
```

- **The package takes every user's root CA out of the system trust store,** and leaves nothing of the network daemon.
- **A root you added to a browser on Debian or Ubuntu stays there,** and trusted, until you [take it out](../docs/runbooks/try-on-your-own-machine.md#on-debian-and-ubuntu-have-your-browser-trust-your-sites). Do so after `ca rm`, after removing the package, and when `ca show` made a new root, before you add that one.
- **What is yours stays:** your record, the group and its members, and a namespace you did not remove, which runs until your systemd session ends. Installed again, the dev platform finds them as they were, but for your CA: its root left the store, so `autark8s-dev ca show` makes a new one. Save the new root wherever you saved the old one, then run `autark8s-dev namespace up <name>` for each namespace, which has its services take certificates from the new CA.
- **On Debian and Ubuntu, `apt remove` does the same and keeps whether each socket is on,** so one you disabled stays off when the package is installed again. `apt purge` forgets it.

To remove your record and the services' images too:

```sh
rm -r ~/.local/state/autark8s-dev
podman image rm docker.io/internetsystemsconsortium/bind9@sha256:978201d91548ec63c3b1c1befd5e6a3c9fa127f79f9058fd82d8e3493fe90ce1
```

Where a namespace had an ACME service, also remove its image:

```sh
podman image rm docker.io/smallstep/step-ca@sha256:a2b17872915c193259b75a5474c398326f41bd199f0842093e52cf4182bc8270
```

Where a namespace had an S3 service, also remove its image:

```sh
podman image rm docker.io/rustfs/rustfs@sha256:69bd3c4d8d79b74723bfd68c9fbd9085155d4d4b44a5a136d87502f3075cc68c
```

Where a namespace had an OIDC service, also remove its image:

```sh
podman image rm ghcr.io/navikt/mock-oauth2-server@sha256:67da92438a93d4a79d5b7104c3bca6c150a12c21d8f5de154269bec741a2d531
```

Where a namespace had a registry, also remove its image:

```sh
podman image rm ghcr.io/project-zot/zot@sha256:d8e106547699efc16c0267d7ff29efd7b17d93ecfc8c3b4d76437c2a690d9030
```

**A network no namespace names,** such as after the record was deleted while a namespace existed, stays until its unit is stopped or your systemd session ends. Stopping it takes the link, the servers and the services in it along:

```sh
systemctl --user list-units 'autark8s-dev-net-*'
systemctl --user stop autark8s-dev-net-<namespace>.service
```

## Run its tests

```sh
cd dev-platform
go test ./...
go vet ./...
```

`mise run unit:dev-platform` and `mise run lint:go` run the same, with the pre-push hook and CI.

## Layout

```text
dev-platform/
├── server.schema.json           the JSON Schema of a server's description, which the package installs
├── protocol/                    the wire types every component shares, and the socket transport both clients hold: JSON over HTTP on a Unix domain socket
├── cmd/autark8s-dev-netd/       the network daemon's command: takes the socket from systemd, serves, exits when idle
├── cmd/autark8s-dev-engined/    the engine's command: takes the socket from systemd, opens the record, serves, exits when idle
├── cmd/autark8s-dev/            the CLI: a thin client of the engine's protocol
├── internal/serve/              the activated socket, the idle exit, the routes as JSON with a timeout each, the error envelope
├── internal/qemu/               the QEMU program and its drive types, shared by the command and engine
├── internal/rootca/             the one rule for a user's CAs: the network daemon makes a root and the engine's intermediate with it, the engine checks them and makes each ACME service's CA with it
├── internal/iproute/            `ip` and `bridge`, run on the workstation by the network daemon and inside a namespace by the engine
├── internal/hold/               the process that makes a namespace's network namespace and keeps it, with its rules
├── internal/netd/               what the network daemon does
│   ├── server.go                the five requests as HTTP, the caller's user and the descriptor from the socket
│   ├── manager.go               each request, held to its limit
│   ├── netns.go                 what a descriptor is of, and whose network namespace it is
│   ├── limits.go                the limits: gateways, routes, the resolver, a namespace's name
│   ├── system.go                the workstation, as an interface
│   ├── linux.go                 the workstation through its own tools
│   └── trust.go                 the caller's root, made for the engine's key, in the system trust store: `ca-trust` or `ca-certificates`
├── internal/engine/             what the engine does
│   ├── server.go                the engine's requests as HTTP
│   ├── engine.go                each request: the record first, then the network daemon
│   ├── store.go                 the record in SQLite, and its schema's migrations
│   ├── inside.go                a namespace's network: its holder, its way to the internet, its bridge, taps and vSwitches
│   ├── containers.go            the services' containers, in their namespace's network
│   ├── description.go           a server's description: its rules, and the CPU models it can name
│   ├── servers.go               each server request: the record, the server's files, its uplink, its VM
│   ├── vswitches.go             each vSwitch request, and attaching and detaching servers
│   ├── kind.go                  the service interface and dispatch for every kind, and how the engine starts the ones that describe themselves
│   ├── git.go                   the Git service: Soft Serve's container, its keys, and its sync with the record over SSH
│   ├── acme.go                  the ACME service: step-ca's container, its CA and configuration, and the certificates the engine gets from it
│   ├── acmeclient.go            the engine's ACME client, which proves a name with DNS-01
│   ├── httpsclient.go           the one HTTPS client for a namespace's services: fixed address, trusted root, no proxy or redirect
│   ├── rfc2136.go               the signed DNS updates: a challenge's record, and the names of the services
│   ├── records.go               signed zone transfers and changes to individual IPv4 addresses
│   ├── s3.go                    the S3 service: RustFS's container, its names, key pair and certificate, and the bucket requests
│   ├── s3client.go              the engine's S3 client, for the few requests the bucket requests need
│   ├── registry.go              the registry: zot's container, its configuration, credential and certificate, and the mirrors
│   ├── oidc.go                  the OIDC service: mock-oauth2-server's container, its name, signing key, keystore and configuration, and the user requests
│   ├── oidcclient.go            the engine's check that an OIDC service answers and signs with its key
│   ├── ca.go                    the user's CA: the engine's own key, and the intermediate and root the network daemon made for it
│   ├── machine.go               the VMs as transient user units of systemd inside their namespace's network, QMP, qemu-img, OVMF and QEMU's arguments
│   ├── seed.go                  the seed drive cloud-init reads: an ISO 9660 file system the engine writes itself
│   ├── kernel.go                the workstation's links, read without root
│   └── netdaemon.go             the network daemon's failures, as what to do next
├── systemd/                     the network daemon's system units, and the engine's user units
└── tests/
    ├── lib/                     what the live proofs share: the installed dev platform, a namespace's network read and entered, the lock, the servers' image and description
    ├── with-lock                runs a command, such as an install and a proof, under the live proofs' lock
    ├── net-live/                the network daemon's proof on a real workstation
    ├── engine-live/             the engine's and the CLI's proof on a real workstation
    ├── acme-live/               the ACME service's proof on a real workstation
    ├── s3-live/                 the S3 service's proof on a real workstation
    ├── registry-live/           the registry's proof on a real workstation
    ├── oidc-live/               the OIDC service's proof on a real workstation
    └── ca-live/                 the CA's proof on a real workstation, and in Fedora, Debian and Ubuntu containers
```

## The network daemon

`autark8s-dev-netd` is the only part of the dev platform that runs as root. For a namespace's network it makes one thing: a link, a pair of virtual interfaces with one end on the workstation and the other in a network namespace the user made. Everything else of the network is inside, made by the engine as the user. It also makes each user's root CA and puts it in the workstation's system trust store.

- **systemd owns its socket,** `/run/autark8s-dev/net.sock`, open to the group `autark8s-dev`. A request starts the daemon; it exits 5 seconds after its last connection closes.
- **It takes five requests and nothing else.** A request names addresses, a namespace's name and one public key, and brings the descriptor of a network namespace. It never names an interface, a file, a process, a command or an argument.
- **It keeps no state of its own.** What exists is what the kernel and the trust store hold, so nothing is lost when the daemon exits and nothing goes stale.
- **Every request can be repeated.** A repeated request finds what the first one made, and puts back what is missing.
- **A request runs to its end, or to its 1 minute timeout, whether or not the caller stays.**
- **A link belongs to the user who asked for it,** and leads only into a network namespace of theirs. No request reaches another user's link, for root either.

### The requests

| Request                   | Method and path                                                           | Body                                                               | Limit                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| ------------------------- | ------------------------------------------------------------------------- | ------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Make a namespace's link   | `PUT /v1/links/{namespace}`, with the descriptor of its network namespace | `{"gateways":["198.51.100.1/24"],"resolver":"198.51.100.1:10053"}` | `namespace` is one label: 1 to 63 lower-case letters, digits and hyphens. The network namespace belongs to the caller. 1 to 256 gateways, each in a private or documentation range, apart from each other and from every other route of the workstation. The resolver's address is one of the gateways. 100 links on a workstation. Answers `{"namespace":"dev","name":"a8s0","workstation":"198.18.0.1/30","inside":"198.18.0.2/30","suffix":"dev.u1000.autark8s.internal"}` |
| Remove a namespace's link | `DELETE /v1/links/{namespace}`                                            | none                                                               | Only the caller's own                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| Make the caller's root    | `PUT /v1/trusted-root`                                                    | `{"public_key":"<DER, base64>"}`                                   | An ECDSA P-256 public key, the engine's (the rule, below). The daemon makes a new root for the caller, in place of the caller's last one, signs an intermediate for the key, and puts the root in the store. Answers `{"uid":1000,"sha256":"…","root":"<DER>","intermediate":"<DER>"}`                                                                                                                                                                                        |
| Read the caller's root    | `GET /v1/trusted-root`                                                    | none                                                               | Answers `{"uid":1000,"sha256":"…"}`, or `not_found` when the store holds no root of the caller                                                                                                                                                                                                                                                                                                                                                                                |
| Untrust the caller's root | `DELETE /v1/trusted-root`                                                 | none                                                               | Only the caller's root                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

- **The caller is who the kernel says is at the other end of the socket.** A request cannot name a user.
- **The network namespace comes as an open descriptor,** sent over the socket with the request (`SCM_RIGHTS`). The daemon asks the kernel whose it is: the user who made the user namespace it belongs to (`NS_GET_USERNS`, then `NS_GET_OWNER_UID`). Any other descriptor is refused: a file, another kind of namespace, the workstation's own network, root's, another user's. A process ID is never used, so none can be reused for another process between the check and the link.
- **The other end is made in that network namespace,** by the same descriptor. It never exists on the workstation.
- **Names and addresses are the daemon's.** The link is the lowest free of `a8s0` to `a8s99` on the workstation and `workstation` inside, and takes the lowest free /30 of `198.18.0.0/15`, the range for tests of network devices: the first address on the workstation, the second for the other end, which the engine sets.
- **A route that covers everything is not an overlap:** a default route, or the `0.0.0.0/1` and `128.0.0.0/1` a VPN replaces it with. An address the workstation holds is one, with or without a subnet route.
- **A caller has 15 seconds to send a request,** and 32 connections are served at once; one more is closed.
- **A repeated request sets the link's gateways and resolver** to the ones it names: it adds the missing routes and removes the others. A request that names another network namespace makes the link anew there, in place of the one before.
- **The link goes with the network namespace.** When its last process ends, the kernel deletes the link, its routes and its names with it.
- **The private ranges** are `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`. **The documentation ranges** are `192.0.2.0/24`, `198.51.100.0/24` and `203.0.113.0/24`. IPv4 only. **A gateway's prefix** is `/20` to `/30`.
- **The types and a client** are in the package `protocol`.

#### The rule for a root and its intermediate

The member sends a public key and nothing else. The daemon makes the root itself, with the rule in `internal/rootca`, which the engine also checks what it receives with. Every user of the workstation trusts what the root signs, so the rule limits the root and the intermediate to the names of the caller's own namespaces, and leaves no key of the root:

- **The key is one ECDSA P-256 public key,** as a DER SubjectPublicKeyInfo and nothing after it. Bytes that are not one key, PEM, or a trailing byte is `invalid`; an RSA, Ed25519 or other curve's key is `refused`. Nothing else is taken from the member, so no certificate a member wrote is ever judged or trusted.
- **The root's key never leaves the daemon's memory.** The daemon makes it for the request, signs the root and the one intermediate with it, and drops it before it answers: it is a local of `rootca.Issue`, which answers only the two certificates, and the daemon encodes and writes no key. The store then holds a root that nothing more can be signed under, but by the intermediate's key, which only the engine holds.
- **Both are CAs for server authentication only,** with an ECDSA P-256 key: their extended key usage is that one purpose. Go, GnuTLS and NSS then refuse a certificate under them for a client, email or code signing, and OpenSSL for a client or email; Fedora's store keeps the root out of its email and code-signing bundles.
- **Both carry one name constraint, critical:** DNS names that are `u<uid>.autark8s.internal` or under it, with the caller's UID, email addresses and URIs only at hosts under it, and no address: every IPv4 and IPv6 address is excluded, since a verifier may read a limit without a family's range as leaving that family open. Nothing else. So a DNS name of another user's is refused under a user's root; a wildcard common name is not held to the limit by every client ([The CA](#the-ca)). A subject cannot be limited: Go refuses every certificate under a CA that limits directory names. Java enforces the limit on the intermediate, though not on the root.
- **Path lengths:** the root's lets the intermediate and one CA below it sign; the intermediate's, one CA below it (a namespace's ACME service's), and no deeper. That one can sign no CA.
- **Both are valid for 10 years** from their making, in the same window. Nothing rotates them: `ca rm` and `ca show` make a new pair. What is signed below them is short-lived: an ACME service's CA lasts a year, and its certificates 30 days.
- **The subjects name the caller:** `O=autark8s-dev, CN=autark8s-dev root CA of uid <uid>`, and `CN=autark8s-dev CA of uid <uid>` for the intermediate.
- **Whose a root is** is in its file's name, `autark8s-dev-uid-<uid>`; the caller is the one the kernel names at the socket. No request names a user or a file, so a user can neither replace nor remove another's root.
- **One request on a user's root at a time:** a second, while one makes or removes it, is refused as `conflict`, and can be sent again.

### The answers

A request that succeeds answers 200 with what it made, or 204 with nothing. Any other answer carries `{"error":{"code":"…","message":"…"}}`:

| Code          | HTTP | Means                                                                                                                                                                                                                 |
| ------------- | ---- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `invalid`     | 400  | The request is malformed                                                                                                                                                                                              |
| `refused`     | 403  | The request is outside a limit: a public range, a gateway wider than `/20`, a resolver that is not one of the gateways, a descriptor that is not of a network namespace of the caller's, a key the rule does not take |
| `not_found`   | 404  | The store holds no root of the caller, or the request is none of the five                                                                                                                                             |
| `conflict`    | 409  | The workstation's state forbids it: an overlapping route, no free link or address, a request on the caller's root under way                                                                                           |
| `unsupported` | 501  | systemd-resolved does not answer, or the system trust store is neither `ca-trust` nor `ca-certificates`, or both are there                                                                                            |
| `internal`    | 500  | A step on the workstation failed; the message names the tool and what it printed                                                                                                                                      |

### What it changes on the workstation

| For                 | It makes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A namespace's link  | The interface `a8s<n>` with its address, and a route to each gateway's subnet through it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| A namespace's names | The resolver and the namespace's suffix on that interface, in systemd-resolved, with DNS over TLS and DNSSEC off there: the resolver speaks neither. Names under the suffix go to the resolver. With `ResolveUnicastSingleLabel=yes` in systemd-resolved, it also asks the resolver, without TLS, for names of one label, such as `printer`, and the resolver passes what it does not know on to systemd-resolved                                                                                                                                                                            |
| A trusted root      | The anchor `autark8s-dev-uid-<uid>`, in PEM, readable by every user: in `ca-trust` `/etc/pki/ca-trust/source/anchors/autark8s-dev-uid-<uid>.pem`, then `update-ca-trust extract`; in `ca-certificates` `/usr/local/share/ca-certificates/autark8s-dev-uid-<uid>.crt`, then `update-ca-certificates --fresh`. A request to make a root writes the new root in place of the caller's last one and rebuilds the bundle; a removal rebuilds it when the anchor was there or the bundle still holds the user's root, so a removal cut off is finished by its repeat. Each checks the bundle after |

- **What marks a link as the daemon's** is its alias, which `ip link show` prints: `autark8s-dev link uid=1000 namespace=dev netns=4026533210`, with the owner and the network namespace it leads into. Only root can set an alias. The daemon touches no interface without one, but for a veth with one of its own names and no alias: a daemon that ended between making a link and marking it left that, and the next request deletes it.
- **The daemon changes no forwarding and no firewall.** It turns forwarding neither on nor off, so a link follows the workstation's own setting, and it adds no NAT and no rule. Where the workstation forwards, as Docker and libvirt have it do:
  - **A container on a bridge of Docker's, or a libvirt guest,** reaches a namespace and gets answers, through the NAT its bridge has by default, unless the workstation's firewall stops it.
  - **Another computer on the workstation's network, or a guest without NAT,** can send packets to a namespace when it routes them to the workstation, and gets no answer: the namespace answers by its own way to the internet, not by the link.
- **The link's own settings:** the daemon sets strict reverse-path filtering (`rp_filter=1`), which drops what comes from an address that is not routed there, and turns off redirects and IPv6. It checks each setting after it. Applying the workstation's sysctl files again, as some package updates do, can make the filter loose until the next request for that link, such as `autark8s-dev namespace up <name>`.
- **The workstation's filter for every interface stays as you set it** (`net.ipv4.conf.all.rp_filter`). The kernel applies the higher number of the two, where `2` is loose. Where it is loose (`2`), as Ubuntu ships it, the link's strict filter has no effect: a member of the group can send the workstation packets from a namespace with a source address that is not the namespace's, as long as it is routed somewhere. Where it is off (`0`) or strict (`1`), as on Fedora, AlmaLinux and Debian, the link drops them.
- **It talks to the workstation through its own tools,** each with a fixed list of arguments and no shell: `ip`, `udevadm`, `resolvectl`, `update-ca-trust` and `update-ca-certificates`. They are found in `/usr/sbin`, `/usr/bin`, `/sbin` and `/bin` only.
- **It tells the trust store by its tool and folder,** not by the distribution: `ca-trust`, as Fedora and AlmaLinux have it, when `update-ca-trust` and `/etc/pki/ca-trust/source/anchors` exist; `ca-certificates`, as Debian and Ubuntu have it, when `update-ca-certificates` and `/usr/local/share/ca-certificates` do. With neither, or both, a root request is refused as `unsupported`, and nothing is changed.
- **It writes no file but the system trust store's and its links' settings.** Its unit lets it write only `/proc/sys/net/ipv4/conf`, `/proc/sys/net/ipv6/conf` and the trust store's folders: `/etc/pki/ca-trust` and `/etc/pki/tls/certs`, or `/usr/local/share/ca-certificates` and `/etc/ssl/certs`.
- **Any member of the group can have the workstation trust a root,** for every user of it: one the daemon makes, with no key left, whose one intermediate is for server authentication under the member's own names, `u<uid>.autark8s.internal`. The limit does not hold for every certificate: one the member signs can pass as a public site to OpenSSL-based programs ([The CA](#the-ca), under "What the limits do not hold").
- **Any member of the group can route a private or documentation range,** for every user of the workstation, when no route covers it yet. A range is held by its route, so while what holds the namespace's network is down, another member can take it.
- **A member of the group routes only names of their own,** for every user of the workstation, to a resolver in a network namespace of their own. A request names no domain, so a member can ask for no name of another user's, of a company's network or of the internet.
- **Left, because the group is one trust domain:** the daemon runs unconfined under SELinux (`unconfined_service_t`); a member can appear to it as any of their subordinate user IDs from Podman's user namespace, and so get links and roots under those IDs' suffixes; the cap of 32 connections is one for all users, and a caller that leaves holds its slot until its request ends, up to a minute; each trust request runs the store's tool, about 2 seconds, one request at a time, so a member can slow another's; and a route for a range a link already has, with a higher metric, is not seen by the kernel as the same route, so one that appears between the daemon's check and its own route stays beside it and loses to it.

## The engine

`autark8s-dev-engined` is a local provider of namespaces, servers, vSwitches and services, driven by `autark8s-dev` as Docker is driven by `docker`. It knows nothing of autark8s projects. Its services are DNS, Git, ACME, S3, an OCI registry and OIDC, and it holds the user's CA: its own key, and the intermediate and root the network daemon made for it.

- **It runs as the user,** never as root, as a unit of the user's systemd session.
- **systemd owns its socket,** `$XDG_RUNTIME_DIR/autark8s-dev/engine.sock`, open to the user alone (mode 0600). A request starts the engine; it exits 30 seconds after its last connection closes.
- **Its record is SQLite,** in `$XDG_STATE_HOME/autark8s-dev/engine.db`, by default `~/.local/state/autark8s-dev/engine.db`. The record carries its schema's version, and the engine refuses a record of a newer version. It also refuses one an earlier build of the dev platform made, and says to remove the record's folder. A request that reads a service of a kind only a newer engine knows fails, and says to run a newer engine. The folder is the user's alone (mode 0700), and one engine at a time holds the record: another one started on it exits, saying so.
- **A namespace is a network namespace of the user's,** with its bridges, its servers' taps, its vSwitches and its services in it ("A namespace's network", below). On the workstation there is one link to it, and no bridge, tap, VLAN interface or port of it.
- **Changes run one at a time,** each to its end or its timeout, whether or not the caller stays, so a stop whose caller gave up still happens when its turn comes, up to 10 minutes later. The timeout is 75 seconds; 10 minutes for a server's stop and for a request that may pull a service's image; and 30 minutes for one that may copy a server's image. A server's 10-minute timeout covers both the wait for other requests and the stop itself: the guest keeps its full 30 seconds while the wait stays under 9 minutes 30 seconds, a longer wait cuts that grace period short, and a wait that hits 10 minutes fails the stop without stopping the VM. Each is safe to repeat.

### Namespaces

- **A name** is 1 to 32 lower-case letters, digits and hyphens. It starts with a letter, and does not end with a hyphen.
- **Every name of a namespace is under its suffix,** `<namespace>.u<uid>.autark8s.internal`, such as `dev.u1000.autark8s.internal`: `namespace ls` shows it. The UID keeps two users' names apart, and the namespace's name two namespaces'. A project in a namespace takes its domain from it.
- **Gateways** are given as the network daemon takes them, such as `198.51.100.1/24`: 1 to 16, IPv4, each `/20` or longer, apart from each other. The network daemon also holds each to a private or documentation range that overlaps no route of the workstation's. A namespace and its vSwitches have 256 gateways at most.
- **A namespace that will hold a cluster takes a documentation range.** A host's firewall lets a cluster's nodes out only to addresses outside the private ranges, so in a private range the nodes cannot reach the namespace's services on its gateway, its DNS service among them. A private range is fine for a namespace of hosts alone.
- **When the engine receives no gateways,** it keeps an existing namespace's gateways or picks a free `/28` from the documentation ranges. The search starts at a position set by your user ID and wraps around. The first usable address is the gateway, leaving 13 for servers. Give `--gateway` for a larger range.
- **The engine skips ranges held by your namespaces, vSwitches and live routes. The daemon checks routes again when creating the link.** Another user's network that is down has no route, so if its range is taken, their next `namespace up` names the overlap. To bring it back, resolve the conflicting route or remove and recreate the namespace, which deletes its servers. If a route is taken during a new create, retry the command.
- **Two of your namespaces never share a range, nor a namespace and a vSwitch.** The workstation routes them all. The engine refuses the second, and names the namespace or vSwitch that holds the range.
- **Create records the namespace, then makes its network and its link, then starts its DNS service.** When the service cannot start, as when its image cannot be pulled, the create fails, names the cause and leaves nothing of the namespace.
- **A create of a namespace that already holds every gateway it names** makes its network again, whatever other gateways the namespace holds; a create that names a gateway the namespace lacks is refused.
- **When the network daemon refuses a new namespace** and made nothing, the namespace is not kept. When the outcome is not known, such as when the engine stops or the request times out, it stays as `creating`; the next create or `up` of it finishes it, and `rm` removes it.
- **Remove removes the link and the network, then the record,** and touches no other namespace. Removing a namespace that is not recorded succeeds. When the network daemon fails or cannot be reached, the namespace is kept, to be removed again once it answers.
- **After a restart of the workstation** the record is there and the networks are not. The list shows each as `down`; `up` makes it again, and so does starting one of its servers.
- **Remove removes the servers first,** each as `server rm` does, then the vSwitches, the link, the network, and the services with their files.

### A namespace's network

```text
 workstation                            the namespace's network, the user's own
 ┌────────────────────┐                 ┌──────────────────────────────────────────┐
 │ routes, resolved   │  a8s0 ── link ──┤ workstation                              │
 │                    │                 │    br0  198.51.100.1 ── br0-h0 ── a VM    │
 │                    │                 │    br0.4000  192.0.2.1, a vSwitch         │
 │ the user's sockets │◄──── pasta ─────┤ internet ── the default route             │
 └────────────────────┘                 │    the services, on the first gateway     │
                                        └──────────────────────────────────────────┘
```

- **One process holds it:** the engine's own program, run as `autark8s-dev-engined hold` through `podman unshare`, in the unit `autark8s-dev-net-<namespace>.service`. It makes the network namespace in Podman's user namespace, so the containers can join it, loads the rules, and tells systemd its process ID. The engine finds it again by that unit: it keeps no process ID in its record.
- **Everything else in the network is bound to that unit:** the way to the internet, the servers and the services stop when it does. Nothing lives on in a network that is gone. The list then shows the namespace as `down`, and `up` makes the network again, with the services. Its servers are `stopped` until they are started.
- **The engine enters it with `nsenter`,** as the user, for every interface it makes and every program it starts there. No root is needed, and the network daemon has no part in it.
- **The bridge is `br0`,** VLAN-aware, with every gateway of the namespace on it. Server `n`'s tap is `br0-h<n>`, and a vSwitch is `br0.<VLAN ID>`.
- **The link's end inside is `workstation`.** The network daemon makes the link when the namespace is made, and removes it with the namespace. The engine has it route the gateways' subnets of the namespace and of its vSwitches, and nothing else: a private network the servers put on a VLAN has no route.
- **Servers reach the internet through pasta,** in the unit `autark8s-dev-internet-<namespace>.service`, which opens each connection as the user, from the user's own sockets. It is given addresses of its own, `169.254.2.1/16` with `169.254.2.2` as the default route, and none of the workstation's. It forwards no port to the namespace. The DNS service asks the workstation's resolver through it, at `169.254.2.3`.
- **A server opens no connection to the workstation:** not through the link, and not at any address the workstation holds, which pasta would otherwise carry to its services. The rules in the network refuse both with an ICMP answer, and the holder keeps their list as the workstation's addresses change. The workstation opens connections to the servers, and their answers pass. What else the user can reach from the workstation, a server reaches as well: the local network, and a container at its own address.
- **A service is not held to that rule:** it runs in the network itself, as a program of the user's does.
- **What a server sends from an address outside the namespace's subnets** goes to other servers of its bridge alone, such as a pod's address between two nodes. To anywhere else it is dropped, as a provider does.
- **Servers of two namespaces reach each other,** of one user or of two, as two holders of public addresses on the internet do. The connection leaves through one namespace's pasta and enters the other by its link, so it comes from the workstation's end of that link. No namespace sends anything to another by its own link.
- **Another user of the workstation** reaches a service or a server by its address, over the route. They cannot enter the namespace, and no socket of theirs receives what is sent to an address of it: the address is not one of the workstation's.
- **It needs** Podman, pasta (the package `passt`), `nft`, `nsenter` and `setpriv`. The engine names the one that is missing.

### Servers

A server is a local VM that stands in for a provider's dedicated server: hardware, a base OS image and an address go in, a provider ID such as `srv-7f3a` comes out. It exists until it is removed, and a listing shows it whether it runs or not.

- **What a create takes:** a namespace whose network was made (`namespace up` makes it when its creation was cut off); a name, required when the address is omitted, unique in the namespace, and the guest's hostname (the ID when it has none); the image's path; the description of its hardware; the address, in one of the namespace's ranges and not its gateway, network or broadcast address, nor another server's; a resolver, the namespace's first gateway when left out, where its DNS service answers; and 1 to 16 SSH public keys for root.
- **The description** is a JSON file that orders the hardware as a buyer does. Each field is required, and there are no others; [server.schema.json](server.schema.json) is its JSON Schema, which the package installs as `/usr/share/autark8s-dev/server.schema.json` for an editor or a script. The engine checks every description itself, by the same rules, and says what is wrong with one it refuses.

  | Field          | Takes                                                                     |
  | -------------- | ------------------------------------------------------------------------- |
  | `cpu`          | A model of the table below                                                |
  | `memory_gib`   | 4, 8, 16 or 32, and no more than the workstation has                      |
  | `drives`       | 1 to 16 drives, in order; the first takes the image                       |
  | `type`         | A drive's: `nvme`, `ssd` (SATA, not rotational) or `hdd` (SATA, 7200 rpm) |
  | `capacity_gib` | A drive's: 1 to 65536                                                     |

- **The CPU** is one of these models. The guest shows the model's name, cores and threads; the CPU's vendor and features stay the workstation's, so a server runs VMs whatever it is sold as. A model with more threads than the workstation has runs too: QEMU warns in its journal, and the threads share the workstation's.

  | `cpu`                 | The guest shows                            | Cores | Threads |
  | --------------------- | ------------------------------------------ | ----- | ------- |
  | `Intel Core i5-9600K` | `Intel(R) Core(TM) i5-9600K CPU @ 3.70GHz` | 6     | 6       |
  | `Intel Core i7-6700`  | `Intel(R) Core(TM) i7-6700 CPU @ 3.40GHz`  | 4     | 8       |
  | `Intel Core i7-8700`  | `Intel(R) Core(TM) i7-8700 CPU @ 3.20GHz`  | 6     | 12      |
  | `AMD Ryzen 5 3600`    | `AMD Ryzen 5 3600 6-Core Processor`        | 6     | 12      |
  | `AMD Ryzen 7 7700`    | `AMD Ryzen 7 7700 8-Core Processor`        | 8     | 16      |
  | `AMD Ryzen 9 7950X3D` | `AMD Ryzen 9 7950X3D 16-Core Processor`    | 16    | 32      |

- **A drive is of a type the workstation's QEMU can make.** The engine asks QEMU, and `server create` refuses a description with a drive of another type before it records anything, saying which types QEMU makes; `server start` refuses a server with one, and starts nothing of it. AlmaLinux's QEMU makes no `nvme` drive. The engine runs `qemu-system-x86_64` from the `PATH`, and otherwise `/usr/libexec/qemu-kvm`, where AlmaLinux puts its QEMU.
- **Memory and drives are taken as the guest uses them.** Each drive is a sparse file: it takes the workstation's disk only as the guest writes.
- **The engine makes what hardware comes with:** each drive's serial, from the server's ID, such as `SRV-7F3A-1`, and the uplink's MAC address, in the locally administered range `02:…`. The guest names a drive under `/dev/disk/by-id` as `nvme-QEMU_NVMe_Ctrl_<serial>` or `ata-QEMU_HARDDISK_<serial>`.
- **The image** is an ordinary Linux disk image, as distributions publish for clouds: qcow2 or raw, with cloud-init, booting through UEFI, and with no backing file or external data file. Give it unpacked. The engine refuses raw files shorter than one sector or whose first sector looks like text. It checks qcow2 for damage with `qemu-img check` and accepts leaked clusters. Passing these checks does not guarantee a boot. The engine first copies the file into the server's folder, sharing its blocks where the file system can and keeping its holes, then checks that copy and writes it onto the first drive with `qemu-img`, so a change to the file named after the check never reaches the drive; it never changes the file named. The first drive must be at least the image's size; the guest grows its file system to the drive. A copy may take up to 30 minutes, and stops when its request ends: meanwhile the create waits, the server is listed as `creating`, and the engine answers other requests. Once the first drive holds the image, the file is no longer needed.
- **The guest learns its address, gateway, resolver, hostname and root's keys** from cloud-init's NoCloud data source: a small read-only ISO 9660 drive labelled `cidata`, which the engine writes itself, on a SATA CD-ROM, so the guest sees no extra disk. It has no other user: log in as root with a key.
- **Each server has UEFI firmware with its own variables,** copied from OVMF's template when it is created, so what an install leaves in them survives a stop and a start. No drive has a boot index: the firmware boots the first drive that boots, and keeps the boot order an install writes.
- **The uplink** is a tap on the namespace's bridge, `br0-h<n>`, where the engine picks `n`, 0 to 999. It is made again on each start.
- **systemd keeps the VM running,** as a transient unit of the user's systemd session, `autark8s-dev-<id>.service`, made on each start. QEMU runs as the user, with KVM, and logs to the journal. The engine may exit and the VM runs on; a new engine sees it. **The user's systemd session ends at their last logout, and stops every server with it, as a power cut,** unless lingering is on for the user (`loginctl enable-linger`, under [Install it](#install-it)); neither the engine nor the live proof turns it on. A unit that exists only while the VM runs leaves nothing to install and nothing stale after a restart of the workstation, and QEMU's arguments are made afresh on each start, in the network its namespace has then. QEMU runs inside that network, with no capability in it. The unit denies QEMU `io_uring_setup`, so QEMU runs its event loop on epoll: on io_uring, QEMU 11.1 can miss a wakeup and leave a guest's boot stalled until something reaches the VM.
- **The state** is what systemd shows now: `running`, `stopped`, `failed`, `starting` or `stopping`. After a restart of the workstation every server is `stopped`.
- **Stop** is a provider's power-off: it asks the guest to shut down through QEMU's QMP socket, and cuts the power after 30 seconds. When the socket does not answer within 5 seconds, as when another client holds it (QEMU serves one at a time), the power is cut at once. Cutting the power stops the unit, whose QEMU systemd ends with SIGKILL, so a wedged QEMU is stopped too. A stop of a stopped server, or a start of a running one, answers it as it is.
- **Start** boots the server again from its drives, with the same hardware, address and firmware variables. When its namespace's network is missing, as after a restart of the workstation, it makes the network and the uplink again first. It makes each vSwitch the server is attached to again, and the uplink carries its VLAN, before the VM starts. When one cannot be made, the server does not start, and the failure names the vSwitch and the command that detaches the server from it; a server not attached to that vSwitch starts.
- **A create, a start, or a reset that starts the VM again answers once QEMU runs:** it has opened the server's drives and answers on its QMP socket, which takes a moment. When QEMU ends first, the command fails with what QEMU said, or with the `journalctl` command that shows it when the engine cannot read the journal. The server stays, listed as `failed`; `server start` tries again. When QEMU has not answered after 30 seconds, or when the request ends, the engine cuts its power and the command fails: the server is `stopped`, and the next start is a new one. The guest's own boot is not waited for here.
- **Reset** is a provider's hardware reset: the guest is not asked, so nothing is flushed, and a guest that hangs or ignores a shutdown comes back. The VM boots again from its drives with the same hardware, address and firmware variables. QEMU resets it in place, through the QMP socket. When the socket does not answer within 5 seconds, the power is cut and the server started again. A stopped server is refused, with a message that says to start it, and so is one stopping, being created or being removed. A reset repeated resets the server again.
- **Remove** cuts power immediately (also during namespace removal), removes its unit, then its uplink, which detaches it from every vSwitch, then its files, then its record with its attachments. Removing a server that is not recorded succeeds.
- **A request that is cut off is finished by the next one.** A server whose creation was cut off is listed as `creating`; the same create again, or `start`, finishes it, and `rm` removes it. A server whose removal was cut off is listed as `removing`, and the next `rm` finishes it. Each file is written beside its name and moved there once whole.
- **The record holds the hardware the description ordered,** with the MAC address and serials the engine made. They stay the same for as long as the server exists. The record keeps no path to the description: a change to the file changes no server.
- **A server made by version 0.1.0 keeps the hardware it was made with:** its count of CPUs, its memory, and its drives' models and serials. It names no CPU model, so it shows the workstation's. The record is brought to the new schema when the engine first starts, and an older engine no longer opens it.

A server's files are in `$XDG_STATE_HOME/autark8s-dev/servers/<id>/`, by default `~/.local/state/autark8s-dev/servers/<id>/`:

| File                       | Holds                                            |
| -------------------------- | ------------------------------------------------ |
| `drive0.raw`, `drive1.raw` | Each drive, in order; the first holds the image  |
| `efivars.fd`               | The firmware's variables                         |
| `seed.iso`                 | The seed drive cloud-init reads                  |
| `console.log`              | The serial console, kept across stops and starts |

Its QMP socket, while it runs, is `$XDG_RUNTIME_DIR/autark8s-dev/<id>.qmp`.

### vSwitches

A vSwitch is a provider's virtual switch: a VLAN ID and its subnets go in, a provider ID such as `vsw-91c2` comes out. In the namespace's network it is a VLAN interface of the bridge, `br0.<VLAN ID>`, holding the gateway of each subnet. A server is attached to it or detached; an attached server's uplink carries the VLAN, tagged. The server tags the VLAN itself, as on real hardware: the engine does not configure the guest. Its subnets are public IPv4 subnets, as a provider's are: the namespace's network routes them, and the workstation through the link, so a server not attached, or of another namespace, reaches an address on them through the gateway. A server that holds an address of a vSwitch's subnet replies through that subnet's gateway, with source routing, as on a provider; without it the answer leaves by the server's default route, switched back on the bridge. Only an attached server reaches the VLAN itself: at layer 2 a vSwitch is apart. A private network on a vSwitch, such as a cluster's node network, is one the servers put on the VLAN themselves, with no gateway: nothing outside the VLAN routes to it.

- **What a create takes:** a namespace whose network was made; a name, optional, unique in the namespace, as a server's; a VLAN ID, 4000 to 4091, one vSwitch to each in a namespace; and 1 to 16 subnets, each given as its gateway, as a namespace's are, such as `192.0.2.1/24`.
- **A vSwitch's ranges overlap no namespace's and no other vSwitch's,** in any namespace: the workstation routes them all. The engine refuses one that does, and names the namespace or vSwitch that holds the range.
- **The same create again answers the vSwitch,** finishing it when its creation was cut off: the vSwitch its namespace holds on that VLAN ID, with the same name and gateways in any order. Another request for a taken VLAN ID or name is refused, naming the vSwitch that holds it.
- **Create records the vSwitch, then has the network daemon route its subnets through the link, then makes it,** making the namespace's network first when it is missing. When a new vSwitch is refused and nothing of it was made, it is not kept. When the outcome is not known it stays as `creating`; the next create finishes it, and `rm` removes it. A server is not attached to a vSwitch being created or removed.
- **Attach** takes a vSwitch and a server of the same namespace, by their IDs, whether the server runs or not. It records the attachment, then puts the VLAN on the server's uplink when the uplink exists. An uplink made later, by a start, carries it as it is made, so an attachment outlasts a stop and a start, and a restart of the workstation. When the uplink refuses the VLAN, the attachment is not kept; when the outcome is not known it is kept, and the next attach or start finishes it.
- **Detach** takes the VLAN off the server's uplink, then removes the attachment from the record. A detach cut off is finished by the next one.
- **Remove** detaches every server, removes the vSwitch and its routes, then removes the record with its attachments. The servers keep running, and keep their addresses on the namespace's network. A vSwitch whose removal was cut off is listed as `removing`, and the next `rm` finishes it. Removing a vSwitch that is not recorded succeeds.
- **Attaching, detaching and removing again does no harm.**
- **After a restart of the workstation,** a start makes again the vSwitches its server is attached to, an attach makes its vSwitch again, and `namespace up` makes every vSwitch of the namespace again. `namespace up` tries each one, and its failure names each that failed. Until then the vSwitch shows no `interface`.

### Services

A service is a stand-in for an outside party, of one namespace, named by its namespace and its kind. The kinds are `dns`, `git`, `acme`, `s3`, `registry` and `oidc`.

- **Every namespace has its DNS service:** it is made with the namespace, started again whenever the namespace's network is made, and removed with it. `service rm dns` is refused.
- **Every service runs in its namespace's network,** as a rootless Podman container that joins it, and listens on the namespace's first gateway. No port of a service is on the workstation, so nothing on it can take one or share one.
- **A namespace has a Git service once it is started,** by `service start git`: creating a namespace pulls no image for it. Its network made again starts it again, as the DNS service's does. `service rm git` removes it with its repositories and keys, and so does removing the namespace. The Git service is optional: when it does not come up as the network is made, the namespace's network, servers and vSwitches come up without it. `service ls` and `service show` say `failed` until it is stopped or started, unless it was already running and stayed running, in which case they keep saying `running`. `namespace up` and a repeated `namespace create` succeed and print a `warning:` line to stderr (`warnings` in JSON with `--json`) with the reason and the `service start git` command. The server start or vSwitch create that met the failure does not mention it: `service start git` says why, and so does your engine's journal.

- **A namespace has an ACME service once it is started,** by `service start acme`, in the same way: optional, started again with the network, and removed by `service rm acme` or with the namespace. It needs the DNS service, so stopping the DNS service stops it first, and starting the DNS service, or a server, starts it again.
- **A namespace has an S3 service once it is started,** by `service start s3`, in the same way: optional, started again with the network, and removed with its buckets by `service rm s3` or with the namespace. Its start starts the namespace's ACME service too, and makes one when there is none, saying so.
- **A namespace has a registry once it is started,** by `service start registry`, as it has an S3 service: its start starts or makes the ACME service too, and `service rm registry` removes it with what it holds.
- **A namespace has an OIDC service once it is started,** by `service start oidc`, in the same way: optional, started again with the network, and removed with its users and signing key by `service rm oidc` or with the namespace. Its start starts the namespace's ACME service too, as the S3 service's does.

#### The DNS service

- **It is a rootless Podman container,** run as the unit `autark8s-dev-<kind>-<namespace>.service` of the user's systemd session, with a read-only root, SELinux's container label and the one capability `NET_BIND_SERVICE`, for port 53 inside. It needs Podman (tried with 6.2.1).
- **Its image is pinned by digest:** BIND 9.20, `docker.io/internetsystemsconsortium/bind9@sha256:978201d9…`, built for amd64 only. The engine pulls it when it is missing, outside its lock, before any request that runs or reconfigures the service; with the image present every request works offline. Removing a namespace keeps the image.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/dns/`: `etc/` (the configuration and the key, read-only to the container) and `zones/` (each zone's file and journal). They are the user's alone (mode 0700, files 0600).
- **It listens on the namespace's first gateway, on port 53 for the servers and on port 10053 for the workstation,** and on port 53 of the namespace's loopback for the ACME service. So a new server's resolver is the first gateway, also for a server whose address is in a second range or on a vSwitch's subnet, and resolves with nothing to configure.
- **It answers the namespace's zones and forwards every other name** to the workstation's resolver, systemd-resolved at `127.0.0.53`, through pasta. It answers the namespace's ranges, its vSwitches' subnets and the workstation's end of the links, and follows the vSwitches as they come and go (when it refuses a vSwitch's ranges, `vswitch create` fails saying the vSwitch was made, and the same create again finishes it). On the loopback it answers the namespace's zones alone. A server of another namespace that asks it is answered as the workstation is, from which its query comes. It opens no control channel.
- **A server resolves only its own namespace's `.internal` names.** The service answers every other name under `internal` as not existing, names under `autark8s.internal` of other users and namespaces included, without asking the workstation, so namespaces stay apart and no query loops. A name a company's network serves under `.internal` is thus unknown to a server.
- **A zone** is the namespace's suffix or a name under it. The suffix is a zone from the start, and goes with the namespace. `zone add lab` adds `lab.<suffix>`; a name ending in `.internal` is taken as a full one, and refused when it is not under the suffix. `acme.<suffix>`, `s3.<suffix>`, `registry.<suffix>` and `oidc.<suffix>` name services, so no zone is added there. A zone has 1 or more lower-case labels, and 253 characters with the suffix. Removing one removes its records and its journal, so a zone added again starts empty. A removal cut off is finished by the next. Adding or removing one has the service read its configuration again (SIGHUP), after BIND's `named-checkconf` accepted it; a running service keeps serving meanwhile. The workstation routes the suffix alone, so a zone changes nothing there.
- **The workstation resolves a namespace's names while its network is up,** whether or not a server runs.
- **A name looked up before it exists** stays unknown to the workstation for up to a minute after it is added, as systemd-resolved keeps the answer.
- **Its records are changed with TSIG dynamic updates (RFC 2136),** such as by `nsupdate` or external-dns, with the namespace's key: named as the namespace, `hmac-sha256`, made when the service is first made. The same key may transfer the namespace's zones, which external-dns with `--rfc2136-axfr` and the ADI RFC 2136 driver read records by. Unsigned updates and transfers are refused. A namespace made by an older version takes transfers after `autark8s-dev namespace up`. `service show` prints the key's secret; no list, log or failure carries it.
- **The engine lists A records from the closest zone for each name,** including addresses other writers added. It leaves out service names and each zone's `ns` address, which it refuses to change. Adding an address the name already has is safe. To change it, remove the name's addresses first. Removal takes all its IPv4 addresses and reports which ones it removed.
- **Stop and start** stop its unit and start it again. Starting a service whose network is missing makes the network first.
- **systemd starts a service that failed again,** 2 seconds later, up to 5 times a minute; after that it is listed as `failed` until it is started.
- **Before a server starts, its namespace's DNS service runs:** starting a server starts the service when it does not run, whatever the reason: a restart of the workstation, the end of the user's session, or a service that failed. A service systemd is starting again is waited for until it answers, and started afresh when it does not; a start that fails stops the unit, also when the request's time has ended, so systemd does not keep trying behind the error. A zone or vSwitch changed meanwhile is read as the service starts. After a restart of the workstation the service is stopped, as its servers are: the network is gone, and the service listens on it. `namespace up` makes the network and starts the service. A namespace recorded before services existed gets its DNS service the same way.
- **Removing a namespace removes its DNS service last,** with its zones, key and files. It stopped with the network, before.
- **Logs** are in the journal. Read them with `autark8s-dev service logs dns --namespace <namespace>`.
- **Left:** a holder of the namespace's TSIG key can delete or change the record `acme.<suffix>`, and clients then do not find the ACME service by name until it is put back with an update; the engine dials the gateway and is not affected, and the next start of the DNS service does not bring it back.

#### The Git service

- **It is Soft Serve,** run as the DNS service is: a rootless Podman container, the unit `autark8s-dev-git-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: Soft Serve v0.12.4, `docker.io/charmcli/soft-serve@sha256:8f3b8b2d…`, built for amd64 only. `service start git` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it.
- **It listens over SSH only, on the namespace's first gateway, port 2222.** Its HTTP, `git://` and statistics listeners are off. A person, a server of the namespace and a cluster reach it there.
- **It is never open.** It starts with anonymous access `no-access` and keyless access off, set in its environment, which Soft Serve reads over its own settings on every check from its first start. A key it does not know, and a client with no key, list nothing and clone nothing; Soft Serve's own `settings` command cannot open it.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/git/data/`: Soft Serve's database, its host key in `ssh/` and the repositories in `repos/`, the user's alone.
- **Its host key** is an ed25519 key the engine makes before the first start, in the data folder, so it outlasts a restart and a new container. The engine checks it on each connection. `service show git` prints its `known_hosts` line, `[<gateway>]:2222 ssh-ed25519 …`.
- **The engine drives it over SSH with an admin key of its own:** ed25519, made when the service is first started, held in the engine's record and given to Soft Serve as its first admin's public key. No list, show, log or failure carries the private key, and the engine writes it to no file. Removing the service removes it.
- **A repository is added by name,** `repo add <name>`, and pushed to and cloned from at `ssh://git@<gateway>:2222/<name>.git`. A name is up to 100 lower-case letters, digits, dots, hyphens and underscores, starting and ending with a letter or digit, not ending in `.git`. `repo rm` removes it with its history; the same name added again starts empty.
- **A key is registered for the namespace,** `git-key add <name> --key <file> --access read|write`, and applies to every repository of the namespace, those added later too: `read` clones, `write` also pushes. A name is up to 63 lower-case letters, digits and hyphens, starting with a letter. The same key, name and access again is answered as it is; another key or access under a held name, and a key held under another name, are refused. A file holds one public key, without options.
- **A repository is added to a running service only.** `repo add` while it is stopped is refused, and so is a name Soft Serve holds that the record does not, one a key made by pushing. The refusal says that its key, while it is registered, can delete it, and that otherwise only `service rm git` frees the name. `repo rm` and the key requests are recorded while it is stopped, and applied as it starts.
- **The engine's record is the truth.** Each repository or key request records the change first, then has a running service take it, and a start does the same, over one SSH connection: what changed while the service was stopped, and a request cut off halfway, is in Soft Serve once a start is done. `repo rm` and the key requests also wait up to 15 seconds for a service that is `starting` or `stopping` (such as while systemd restarts it); if it does not answer, the request fails with its change still recorded, and running the command again finishes it (`repo add` refuses any state other than `running` before recording anything). Soft Serve refuses to make what exists, so the engine reads what it holds first.
  - **Users:** the engine knows a key's Soft Serve user by the key the record holds, not by its name, which the user may change. Each sync reads every user but its admin: a user named for a recorded key keeps that key alone, losing any other a user attached; every other user loses every key, which ends its access at once, and is deleted. Users the record does not name go first. A user who owns a repository it pushed cannot be deleted: it is kept with no key, renamed when the record wants its name.
  - **Repositories:** a repository added is recorded as being added until the sync has made it. Once made, it stays the record's whatever a key does to it: each sync makes it private again and sets its collaborators to the recorded keys at their recorded access, so a level or privacy a key changed is set back. A name still being added that a key took by pushing first is given up, and `repo add` of it is refused. A repository being removed is kept in the record until Soft Serve has deleted it. A repository Soft Serve holds that the record never did is left alone.
  - **A clone or push that lands in the middle of a sync can fail once:** the sync takes each key off each repository and puts it back.
- **When the service does not take a change,** the request fails, saying what was recorded and that the same command again finishes it. A key removed from the record but still held by a running service is named as such; stopping the service also ends its access. A start whose sync fails tries to stop the unit, so no service runs that the record does not describe; if stopping fails and the unit still runs, the error says so.
- **What a registered key can do beyond its access, known:**
  - **Accepted:** a key, a read key too, can make a repository by pushing to a name that does not exist. It owns that repository: it pushes to it, manages its collaborators and deletes it. The repository is public, so every registered key of the namespace reads it. Removing the key ends its access to it; the repository stays.
  - **Until the next sync:** a write key can raise a read key to write on a repository, or lower another key, with Soft Serve's `repo collab` commands. The next request on the namespace's repositories or keys, or the next start, sets it back.
  - **Until the next sync:** a key can rename its own user or attach another key to it. The engine puts the user right, or removes it, at the next sync; `git-key rm` ends the access of every key the user held.
  - **Until the next sync:** a write key can make a repository the engine made public, which every registered key then reads. The next sync makes it private again.
  - **A rename:** a write key can rename a repository the engine made. Its history moves to the new name, which the engine does not hold: it stays in Soft Serve, owned by the admin, readable by the keys that collaborated on it, until `service rm git`. The next sync makes the recorded name again, empty.
  - It cannot make a user or change a setting, and beyond its access it cannot change a repository the engine made except as above.
- **Not closed:** a key removed while the service is stopped can still reach it between the container's start and the start's sync, which removes it first: under a second.
- **Logs** are in the journal. Read them with `autark8s-dev service logs git --namespace <namespace>`.

#### The ACME service

It issues certificates for names under the namespace's suffix, to a cluster's cert-manager or any ACME client, and to the engine. A client that trusts the workstation's root needs nothing else.

- **It is step-ca,** in a rootless Podman container, the unit `autark8s-dev-acme-<namespace>.service`, with a read-only root and SELinux's container label. Its image is pinned by digest: step-ca 0.30.2, `docker.io/smallstep/step-ca@sha256:a2b17872…`. `service start acme` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. Its one capability is `NET_BIND_SERVICE`, in the namespace's network: the image's program does not start without it.
- **It listens on the namespace's first gateway, port 8443,** and answers at the name `acme.<suffix>`, which its certificate is for. `service show acme` prints its directory, `https://acme.<suffix>:8443/acme/acme/directory`, and the root: the two settings an ACME client needs. The suffix's zone holds the record of the name from the start.
- **Any client on the workstation resolves that name,** and so do the namespace's servers. The engine reaches the service at the gateway itself.
- **It has a CA of its own,** made at its first start and signed by the engine's CA, one level below it and the last: it can sign no CA. It carries the same limits (under the network daemon's rule), with the names narrowed to the namespace's suffix: a DNS name it signs for another namespace is refused by every client that enforces the limits. A wildcard common name is not a DNS name ([The CA](#the-ca)). step-ca holds that CA's key, and never the engine's.
- **Its CA lasts a year, and keeps its key.** A start signs it again when it has under 90 days left, or when the engine's CA was replaced. A service that runs when `ca show` replaces the engine's CA keeps issuing under the old one until its next start.
- **It issues only after a DNS-01 challenge:** the client writes a TXT record in a zone of the namespace, with the namespace's TSIG key. An address is offered no challenge, so a certificate carries names only. step-ca is started with one provisioner, ACME's; it has no admin API and no password, and renews nothing without a new order. Anyone who reaches the port can make an account, which alone gets them nothing.
- **It signs for names under the namespace's suffix alone,** at any depth, whatever a challenge said: step-ca's configuration refuses any other, a name of the user's other namespaces included. An address, an email address or a URI in a request is refused too. A client gets the answer `serverInternal` for another name; the reason is in the service's log.
- **A certificate lasts 30 days,** and comes with the whole chain below the root: the ACME service's CA, then the engine's.
- **It looks its records up in the namespace's DNS service alone.** step-ca is told to ask port 53 of the namespace's loopback, where that service listens, and nowhere else. The lookups never touch the workstation, so no other user of it can read or answer them, also while the DNS service is down. The DNS service answers them from the namespace's zones alone.
- **When the DNS service crashes, step-ca runs on,** and issues again once systemd has started the DNS service. `service stop dns` stops the ACME service first.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/acme/`: `etc/` (its configuration, its two CA certificates, its key and the root, read-only to the container) and `data/` (the accounts and orders). They are the user's alone. The engine's record holds the CA's key too, as it holds the TSIG secret; no list, show, log or failure carries it.
- **It keeps its CA and accounts** through a stop and a start, the DNS service's restart, and a restart of the workstation.
- **`service rm acme` removes its CA, key and accounts.** Started again it has a new CA, and a client makes a new account. Certificates it issued cannot be revoked in their clients: they are accepted until they end, 30 days at most.
- **The engine gets certificates from it for the services it runs,** for names under the namespace's suffix, a wildcard included, with a key of their own. It makes an account for each order and forgets its key. It keeps the certificate in its record, and gets a new one as the service starts with under 10 days left, with other names, or after the engine's CA was replaced. The S3 service's, the registry's and the OIDC service's are three.
- **A running service outlasts a failed renewal:** it serves the certificate it has, `service ls` lists it as `running` (or `running, its certificate ended` once expired), and `service show` says when that certificate ends. After the engine's CA was replaced, clients that trust the workstation's store refuse that certificate until a start gets a new one. `service start` answers why the renewal failed. `namespace up` and a repeated `namespace create` succeed and print a `warning:` line to stderr (`warnings` in JSON with `--json`) for each service whose start failed: the reason, for one that still runs on a certificate, when it ends, that it ended, or that its CA was replaced, and the command that tries again. The reason is also in your engine's journal: `journalctl --user -u autark8s-dev-engined.service`.
- **`service rm acme` leaves a running S3 service, registry and OIDC service as they are,** on the certificates they have. The next start of any of them makes an ACME service again.
- **Logs** are in the journal. Read them with `autark8s-dev service logs acme --namespace <namespace>`.
- **Left:** anyone who reaches the ACME service's port can make accounts and orders, which fill its database. They get no certificate without the namespace's TSIG key, and `service rm acme` starts it afresh.

#### The S3 service

It is the namespace's object storage, for OpenTofu's state and any client of S3. A client that reads the workstation's trust store needs its endpoint and key pair, and no CA setting. The AWS CLI as published on PyPI carries its own list of CAs: give it the system's with `AWS_CA_BUNDLE`.

- **It is RustFS,** as one node with one disk, in a rootless Podman container, the unit `autark8s-dev-s3-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: RustFS 1.0.7, `docker.io/rustfs/rustfs@sha256:69bd3c4d…`. `service start s3` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. The image is 360 MB unpacked, and the service takes about 30 MB of memory when idle.
- **It listens on the namespace's first gateway, port 9000,** over HTTPS alone. It listens on no other port. RustFS's web console is off, and so is its check for a newer version.
- **Its names are `s3.<suffix>` and `*.s3.<suffix>`,** whatever zones the namespace has. A bucket answers at `https://s3.<suffix>:9000/<bucket>` and at `https://<bucket>.s3.<suffix>:9000`. The engine adds the two records at each start, pointing to the gateway, and `service rm s3` removes them, which needs the DNS service running.
- **Its certificate** is for those two names and no address, from the namespace's ACME service, and is served with the whole chain below the root. A start with under 10 days left gets a new one, and restarts RustFS, which reads its certificate only as it starts.
- **A running service does not renew its certificate,** which lasts 30 days. One that runs that long without a start serves a certificate that ended: clients refuse it, and OpenTofu cannot reach its state, until `service start s3`, which also works on a running service. `service ls` then shows it as `running, its certificate ended`.
- **One key pair per namespace,** made by the engine at the first start. `service show s3` prints the endpoint and the pair. `service env s3` prints shell exports including the secret key. After `eval`, programs started from that shell inherit it. No list, log or failure carries the secret key. RustFS reads it from a file only the user can read. RustFS refuses a request with another key, and one with none. Without a key it answers only its health paths, and an empty list of its sign-in providers.
- **Buckets are RustFS's own,** and the engine's record holds none: `bucket ls` lists what a client made through S3 too. The bucket commands need the service running.
  - **`bucket add`** makes a bucket, named by 3 to 63 lower-case letters, digits and hyphens. A name with a dot is refused, since the certificate covers one label. Adding a bucket that exists changes nothing.
  - **`--object-lock`** makes it with object lock, which turns its versioning on. `bucket add` refuses to change it on a bucket that exists. A client can still turn it on later through S3, on a bucket whose versioning is on, as AWS allows.
  - **`bucket set --versioning on|suspended`** turns versioning on, or suspends it. A bucket with object lock refuses to suspend it.
  - **While versioning is suspended,** every version made before stays. A new write makes the version `null`, and the next write replaces that one: the bucket keeps one version of what is written meanwhile.
  - **`bucket rm`** removes an empty bucket. It refuses one that holds an object, an earlier version or a delete marker, so it never deletes data. A locked version cannot be removed before its lock ends.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/s3/`: `etc/` (the certificate, its key and the key pair, read-only to the container) and `data/` (the buckets). They are the user's alone. The engine's record holds the secret key and the certificate's key too.
- **A client can open a bucket to everyone.** With the key pair, it can set a bucket policy that lets a request without a key read the bucket. Every user of the workstation, and every server that reaches port 9000, can then read it.
- **It keeps its buckets and key pair** through a restart of the service.
- **`service rm s3` removes it with every bucket,** locked objects included, and its key pair: started again it is empty, with another secret key.
- **Logs** are in the journal. Read them with `autark8s-dev service logs s3 --namespace <namespace>`.
- **Left:** a bucket command holds the engine's lock while RustFS answers, up to 20 seconds a request, so a RustFS that hangs has the user's other commands that change something wait.

#### The registry

It is the namespace's OCI registry: the platform's artifacts for a cluster's Flux, images of your own, and a cache of the public registries. A client that reads the workstation's trust store needs its name, and no CA setting.

- **It is zot,** in a rootless Podman container, the unit `autark8s-dev-registry-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: zot 2.1.24, `ghcr.io/project-zot/zot@sha256:d8e10654…`, the full image, which alone has the mirrors. `service start registry` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. The image is 253 MB unpacked, and the service takes about 55 MB of memory when idle.
- **It listens on the namespace's first gateway, port 5000,** over HTTPS alone, and on no other address or port. It reaches the public registries as the namespace's servers reach the internet, through pasta. It resolves their names through the workstation's resolver, not the namespace's DNS service, so a zone of yours does not change where a mirror goes. Its web console, search, metrics and management paths are off.
- **Its name is `registry.<suffix>`,** whatever zones the namespace has. The engine adds the record at each start, pointing to the gateway, and `service rm registry` removes it, which needs the DNS service running.
- **Its certificate** is for that name and no address, from the namespace's ACME service, and is served with the whole chain below the root. A start with under 10 days left gets a new one, and a running zot serves it within seconds, without a restart. Nothing renews it while the service runs: one that runs 30 days without a start serves a certificate that ended, and `service ls` says so, until `service start registry`, which also works on a running service.
- **Everyone who reaches it pulls,** without a credential, and lists its repositories and tags: every user of the workstation, and the servers of every namespace, other users' too. Where the workstation forwards, so do containers on Docker's bridges and libvirt guests ("What it changes on the workstation", above). What is pushed there is not private.
- **One credential per namespace pushes and deletes,** made by the engine at the first start. `service show registry` prints its user, `autark8s-dev-<namespace>`, and its password. No list, log or failure carries the password, and it is in no command line or environment. zot holds only its bcrypt hash, in a file of the user's alone.
- **It mirrors `docker.io`, `ghcr.io`, `quay.io` and `registry.k8s.io`,** each under its own path: `registry.k8s.io/pause:3.10` is at `registry.<suffix>:5000/registry.k8s.io/pause:3.10`, and an official image of Docker Hub is under `docker.io/library/`. An image is fetched when it is first asked for, with no account at the public registry, so Docker Hub's limits for anonymous pulls apply. A pull by tag asks the public registry first whether the tag moved. When that does not answer within 30 seconds, the registry serves the image it holds, and answers `manifest unknown` for one it does not hold: pull again on a very slow link. A first pull is answered once the whole image was fetched.
- **No one writes under a mirror's path,** with the credential or without it: what is there came from the public registry.
- **A mirror drops an image 30 days after its last pull.** Tags and images pulled by digest count alike, and one that is pulled goes on being kept. One whose tag was only looked up, as Flux does, is kept 30 days after it was first fetched, and fetched again at the next look. Its space comes back within about two hours of that. Nothing limits the size of what the mirrors hold meanwhile: `service rm registry` empties them.
- **What you push is kept until you delete it,** as long as a tag names it. An image no tag names is dropped after about an hour. Deleting an image drops its signatures too, and the space comes back within about two hours.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/registry/`: `etc/` (its configuration, the certificate and its key, and the user with the password's hash, read-only to the container) and `data/` (what was pushed, and a folder for each mirror). They are the user's alone. The engine's record holds the password and the certificate's key too.
- **It keeps what it holds and its credential** through a restart of the service, and starts with the public registries out of reach.
- **`service rm registry` removes it with everything it holds,** and its credential: started again it is empty, with another password.
- **Logs** are in the journal. Read them with `autark8s-dev service logs registry --namespace <namespace>`.

**To copy a release of the platform in,** sign in and copy it with its signatures, which `-r` takes along:

```sh
registry=$(autark8s-dev service show registry --namespace dev --json)
host=$(jq -r '.endpoint | ltrimstr("https://")' <<<"$registry")
jq -r .credential.password <<<"$registry" | oras login "$host" --username "$(jq -r .credential.user <<<"$registry")" --password-stdin
oras cp -r ghcr.io/a-h-i/autark8s/kubernetes:v0.1.0 "$host/autark8s/kubernetes:v0.1.0"
oras cp -r ghcr.io/a-h-i/autark8s/tofu:v0.1.0 "$host/autark8s/tofu:v0.1.0"
```

The digests are the release's, so its signatures verify there as they do at `ghcr.io`.

**To have a Talos node pull through the mirrors,** the node needs the root and the mirrors. For the root, save what `autark8s-dev ca show` prints in the project, such as `trust/autark8s-dev.pem`, and name it in `trust.roots` of `autark8s.yaml` ([Project settings](../docs/project/settings.md#trustroots)). Save it again when the dev platform's CA changes, such as after `ca rm` or a reinstall. For the mirrors, patch the machine configuration. The node falls back to the public registry when the mirror does not answer. This patch is valid to `talosctl` 1.14.7, and was not run on a node:

```yaml
apiVersion: v1alpha1
kind: RegistryMirrorConfig
name: docker.io
endpoints:
  - url: https://registry.dev.u1000.autark8s.internal:5000/v2/docker.io
    overridePath: true
---
apiVersion: v1alpha1
kind: RegistryMirrorConfig
name: ghcr.io
endpoints:
  - url: https://registry.dev.u1000.autark8s.internal:5000/v2/ghcr.io
    overridePath: true
---
apiVersion: v1alpha1
kind: RegistryMirrorConfig
name: quay.io
endpoints:
  - url: https://registry.dev.u1000.autark8s.internal:5000/v2/quay.io
    overridePath: true
---
apiVersion: v1alpha1
kind: RegistryMirrorConfig
name: registry.k8s.io
endpoints:
  - url: https://registry.dev.u1000.autark8s.internal:5000/v2/registry.k8s.io
    overridePath: true
```

Put your namespace's suffix in the URLs. The node resolves the name through its namespace's gateway.

#### The OIDC service

It is the namespace's identity provider, for signing in to clusters, Grafana, Radar, OpenBao and Forgejo. A client needs the issuer's URL, which `service show oidc` prints, and any client ID. One that reads the workstation's trust store needs no CA setting; `service show oidc` prints the root for the others.

**It has no passwords and no clients, so it protects nothing.** Whoever reaches its port signs in by typing a user's name: every user of the workstation, and the servers of every namespace, other users' too. Where the workstation forwards, so do containers on Docker's bridges and libvirt guests ("What it changes on the workstation", above). Any client ID, client secret and redirect address is taken. Use it only where everyone who reaches it may be everyone it knows.

**Its list of users is not a limit on who can get a token.** It keeps a mistyped name from signing in, and gives each user their claims. It stops nobody who means to get past it:

- **The sign-in page has a field for more claims,** which the server puts in the token over its own: a user with no role can give themselves one, and anyone can set the token's end (`exp`), its client (`aud`) and its issuer (`iss`).
- **A request that spells the issuer's path another way,** as `/default%2F/token` does, is taken for another issuer with no list of users, and signed with the same key. That token can carry the real issuer's URL, any name and any role, so a client accepts it.
- **Any other first part of the path is an issuer too,** such as `/other`, for any name. It signs with a key of its own, and names itself in its tokens, so a client of this issuer refuses them.
- **The server's debugger page,** at `/debugger` and `/default/debugger`, is open to them too. It walks through a sign-in, and gives nothing the sign-in page does not.

How it works:

- **It is navikt's mock-oauth2-server,** in a rootless Podman container, the unit `autark8s-dev-oidc-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: 8.1.0, `ghcr.io/navikt/mock-oauth2-server@sha256:67da9243…`. `service start oidc` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. The service takes about 210 MB of memory.
- **Its issuer is `https://oidc.<suffix>:8444/default`,** which is a project's `issuer_url` as it is. It listens on the namespace's first gateway, port 8444, over HTTPS alone, and on no other address or port. The engine adds the record `oidc.<suffix>` at each start, and `service rm oidc` removes it, which needs the DNS service running. The workstation resolves it as it does the S3 service's names.
- **Its certificate** is for that name and no address, from the namespace's ACME service, served with the whole chain below the root. A start with under 10 days left gets a new one, and restarts the server. A running service does not renew it, as the S3 service does not.
- **One signing key per namespace,** RSA of 2048 bits, made by the engine at the first start and kept in its record. A token from before still verifies after a start by the engine: `service start` of a stopped service, a change of users, or the network made again. Such a start fails, and stops the service, when the key set holds another key than the engine's.
- **After a crash, systemd restarts the server without the engine, and nothing checks the key.** The server gives the engine's key to the first issuer it is asked for. If that is another path, such as `/other`, this issuer signs with a new key that the server makes: tokens from before stop verifying, and a client that reads the key set again accepts the new key. `service ls` still says `running`, and `service start oidc` leaves a running server as it is. `service stop oidc`, then `service start oidc`, gives the issuer the engine's key again. The keys that come with the server are never used.
- **Users are the engine's,** held in its record: `user add`, `user ls` and `user rm`, once the service was started.
  - **A name** has 1 to 64 letters, digits, `.`, `_`, `@` and `-`, starting with a letter or digit, and upper and lower case differ. **A role** is the same length, and takes `:` and `/` too, not `@`; a user has up to 32. **An email address** has up to 254 characters.
  - **`user add`** with the same roles and email changes nothing. With others it is refused, naming `user rm`.
  - **A change restarts a running service,** within seconds. A sign-in under way starts again, and so does a session at its refresh. A stopped service takes the change when it starts.
  - **`user rm` ends no token:** one the user holds lasts until it ends. That is an hour after it was made, unless the sign-in page was given another end, which can be years away. Only `service rm oidc` ends such a token: the next start makes another signing key.
- **A token carries** `sub` and `preferred_username`, the user's name; `roles`, a list, left out for a user with no role; and `email` with `email_verified: true`, both left out for a user without an email address. The userinfo endpoint answers the same claims. Tokens are signed with RS256.
- **It signs in by the authorization code flow,** with PKCE when the client asks for it, and takes refresh tokens. A name that is no user gets past the sign-in page, and then the server fails the client's token request (HTTP 500). Every other grant fails in the same way.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/oidc/etc/`: the configuration, which holds the signing key, the users and the keystore's password, and the keystore with the certificate and its key. They are the user's alone, and read-only to the container. No list, log, failure, command line or environment carries a key or the password, and neither does `service show`.
- **Logs** are in the journal. Read them with `autark8s-dev service logs oidc --namespace <namespace>`.
- **Left:** anyone who reaches the port can make a start fail, by asking the server for another issuer before the engine asks for its own, which takes the engine's key; the next start has the same chance.

### The CA

One private CA per user's engine, shared by all of the user's namespaces, whose root the workstation's tools trust with no step by the user. It is two certificates: a root the network daemon makes and keeps no key of, and under it the engine's intermediate. It signs one thing: the CA of each namespace's ACME service, which issues the certificates.

- **`ca show` prints the root,** and makes the CA first when the engine holds none. The engine makes its own key and asks the network daemon for a root: the daemon makes one, signs an intermediate for the engine's key, puts the root in the system trust store and answers both. curl, Go, OpenTofu, git, Python's `urllib` and Podman started afterwards then trust what the intermediate signs, with no CA setting, when the server sends the intermediate. A program already running does not see a root added or removed until it restarts.
- **The engine holds no root key.** Its record holds its own key, the intermediate and the root. It checks the two certificates with the rule before it records them: the intermediate is for its key and signed by the root, the root is the user's and self-signed, and both carry the limits. No answer, list, log or failure carries the key, and the engine writes it to no other file.
- **It is for TLS servers under the user's own names,** `u<uid>.autark8s.internal`, and for no address, by the limits the rule puts on the root and the intermediate (under the network daemon's rule). curl, Go, OpenTofu, git, Python, Podman, OpenSSL, GnuTLS, NSS and Java (OpenJDK 21, 25 and 27) refuse a DNS name outside them, and every address. A wildcard common name gets past some of them, as below. Browsers on Fedora read the system store. Firefox and Chromium on Debian and Ubuntu do not, and warn until you [add the root to them](../docs/runbooks/try-on-your-own-machine.md#on-debian-and-ubuntu-have-your-browser-trust-your-sites); the limits hold there too.
- **What the limits do not hold:**
  - **A wildcard common name gets past the name limit.** OpenSSL, and programs that check certificates with it such as curl and Python, accept a certificate for `www.example.com` that has the common name `*.example.com` and no DNS name. So does Java 17; GnuTLS, NSS, Go and Java 21 and later refuse it ([trust stores](../design/research/trust-stores.md)). This is accepted, and there is no fix.
    - **Who can sign one:** a member of the group `autark8s-dev`, with the intermediate the network daemon signs for a key of their own, and anyone who gets hold of an engine's CA key or an ACME service's.
    - **What they can do:** pass as a public site to those programs of every user of the workstation, root included, when they can also get between a program and the site on the network. Any name one label below a domain can be passed off; `example.com` itself cannot.
    - **What to do:** add only people you trust to the group, and do not install the dev platform on a machine you share with people you do not trust. `ca rm`, once your namespaces are removed, takes your own root out of the store and deletes your engine's key; removing the package takes every user's root out. Taking someone out of the group leaves their root in the store. Whatever else you gave a root to, such as a cluster, trusts it until you take it out there.
  - **Java does not check a CA's purpose,** and holds a subject to the DNS limit only when it reads as a DNS name. So it accepts a code-signing certificate the intermediate signs, and a client certificate with a name of the user's or a subject such as `CN=Example Admin`.
  - **OpenSSL does not check a CA's purpose for code signing,** so it accepts a code-signing certificate the intermediate signs wherever it reads the TLS roots: on Debian and Ubuntu, whose store has one bundle for every purpose, and on Fedora through OpenSSL's default paths. Only a check given Fedora's code-signing bundle refuses it.
  - **Debian's and Ubuntu's GnuTLS ignores the URI limit** (3.8.9 and 3.8.12; Fedora's 3.8.14 enforces it).
  - **On Debian and Ubuntu with `ca-certificates-java`, Java's store lags:** the network daemon's update cannot run Java's hook (its sandbox stops it, and the update goes on without it), so Java's store takes the root at the next update run outside the daemon, by apt or by hand. On Debian, that update also keeps a root that was removed. A removed root has no key, and `ca rm` deleted the intermediate's.
- **It outlasts a namespace,** a restart of the engine and of the workstation. Removing a namespace never touches it.
- **A CA that is not working is replaced.** `ca show` checks the record's CA with the rule again, and asks the network daemon for the user's root in the store. When the CA fails the rule, as after a release that changes it, or the root in the store is not the record's, as after a root taken out behind the engine or a reinstall of the network daemon, `ca show` makes a new CA in its place.
- **A request cut off before its answer leaves nothing to undo.** The daemon may have put a root in the store whose intermediate never reached the engine. No one can sign under it. The engine holds no CA, or one whose root is no longer the one in the store, so the next `ca show` asks again and the new root replaces it. Two `ca show` at once make one CA: the engine handles one CA request at a time, and asks only when it holds none or the store lacks its root.
- **`ca rm` removes it** from the record and its root from the system trust store. With a CA held it is refused while a namespace exists, since a namespace's services may rest on it: remove the namespaces first. With none held, it still has the daemon take the user's root out of the store, such as one left by a request cut off. The next `ca show` makes a new CA.
- **A removal cut off is finished.** A `ca rm` the network daemon fails leaves the CA being removed; the same command again, the next `ca show` or the next start of the engine finishes it. A failure at the start is logged.

### The engine's requests

| Request                    | Method and path                                         | Body                                           | Answer                        |
| -------------------------- | ------------------------------------------------------- | ---------------------------------------------- | ----------------------------- |
| Create a namespace         | `PUT /v1/namespaces/{name}`                             | `{"gateways":["198.51.100.1/24"]}`             | The namespace                 |
| List the namespaces        | `GET /v1/namespaces`                                    | none                                           | `{"namespaces":[…]}`          |
| Read a namespace           | `GET /v1/namespaces/{name}`                             | none                                           | The namespace                 |
| Make a namespace's network | `PUT /v1/namespaces/{name}/network`                     | none                                           | The namespace                 |
| Remove a namespace         | `DELETE /v1/namespaces/{name}`                          | none                                           | 204                           |
| Create a server            | `POST /v1/servers`                                      | The server's request                           | The server                    |
| List the servers           | `GET /v1/servers[?namespace={name}]`                    | none                                           | `{"servers":[…]}`             |
| Read a server              | `GET /v1/servers/{id}`                                  | none                                           | The server                    |
| Start a server             | `POST /v1/servers/{id}/start`                           | none                                           | The server                    |
| Stop a server              | `POST /v1/servers/{id}/stop`                            | none                                           | The server                    |
| Reset a server             | `POST /v1/servers/{id}/reset`                           | none                                           | The server                    |
| Remove a server            | `DELETE /v1/servers/{id}`                               | none                                           | 204                           |
| Create a vSwitch           | `POST /v1/vswitches`                                    | The vSwitch's request                          | The vSwitch                   |
| List the vSwitches         | `GET /v1/vswitches[?namespace={name}]`                  | none                                           | `{"vswitches":[…]}`           |
| Read a vSwitch             | `GET /v1/vswitches/{id}`                                | none                                           | The vSwitch                   |
| Remove a vSwitch           | `DELETE /v1/vswitches/{id}`                             | none                                           | 204                           |
| Attach a server            | `PUT /v1/vswitches/{id}/servers/{server}`               | none                                           | The vSwitch                   |
| Detach a server            | `DELETE /v1/vswitches/{id}/servers/{server}`            | none                                           | The vSwitch                   |
| List the services          | `GET /v1/services[?namespace={name}]`                   | none                                           | `{"services":[…]}`            |
| Read a service             | `GET /v1/namespaces/{name}/services/{kind}`             | none                                           | The service, with its secret  |
| Start a service            | `POST /v1/namespaces/{name}/services/{kind}/start`      | none                                           | The service                   |
| Stop a service             | `POST /v1/namespaces/{name}/services/{kind}/stop`       | none                                           | The service                   |
| Remove a service           | `DELETE /v1/namespaces/{name}/services/{kind}`          | none                                           | 204; `refused` for `dns`      |
| List a namespace's zones   | `GET /v1/namespaces/{name}/zones`                       | none                                           | `{"zones":[…]}`               |
| Add a zone                 | `PUT /v1/namespaces/{name}/zones/{zone}`                | none                                           | `{"zones":[…]}`               |
| Remove a zone              | `DELETE /v1/namespaces/{name}/zones/{zone}`             | none                                           | `{"zones":[…]}`               |
| List A records             | `GET /v1/namespaces/{name}/records`                     | none                                           | `{"records":[…]}`             |
| Add an address             | `PUT /v1/namespaces/{name}/records/{record}`            | `{"address":"198.51.100.21"}`                  | The record change             |
| Remove all addresses       | `DELETE /v1/namespaces/{name}/records/{record}`         | none                                           | The record change             |
| List the repositories      | `GET /v1/namespaces/{name}/repositories`                | none                                           | `{"repositories":[…]}`        |
| Add a repository           | `PUT /v1/namespaces/{name}/repositories/{repo}`         | none                                           | `{"repositories":[…]}`        |
| Remove a repository        | `DELETE /v1/namespaces/{name}/repositories/{repo}`      | none                                           | `{"repositories":[…]}`        |
| List the Git keys          | `GET /v1/namespaces/{name}/git-keys`                    | none                                           | `{"keys":[…]}`                |
| Add a Git key              | `PUT /v1/namespaces/{name}/git-keys/{key}`              | `{"key":"ssh-ed25519 AAAA…","access":"read"}`  | `{"keys":[…]}`                |
| Remove a Git key           | `DELETE /v1/namespaces/{name}/git-keys/{key}`           | none                                           | `{"keys":[…]}`                |
| List the buckets           | `GET /v1/namespaces/{name}/buckets`                     | none                                           | `{"buckets":[…]}`             |
| Add a bucket               | `PUT /v1/namespaces/{name}/buckets/{bucket}`            | `{"object_lock":false}`                        | `{"buckets":[…]}`             |
| Set a bucket's versioning  | `PUT /v1/namespaces/{name}/buckets/{bucket}/versioning` | `{"versioning":"on"}`                          | `{"buckets":[…]}`             |
| Remove a bucket            | `DELETE /v1/namespaces/{name}/buckets/{bucket}`         | none                                           | `{"buckets":[…]}`             |
| List the users             | `GET /v1/namespaces/{name}/users`                       | none                                           | `{"users":[…]}`               |
| Add a user                 | `PUT /v1/namespaces/{name}/users/{user}`                | `{"roles":["admin"],"email":"me@example.com"}` | `{"users":[…]}`               |
| Remove a user              | `DELETE /v1/namespaces/{name}/users/{user}`             | none                                           | `{"users":[…]}`               |
| Show the CA                | `PUT /v1/ca`                                            | none                                           | The CA                        |
| Remove the CA              | `DELETE /v1/ca`                                         | none                                           | 204                           |
| Read the version           | `GET /v1/version`                                       | none                                           | `{"protocol":1,"engine":"…"}` |

A namespace is `{"name":"dev","gateways":["198.51.100.1/24"],"state":"created","network_exists":true,"suffix":"dev.u1000.autark8s.internal"}`. `state` is `creating` until its network was made once, then `created`; `network_exists` says whether its network is held and its link is on the workstation now. The answer to a create or to its network made again also has `warnings` when a service did not come up, each `{"kind":"s3","message":"the S3 service's start failed: …"}`. A client accepts a `state` it does not know.

A server's request is `{"namespace":"dev","name":"web-1","image":"/images/debian-13.qcow2","description":{"cpu":"Intel Core i7-6700","memory_gib":16,"drives":[{"type":"nvme","capacity_gib":512}]},"address":"198.51.100.10","resolver":"1.1.1.1","ssh_keys":["ssh-ed25519 AAAA… me@example"]}`; `resolver` and either `name` or `address` may be left out. When given only a name for identification, the engine keeps that server's address or picks the first free address in gateway order. A server is its request with its hardware in place of the description, and `id`, `gateway` (the namespace's, with its prefix length), `state` (`creating`, `created` or `removing`), `vm` (the state systemd shows), `unit`, `uplink`, `files` and `vswitches` (the IDs of the vSwitches it is attached to). Its hardware is `{"cpu":"Intel Core i7-6700","cpu_shown":"Intel(R) Core(TM) i7-6700 CPU @ 3.40GHz","cores":4,"threads_per_core":2,"memory_mib":16384,"drives":[{"type":"nvme","capacity_gib":512,"serial":"SRV-7F3A-0"}],"mac":"02:00:00:00:00:01"}`, in the server itself; a server made by version 0.1.0 has no `cpu` or `cpu_shown`, and its drives may have a `model`. A client accepts a `state` or `vm` it does not know. The same create again answers the server it made, finishing it and starting it: the server its namespace holds by that name or, without a name, at that address. Another request for a taken name or address is refused, naming the server that holds it.

A vSwitch's request is `{"namespace":"dev","name":"private","vlan":4000,"gateways":["192.0.2.1/24"]}`; `name` may be left out. A vSwitch is its request with `id`, `state` (`creating`, `created` or `removing`), `servers` (the IDs of the servers attached to it) and `interface` (its VLAN interface in the namespace's network, left out while it is not there). An attachment is a sub-resource of the vSwitch, named by the server's ID: `PUT` makes it and `DELETE` takes it away, each safe to repeat, and each answers the vSwitch.

A successful DELETE of an absent target carries `Autark8s-Removed: false`.

A record is `{"name":"k8s.demo.dev.u1000.autark8s.internal","address":"198.51.100.21"}`. A record change always answers with the full name, as in `{"name":"k8s.demo.dev.u1000.autark8s.internal","changed":true}`. A removal also gives the addresses it removed in `"removed":["198.51.100.21"]`. Repeating either operation gives `"changed":false`.

A service is `{"namespace":"dev","kind":"dns","state":"running","unit":"autark8s-dev-dns-dev.service","files":"…/services/dev/dns","image":"docker.io/internetsystemsconsortium/bind9@sha256:…","address":"198.51.100.1:10053","zones":["dev.u1000.autark8s.internal"],"key":{"name":"dev","algorithm":"hmac-sha256","secret":"…"}}`. `state` is `running`, `starting`, `stopping`, `stopped` or `failed`, and a client accepts one it does not know. Only reading one service carries `secret`. A Git service is `{"namespace":"dev","kind":"git","state":"running","unit":"autark8s-dev-git-dev.service","files":"…/services/dev/git","image":"docker.io/charmcli/soft-serve@sha256:…","address":"198.51.100.1:2222","known_hosts":"[198.51.100.1]:2222 ssh-ed25519 AAAA…"}`, with no zones or key; `known_hosts` is left out until its first start. An ACME service has `directory`, the URL of its directory, and `root`, the root it runs with in PEM, left out until its first start. An S3 service has `endpoint`, `access_key` (`{"id":"autark8s-dev-dev","secret":"…"}`, its `secret` carried as the DNS service's is) and `certificate_ends`. A registry has `endpoint`, `credential` (`{"user":"autark8s-dev-dev","password":"…"}`, its `password` carried as the DNS service's `secret` is) and `certificate_ends`. An OIDC service has `issuer`, the URL of its issuer, `root`, as an ACME service has it, and `certificate_ends`; nothing of it is secret to its user but its signing key, which no answer carries. The answer to a start that made another service for it names that one's kind in `made`. A create of a namespace, its network made again and a service's start may pull the image, and have 10 minutes.

A repository is `{"name":"app","url":"ssh://git@198.51.100.1:2222/app.git"}`, and a Git key `{"name":"me","key":"ssh-ed25519 AAAA…","access":"write","fingerprint":"SHA256:…"}`, its key without its comment. A repository or key request on a namespace without a Git service answers `not_found`, naming `service start git`. Each answers the namespace's repositories or keys after the change, and each is safe to repeat.

A bucket is `{"name":"state","versioning":"on","object_lock":true}`; `versioning` is `off`, `on` or `suspended`, and a request sets the last two. A bucket request on a namespace without an S3 service answers `not_found`, naming `service start s3`, and on one that does not run `conflict`. Each answers the namespace's buckets after the change, and each is safe to repeat.

A user is `{"name":"alice","roles":["admin"],"email":"alice@example.com"}`; `roles` and `email` are left out when there are none. A user request on a namespace without an OIDC service answers `not_found`, naming `service start oidc`. Each answers the namespace's users after the change, and each is safe to repeat.

The CA is `{"certificate":"-----BEGIN CERTIFICATE-----\n…","subject":"CN=autark8s-dev root CA of uid 1000,O=autark8s-dev","sha256":"…","not_after":"2036-12-14T04:40:40Z","intermediate":"-----BEGIN CERTIFICATE-----\n…"}`: the root, its fingerprint over its DER and its end of validity, and the intermediate, never a key. `PUT` makes it when there is none, or when the store no longer holds its root.

A failure answers as the network daemon's do, with the same codes, and with a `source`: `engine` for the engine's own, `netd` for one of the network daemon's, which keeps its code and puts its message after `the network daemon:`. When the network daemon cannot be reached, the code is `unavailable` (HTTP 503), and the message says what to do. A request the engine does not know answers `not_found` with the same body.

### The CLI

`autark8s-dev <command> --help`, or `autark8s-dev help <command>`, says what a command does and takes, and `autark8s-dev --version` prints the package's version (an unstamped source build prints `autark8s-dev devel (not a release)`). The flags come after the command's name, in any place among its arguments.

The package sets up Tab completion for bash, zsh and fish: commands, flags, fixed values and the names the engine holds. A shell that was already open has it after a new one is started. For manual or unpackaged setup, including PowerShell, `autark8s-dev completion bash|zsh|fish|powershell` prints the completion script.

- **bash** needs the `bash-completion` package, which the package recommends, so dnf and apt install it unless told to leave recommendations out.
- **zsh** on Fedora, AlmaLinux and Debian needs its completion system switched on, by this line in `~/.zshrc`:

  ```sh
  autoload -Uz compinit && compinit
  ```

With a cloud image and an SSH public key in `~/.ssh`, try:

```sh
autark8s-dev namespace create dev
autark8s-dev server create --image ~/images/debian-13-genericcloud-amd64.qcow2
```

- **Namespace.** Give `--namespace` or `-n`, set `AUTARK8S_DEV_NAMESPACE`, or let the command use the only namespace. With several, it lists the choices. Without a flag or variable, server, vSwitch and service lists still show all namespaces. Removal needs an explicit namespace where it takes one. A server or vSwitch ID works alone.
- **Server and vSwitch names.** Use a name wherever you give an ID. If several namespaces hold it, choose one with `-n`. For example, `vswitch attach private web` looks for `web` in the namespace of `private`. Removal by name always needs the flag, as in `server rm web -n dev`. A word shaped like an ID, such as `srv-7f3a` or `vsw-91c2`, always means an ID, even after removal. For a resource with such a name or no name, use its ID from `server ls` or `vswitch ls`. Each command looks up names afresh.
- **Server.** With neither name nor address, the name is `server`. Repeat the command to start that same server again or give `--name` for another. The engine chooses a free address. The default description is an Intel Core i5-9600K, 8 GiB of memory and a 64 GiB SSD. A new server grants root access to the keys in `~/.ssh/*.pub` except `*-cert.pub`, unless you choose keys with `--ssh-key`. Repeating the order without `--ssh-key` keeps the original keys.
- **Offers.** `autark8s-dev server offers` shows which sample drives this workstation's QEMU supports. Use the default `single` to set up a host or `cluster` for the quickstart’s control plane and worker (32 GiB of memory and a 120 GiB SATA SSD). `sata-pair` and `nvme-pair` each give you two matching drives for a mirror you configure yourself. Use `--offer sata-pair` to order one, or save `autark8s-dev server offers sata-pair --json > server.json`, edit the file and give `--description server.json` instead.
- **Login.** The command waits up to four minutes for an SSH greeting, then prints the login command. A timeout leaves the server in place and exits 1. Both `--no-wait` and `--json` skip the wait.
- **Download.** Give `--image` an HTTPS URL to download the image. Pin a URL or file with `--image-checksum` and its SHA-256 or SHA-512 digest in hexadecimal. A download without a verifiable end needs a pin. A pinned URL uses a verified cache hit without contacting the site. Otherwise the command checks for changes and reports when it uses a cached image offline. Local files are checked in place. A changed image needs another server name.
- **Cache.** Downloads are stored by content under `$XDG_CACHE_HOME/autark8s-dev/images` (normally `~/.cache/autark8s-dev/images`). Old versions stay there for concurrent orders. You can empty this directory when no order is in progress.

```sh
autark8s-dev --version
autark8s-dev help [<command>]
autark8s-dev completion bash|zsh|fish|powershell
autark8s-dev status [--namespace <name>]
autark8s-dev namespace create <name> [--gateway <address/prefix> ...] [--json]
autark8s-dev namespace ls [--json]
autark8s-dev namespace up <name> [--json]
autark8s-dev namespace rm <name> [--yes] [--json]

autark8s-dev server offers [<name>] [--json]
autark8s-dev server create [--namespace <name>] [--name <name>] --image <path-or-https-url> [--image-checksum <hex>] \
  [--offer <name> | --description <file>] [--address <address>] [--ssh-key <public key file> ...] [--resolver <address>] [--no-wait] [--json]
autark8s-dev server ls [--namespace <name>] [--json]
autark8s-dev server show <name-or-id> [--namespace <name>] [--json]
autark8s-dev server logs <name-or-id> [--namespace <name>] [-f]
autark8s-dev server ssh <name-or-id> [--namespace <name>] [-- <command> ...]
autark8s-dev server stop <name-or-id> [--namespace <name>] [--json]
autark8s-dev server start <name-or-id> [--namespace <name>] [--json]
autark8s-dev server reset <name-or-id> [--namespace <name>] [--json]
autark8s-dev server rm <name-or-id> [--namespace <name>] [--yes] [--json]

autark8s-dev vswitch create [--namespace <name>] [--name <name>] --vlan <ID> --gateway <address/prefix> [--gateway ...] [--json]
autark8s-dev vswitch ls [--namespace <name>] [--json]
autark8s-dev vswitch show <name-or-id> [--namespace <name>] [--json]
autark8s-dev vswitch attach <name-or-id> <server-name-or-id> [--namespace <name>] [--json]
autark8s-dev vswitch detach <name-or-id> <server-name-or-id> [--namespace <name>] [--json]
autark8s-dev vswitch rm <name-or-id> [--namespace <name>] [--json]

autark8s-dev service ls [--namespace <name>] [--json]
autark8s-dev service env s3 [--namespace <name>]
autark8s-dev service show dns|git|acme|s3|registry|oidc [--namespace <name>] [--json]
autark8s-dev service logs dns|git|acme|s3|registry|oidc [--namespace <name>] [-f]
autark8s-dev service stop dns|git|acme|s3|registry|oidc [--namespace <name>] [--json]
autark8s-dev service start dns|git|acme|s3|registry|oidc [--namespace <name>] [--json]
autark8s-dev service rm git|acme|s3|registry|oidc --namespace <name> [--yes] [--json]

autark8s-dev zone add <zone> [--namespace <name>] [--json]
autark8s-dev zone ls [--namespace <name>] [--json]
autark8s-dev zone rm <zone> --namespace <name> [--yes] [--json]

autark8s-dev record add <name> <address> [--namespace <name>] [--json]
autark8s-dev record ls [--namespace <name>] [--json]
autark8s-dev record rm <name> --namespace <name> [--json]

autark8s-dev repo add <name> [--namespace <name>] [--json]
autark8s-dev repo ls [--namespace <name>] [--json]
autark8s-dev repo rm <name> --namespace <name> [--yes] [--json]

autark8s-dev git-key add <name> [--namespace <name>] --key <public key file> --access read|write [--json]
autark8s-dev git-key ls [--namespace <name>] [--json]
autark8s-dev git-key rm <name> --namespace <name> [--json]

autark8s-dev bucket add <name> [--namespace <name>] [--object-lock] [--json]
autark8s-dev bucket set <name> [--namespace <name>] --versioning on|suspended [--json]
autark8s-dev bucket ls [--namespace <name>] [--json]
autark8s-dev bucket rm <name> --namespace <name> [--json]

autark8s-dev user add <name> [--namespace <name>] [--role <role> ...] [--email <address>] [--json]
autark8s-dev user ls [--namespace <name>] [--json]
autark8s-dev user rm <name> --namespace <name> [--json]

autark8s-dev ca show [--json]
autark8s-dev ca rm [--json]
```

And a Git service, a repository pushed to it, and a key a cluster's Flux reads it with:

```sh
autark8s-dev service start git --namespace dev
autark8s-dev repo add app --namespace dev
autark8s-dev git-key add me --namespace dev --key ~/.ssh/id_ed25519.pub --access write
autark8s-dev git-key add flux --namespace dev --key flux.pub --access read
autark8s-dev service show git --namespace dev --json | jq -r .known_hosts >>~/.ssh/known_hosts
git remote add dev ssh://git@198.51.100.1:2222/app.git
git push dev main
```

And a record in the namespace's suffix, which is its first zone, and its name resolved from the workstation and from a server:

```sh
zone=$(autark8s-dev zone ls --namespace dev | head -n 1)
autark8s-dev record add web 198.51.100.10 --namespace dev
autark8s-dev record ls --namespace dev
resolvectl query "web.$zone"
ssh root@198.51.100.10 getent hosts "web.$zone"
autark8s-dev record rm web --namespace dev
```

And a zone of its own for a cluster, `lab.dev.u<uid>.autark8s.internal`:

```sh
autark8s-dev zone add lab --namespace dev
```

And an ACME service, and the two settings its clients take:

```sh
autark8s-dev service start acme --namespace dev
autark8s-dev service show acme --namespace dev --json | jq -r .directory
autark8s-dev service show acme --namespace dev --json | jq -r .root >root.pem
```

And an S3 service with a bucket, read with the AWS CLI:

```sh
autark8s-dev service start s3 --namespace dev
autark8s-dev bucket add state --namespace dev
autark8s-dev bucket set state --namespace dev --versioning on
settings=$(autark8s-dev service env s3 --namespace dev) && eval "$settings"
aws s3 ls s3://state
```

In a script, use `settings=$(autark8s-dev service env s3 --namespace dev) || exit 1` before `eval "$settings"` so a failure stops the script even when `set -e` would let it continue.
The exports clear `AWS_SESSION_TOKEN`, `AWS_PROFILE` and `AWS_ENDPOINT_URL_S3`, and set `AWS_ENDPOINT_URL`, `AWS_REGION` (`us-east-1`), `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_CA_BUNDLE`. If S3 is not running, the command warns on standard error and still prints the exports. Use a fresh shell to get your usual profile back.
For Node.js, run `export NODE_EXTRA_CA_CERTS="$AWS_CA_BUNDLE"` before starting the program.

And a registry, with an image pulled through its mirror:

```sh
autark8s-dev service start registry --namespace dev
podman pull registry.dev.u$UID.autark8s.internal:5000/registry.k8s.io/pause:3.10
autark8s-dev service show registry --namespace dev --json | jq .credential
```

And an OIDC service with an admin, a developer and a user with no role:

```sh
autark8s-dev service start oidc --namespace dev
autark8s-dev user add alice --namespace dev --role admin --email alice@example.com
autark8s-dev user add bob --namespace dev --role developer --email bob@example.com
autark8s-dev user add carol --namespace dev
curl "$(autark8s-dev service show oidc --namespace dev --json | jq -r .issuer)/.well-known/openid-configuration"
```

For example, a server with an NVMe drive for the image and an HDD beside it, described in `web-1.json`:

```json
{
  "cpu": "Intel Core i7-6700",
  "memory_gib": 16,
  "drives": [
    { "type": "nvme", "capacity_gib": 512 },
    { "type": "hdd", "capacity_gib": 4000 }
  ]
}
```

```sh
autark8s-dev server create --namespace dev --name web-1 --image ~/images/debian-13-genericcloud-amd64.qcow2 \
  --description web-1.json --address 198.51.100.10 --ssh-key ~/.ssh/id_ed25519.pub
ssh root@198.51.100.10
```

In an autark8s project, the host's file then takes its hardware from the server, as from any provider's: `autark8s host add <name> --address 198.51.100.10 --region <region> --read-hardware`. It reads only your own `known_hosts`, so log in once with `ssh root@198.51.100.10` first; `server ssh` does not add the key there.

And a vSwitch it is attached to, which the guest then tags itself on its uplink. The uplink's name depends on the image and on the server's drives, because QEMU puts each NVMe drive on a PCI slot before the NIC: on Debian 13's generic cloud image it is `enp0s1` with no NVMe drive, `enp0s2` with one and `enp0s3` with two. The guest finds it by the server's MAC address, which `server show` prints:

```sh
autark8s-dev vswitch create --namespace dev --name private --vlan 4000 --gateway 10.10.0.1/24
autark8s-dev vswitch attach private web-1 -n dev
ssh root@198.51.100.10 'dev=$(grep -lx 02:00:00:00:00:01 /sys/class/net/*/address | cut -d/ -f5) && ip link add link "$dev" name vsw type vlan id 4000 && ip address add 10.10.0.10/24 dev vsw && ip link set vsw up'
```

- **Before removing data**, `namespace rm`, `server rm`, `service rm`, `repo rm` and `zone rm` list what goes with it and ask when standard input and standard error are terminals. Only `y` or `yes` confirms. Use `--yes` to skip the question. A script started from a terminal inherits it unless you redirect input or standard error. Only an empty namespace goes without a question. Any server, vSwitch, extra zone, added DNS address or optional service counts, even stopped.
- **Keep other writers out during removal.** The command checks the list again after a yes. Changes after a check, replacement under the same name and writes inside a service can go unseen. Even an absent target gets a DELETE to finish interrupted removals, except `server rm` and `vswitch rm` by name (or by ID with `-n`), which stop at lookup without sending `DELETE` when the target is not found. A target created between the check and DELETE can be removed. Git lists recorded repositories only, and stopped S3 cannot list buckets. If the engine cannot read servers, services, repositories, zones or users, the command stops. If S3 buckets, vSwitches or DNS records cannot be listed, the question warns you and omits those names. Removing a service deletes everything it holds, including unlisted data.
- **An absent target** on an `rm` command still gives exit status 0 and a notice on standard error; `vswitch detach` of a server that is not attached exits 0 without a notice; a vSwitch or server that does not exist is an error.
- `status` shows the namespace's network state, the SSH command for each running server and the endpoint of each service. It shows how to start a stopped server or read the log (`server logs` or `service logs`) after a failure.
- `namespace ls` prints a table of each namespace's name, gateways, suffix and status: `up`, `down` (its network or its link is gone) or `creating`. `namespace up` and a repeated `namespace create` exit 0 and print `warning:` lines to stderr (`warnings` in JSON with `--json`) for any optional service whose start failed.
- `server logs web-1 -n dev` prints the last 100 lines of the server's serial console. If the VM failed, the command first shows its journal, since the console may still show an earlier boot. It does the same for a server that failed and now reads as stopped, such as after a reboot or `server stop`; reading the journal after a reboot needs persistent journaling, and AlmaLinux keeps the `--user` journal in memory by default (see the AlmaLinux steps under [Install it](#install-it)). A server that you stopped while it ran, or that shut down by itself, shows only its console. In the console, the line `--- autark8s-dev: <id> starts at <time> ---` begins each start; a reset in place adds none. The command only reads: for a running server it then says on standard error, unless `-f` follows, how to log in with SSH and that `journalctl` there shows the system's own log. `service logs dns --namespace dev` prints the last 100 journal entries of the DNS service, even after it fails or stops. Use the same command with another service kind for its log. Add `-f` to follow either until Ctrl+C. Both print text only. Each server and service unit labels its journal lines with its unit name (`SyslogIdentifier=<unit>`). The command reads your own journal or console file, and drops terminal control sequences, such as a guest's colour codes, and every other control character. **Logs can contain secrets.** Check the output before sharing it.
- `server ls` prints a table of each server's ID, name, namespace, address, hardware in short, and status: the VM's state, or `creating` or `removing`. `server show` prints every field of one server, with its unit, uplink, files, console and vSwitches, and the MAC address and serials the engine made: the guest finds its uplink by the one, and its drives' names end in the others.
- `server ssh web-1 -n dev` logs in to a running server as root with your own `ssh`, or runs what follows `--` there, and exits with its status. The first login trusts the server's key and remembers it with the server; after that, a key you trust in your own `known_hosts` is accepted too. When the server isn't running, or its namespace's network is down, it names the next command.
- `vswitch ls` prints a table of each vSwitch's ID, name, namespace, VLAN ID, gateways, attached servers and state. `vswitch show` prints one in full, with the ID, name and address of each server attached to it.
- `service ls` prints a table of each service's namespace, kind, status, address and zones. `service show` prints one in full: its address and port, for DNS its zones, key name, algorithm and secret, for Git its `known_hosts` line, for ACME its directory's URL and, last, the root, for S3 its endpoint, key pair and its certificate's end, for the registry its endpoint, user, password and its certificate's end, for OIDC its issuer's URL, its certificate's end and, last, the root, and its image, unit and files.
- `repo ls`, `repo add` and `repo rm` print a table of the namespace's repositories and their URLs; `git-key ls`, `git-key add` and `git-key rm` a table of its keys' names, access and fingerprints.
- `bucket ls`, `bucket add`, `bucket set` and `bucket rm` print a table of the namespace's buckets, their versioning and object lock.
- `user ls`, `user add` and `user rm` print a table of the namespace's users, their roles and email addresses.
- `zone ls`, `zone add` and `zone rm` print the namespace's zones, its suffix first, one to a line.
- `record add <name> <address>` adds an IPv4 address. Give the name relative to the suffix or in full. `record ls` prints full names and addresses. `record rm <name>` prints every address it removed. When there was none, it says so on standard error and exits 0.
- `ca show` prints the root in PEM, and with `--json` also its subject, fingerprint and end of validity, and the intermediate.
- `--ssh-key` reads a public key file; each line that is not empty or a comment is one key. A private key is refused.
- `--json` prints the engine's answer as it is, for scripts, and a failure as the engine's error body on stderr.
- It exits 0 when done, 1 when the request failed, with what to do next, and 2 when it was called wrongly.

## Build it from source

Build the package from your checkout and install it over the one you have, whatever its version. It needs rootless Podman or Docker, and no Go. On Fedora:

```sh
packaging/build-unit --local fedora 45 autark8s-dev
sudo dnf install ./packaging/autark8s-dev/build/local/fedora45/rpm/RPMS/x86_64/autark8s-dev-*.rpm
```

On AlmaLinux:

```sh
packaging/build-unit --local alma 10 autark8s-dev
sudo dnf install ./packaging/autark8s-dev/build/local/alma10/rpm/RPMS/x86_64/autark8s-dev-*.rpm
```

On Debian or Ubuntu:

```sh
. /etc/os-release
packaging/build-unit --local "$ID" "$VERSION_CODENAME" autark8s-dev
sudo apt install --allow-downgrades ./packaging/autark8s-dev/build/local/"$ID$VERSION_CODENAME"/deb/autark8s-dev_*.deb
```

`dnf upgrade` or `apt upgrade` replaces it once a version or release higher than the checkout's is published. `sudo dnf --refresh downgrade autark8s-dev`, or `sudo apt install --allow-downgrades autark8s-dev=<version>-<release>`, puts a published one back.

## Prove it on a workstation

Each part has a live proof, below. They run on the installed dev platform, as yourself, and install and remove none of it: put the build to prove in place first. One proof runs at a time on a workstation, whoever starts it, and `with-lock` keeps your build in place from its install to the proof's end:

```sh
dev-platform/tests/with-lock bash -c 'sudo dnf install ./packaging/autark8s-dev/build/local/fedora45/rpm/RPMS/x86_64/autark8s-dev-*.rpm && dev-platform/tests/net-live/run'
```

They run on Fedora, AlmaLinux, Debian and Ubuntu, with the package of each. Where QEMU has no NVMe drives, as on AlmaLinux, their servers have an SSD in its place.

- **Each says first which package it runs on,** and refuses when none is installed, when you are not in the group, when what it would make exists already, or while another proof holds the lock, which it names.
- **At its end it removes the namespaces it made, and its root from the trust store,** and nothing else.
- **`engine-live` runs on your own engine and record.** The proofs of the CA and the services run an engine of their own, with its record in `.cache/<proof>` and started with `sg autark8s-dev`; the services' stop yours while they run.
- **Each one's header lists its checks,** and what it does not try.

### Proof of the network daemon

The Go tests run the daemon against a workstation in memory, and its `ip` commands in a private network namespace. They do not reach systemd-resolved, udev or a second user. This does:

```sh
dev-platform/tests/net-live/run
```

It calls `sudo` to restart the daemon, to act as a second user (a numeric ID with no account), and to apply the workstation's own sysctl files again. It makes network namespaces of both users, has the daemon make a link to each, and checks what each link leads to and everything the daemon must refuse, a network namespace of another user's and one of root's among them. It ends a network namespace and checks that its link went with it, and removes everything it made.

### Proof of the engine

The Go tests run the engine against a fake network daemon, on a real record in a temporary folder. This runs it with the real network daemon and the CLI:

```sh
dev-platform/tests/engine-live/run
```

When your systemd user session is in the group, the engine's socket starts it. When it is not, as just after joining, the proof starts the engine itself with `sg autark8s-dev` on the same socket, and its result says that the run does not prove socket activation with the group. It creates two namespaces, removes one, restarts the engine, makes the other's network again after killing what holds it, then creates servers from a real image, reaches each over SSH and checks what it shows, checks that one reaches the internet and no port of the workstation, hangs one and resets it twice, stops and starts it, and makes its network again under it. It makes a vSwitch in each namespace on the same VLAN ID, attaches servers that tag the VLAN themselves, checks who reaches whom on it and that the two namespaces' VLANs are apart, checks that a server not attached reaches an address on the VLAN through the gateway but not on the VLAN itself, detaches and attaches one while it runs, stops and starts one, removes a vSwitch and a server, stops a server that shuts down slowly behind two that ignore the power button, and removes everything it made. Along the way it checks each namespace's DNS service: the suffix and a zone under it resolved from the workstation and from servers through their gateway, signed and unsigned updates and zone transfers, the two namespaces kept apart, the service through an engine restart, a stop and a start and its network made again, and nothing of it left after removal. It pulls the DNS service's image first when it is missing, then runs the engine with its proxy set to a closed port, so every namespace is created without the registry. The image is the path in `SERVER_IMAGE`; without it, the run fetches Debian 13's generic cloud image into `.cache/host-vm/engine-live` (or under `$HOST_VM_CACHE`) and checks it against Debian's published SHA-512 sums. It refuses to run while you have a namespace. `--br-netfilter` runs it with the kernel module `br_netfilter` loaded, as Kubernetes tools do.

### Proof of the CA

The Go tests check the rule, the network daemon against a trust store in memory and in a temporary folder, and the engine against a fake network daemon. This proves it on the workstation's own trust store, with the real network daemon, an engine and the CLI:

```sh
dev-platform/tests/ca-live/run
```

It calls `sudo` to send requests as a second user (a numeric ID with no account), and to take a root out of the store behind the engine. Its engine's socket is in a temporary folder. It writes into the workstation's trust store only roots the network daemon made, and removes every one it added, also when it is cut off; its result compares the store's anchors, bundles and Java keystore with those before it. It makes no network. It asks Java too, by default SDKMAN's (`CA_JAVA` names another), with a scratch trust store of the root alone. It refuses to run while you have a root in the store. Another user's root stays; one added or removed while it runs shows as a difference in its result.

Debian's and Ubuntu's store, the spike's other clients (OpenTofu, git, Python, Podman) and each distribution's own JDK are proven in rootless Podman containers of `fedora:latest`, `debian:stable` and `ubuntu:latest`, with the network daemon's own code:

```sh
dev-platform/tests/ca-live/containers
```

It changes nothing on the workstation, and removes the images it pulled. Both proofs also have OpenSSL, GnuTLS, Go, Java and, on Fedora, NSS verify leaves of the intermediate for other names and purposes, and list each gap above that they meet as a finding, not a failure.

### Proof of the registry

The Go tests run the engine against a stand-in for zot. This proves it on a workstation, with the real network daemon, zot, step-ca, BIND and the CLI:

```sh
dev-platform/tests/registry-live/run
```

It needs oras, flux and cosign, the platform's release tag in this clone, and the public registries. It makes two namespaces and a server, pushes the platform's artifacts as a release does and pulls them without a credential, pulls a small image through each mirror, again with nothing outside in reach, tries what must be refused, also as another user of the workstation, pulls over a slowed network, has zot drop what its rules say with the times shortened, restarts the service, and removes everything, the root in the trust store included. The server's image is the one `engine-live` takes.

### Proof of the S3 service

The Go tests run the engine against a stand-in for RustFS. This proves it on a workstation, with the real network daemon, RustFS, step-ca, BIND and the CLI:

```sh
dev-platform/tests/s3-live/run
```

It needs OpenTofu and uv, which fetches the AWS CLI. It makes two namespaces and a server, reaches buckets by path and by name with curl, a Go program, the AWS CLI and OpenTofu, tries versioning, object lock and what must be refused, has another user ID of the workstation try the service's address, port, files and process, restarts the service, and removes everything, the root in the trust store included. The server's image is the one `engine-live` takes.

### Proof of the OIDC service

The Go tests run the engine against a stand-in for mock-oauth2-server. This proves it on a workstation, with the real network daemon, mock-oauth2-server, step-ca, BIND and the CLI:

```sh
dev-platform/tests/oidc-live/run
```

The proof needs a user systemd session. It builds the [Go driver](../tests/oidc-live/) once and runs it in a fresh scope. On failure the last line names a private log folder under `$XDG_STATE_HOME/autark8s/tests/oidc-live` (by default `~/.local/state/autark8s/tests/oidc-live`). Keep these logs on the workstation. The next failure keeps the newest three. A successful run deletes its logs.

It makes two namespaces and a server, signs three users in by the code flow with PKCE, with a program playing the browser, and holds each token to its claims, the key set and the engine's own key. It tries what the issuer refuses, has another user ID of the workstation try the service's port, files and process, restarts the service, and removes everything, the root in the trust store included. The server's image is the one `engine-live` takes.

### Proof of the ACME service

The Go tests run the engine against a stand-in for step-ca, and its ACME client against a small ACME server and DNS server of their own. This proves it on a workstation, with the real network daemon, step-ca, BIND and the CLI:

```sh
dev-platform/tests/acme-live/run
```

It makes two namespaces and a server, gets certificates with an ACME client and with the engine's own code, has curl and a Go program accept them through the system trust store alone, tries what must be refused, has another user ID of the workstation try to answer the ACME service's lookups, to receive what is sent to the DNS service and to enter the network, restarts each service, stops the network daemon for a moment, which every user of the workstation shares, and removes everything, the root in the trust store included. The server's image is the one `engine-live` takes.
