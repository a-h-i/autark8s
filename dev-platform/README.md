# The dev platform

Runs an autark8s project on a workstation, with local VMs as its hosts. It is one Go module, apart from the `autark8s` CLI in `cli/`, which does not import it.

Three parts exist:

- **The network daemon, `autark8s-dev-netd`,** the one part that runs as root: it makes a namespace's network, and makes each user's root CA, which it puts in the workstation's system trust store and keeps no key of.
- **The engine, `autark8s-dev-engined`,** run as the user: it keeps the record of the user's namespaces, servers, vSwitches, services and CA, asks the network daemon for their networks, uplinks and root, and has systemd run each server's VM and each service's container.
- **The CLI, `autark8s-dev`,** which operates the engine.

## Run its tests

```sh
cd dev-platform
go test ./...
go vet ./...
```

`mise run test-go` and `mise run lint-go` run the same, with the pre-push hook and CI.

## Layout

```text
dev-platform/
├── protocol/                    the wire types every component shares, and the socket transport both clients hold: JSON over HTTP on a Unix domain socket
├── cmd/autark8s-dev-netd/       the network daemon's command: takes the socket from systemd, serves, exits when idle
├── cmd/autark8s-dev-engined/    the engine's command: takes the socket from systemd, opens the record, serves, exits when idle
├── cmd/autark8s-dev/            the CLI: a thin client of the engine's protocol
├── internal/serve/              the activated socket, the idle exit, the routes as JSON with a timeout each, the error envelope
├── internal/rootca/             the one rule for a user's CAs: the network daemon makes a root and the engine's intermediate with it, the engine checks them and makes each ACME service's CA with it
├── internal/netd/               what the network daemon does
│   ├── server.go                the fifteen requests as HTTP, the caller's user from the socket
│   ├── manager.go               each request, held to its limit
│   ├── ownership.go             what an interface is to the caller: missing, left over, theirs, another user's, not the daemon's
│   ├── limits.go                the limits: numbers, address ranges, a namespace's name
│   ├── system.go                the workstation, as an interface
│   ├── linux.go                 the workstation through its own tools
│   └── trust.go                 the caller's root, made for the engine's key, in the system trust store: Fedora's, or Debian's and Ubuntu's
├── internal/engine/             what the engine does
│   ├── server.go                the engine's requests as HTTP
│   ├── engine.go                each request: the record first, then the network daemon
│   ├── store.go                 the record in SQLite, and its schema's migrations
│   ├── servers.go               each server request: the record, the server's files, its uplink, its VM
│   ├── vswitches.go             each vSwitch request, and attaching and detaching servers
│   ├── git.go                   the Git service: Soft Serve's container, its keys, and its sync with the record over SSH
│   ├── acme.go                  the ACME service: step-ca's container, its CA and configuration, and the certificates the engine gets from it
│   ├── acmeclient.go            the engine's ACME client, which proves a name with DNS-01
│   ├── rfc2136.go               the signed DNS updates: a challenge's record, and the S3 and OIDC services' names
│   ├── s3.go                    the S3 service: RustFS's container, its names, key pair and certificate, and the bucket requests
│   ├── s3client.go              the engine's S3 client, for the few requests the bucket requests need
│   ├── oidc.go                  the OIDC service: mock-oauth2-server's container, its name, signing key, keystore and configuration, and the user requests
│   ├── oidcclient.go            the engine's check that an OIDC service answers and signs with its key
│   ├── ca.go                    the user's CA: the engine's own key, and the intermediate and root the network daemon made for it
│   ├── machine.go               the VMs as transient user units of systemd, QMP, qemu-img, OVMF and QEMU's arguments
│   ├── seed.go                  the seed drive cloud-init reads: an ISO 9660 file system the engine writes itself
│   ├── kernel.go                the workstation's networks, read without root
│   └── netdaemon.go             the network daemon's failures, as what to do next
├── systemd/                     the network daemon's system units, and the engine's user units
└── tests/
    ├── lib/                     what the live proofs share: the network daemon installed and removed, the lock, the servers' image
    ├── net-live/                the network daemon's proof on a real workstation
    ├── engine-live/             the engine's and the CLI's proof on a real workstation
    ├── acme-live/               the ACME service's proof on a real Fedora workstation
    ├── s3-live/                 the S3 service's proof on a real Fedora workstation
    ├── oidc-live/               the OIDC service's proof on a real Fedora workstation
    └── ca-live/                 the CA's proof on a real Fedora workstation, and in Fedora, Debian and Ubuntu containers
```

## The network daemon

`autark8s-dev-netd` is the only part of the dev platform that runs as root. It makes the network a project's host VMs sit on: one bridge that plays the provider's network, a tap per host, and a VLAN interface per vSwitch. It also makes each user's root CA and puts it in the workstation's system trust store.

- **systemd owns its socket,** `/run/autark8s-dev/net.sock`, open to the group `autark8s-dev`. A request starts the daemon; it exits 5 seconds after its last connection closes.
- **It takes fifteen requests and nothing else.** A request names numbers, addresses, a namespace's name and one public key, never an interface, a file, a command or an argument.
- **It keeps no state of its own.** What exists is what the kernel and the trust store hold, so nothing is lost when the daemon exits and nothing goes stale.
- **Every request can be repeated.** A repeated request finds what the first one made, and puts back what is missing.
- **A request runs to its end, or to its 1 minute timeout, whether or not the caller stays.**
- **A network belongs to the user who made it.** Every other request on it is refused to anyone else but root.

### The requests

| Request                   | Method and path                                                 | Body                                                 | Limit                                                                                                                                                                                                                                                                                                                                        |
| ------------------------- | --------------------------------------------------------------- | ---------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Create a network          | `PUT /v1/networks/{network}`                                    | `{"gateways":["198.51.100.1/24"]}`                   | `network` is 0 to 99. Each gateway is in a private or documentation range and overlaps no route the workstation has. A network that exists belongs to the caller                                                                                                                                                                             |
| Create a host's uplink    | `PUT /v1/networks/{network}/uplinks/{host}`                     | none                                                 | `host` is 0 to 999. Only on a network of the caller. The tap belongs to the caller                                                                                                                                                                                                                                                           |
| Create a vSwitch          | `PUT /v1/networks/{network}/vswitches/{vlan}`                   | `{"gateways":["192.0.2.1/29"]}`                      | `vlan` is 4000 to 4091. Only on a network of the caller. Gateways as for a network                                                                                                                                                                                                                                                           |
| Attach a host             | `PUT /v1/networks/{network}/vswitches/{vlan}/uplinks/{host}`    | none                                                 | Only a tap and a vSwitch of a network of the caller                                                                                                                                                                                                                                                                                          |
| Detach a host             | `DELETE /v1/networks/{network}/vswitches/{vlan}/uplinks/{host}` | none                                                 | As for attaching                                                                                                                                                                                                                                                                                                                             |
| Route a namespace's names | `PUT /v1/networks/{network}/names`                              | `{"namespace":"dev","resolver":"198.51.100.1:5354"}` | Only on a network of the caller. `namespace` is one label: 1 to 63 lower-case letters, digits and hyphens. The daemon routes `<namespace>.u<uid>.autark8s.internal`, with the UID of the network's owner, and answers it as `suffix`. The resolver's address is one the network's bridge holds. One suffix per network: a repeat replaces it |
| Stop routing them         | `DELETE /v1/networks/{network}/names`                           | none                                                 | Only on a network of the caller                                                                                                                                                                                                                                                                                                              |
| Redirect DNS              | `PUT /v1/networks/{network}/dns-redirect`                       | `{"to":"198.51.100.1:10053"}`                        | Only on a network of the caller. The address is one the network's bridge holds, the port 1024 or above. DNS to that address's port 53, TCP and UDP, arriving on the bridge or its VLAN interfaces, goes to the port. One per network: a repeat replaces it                                                                                   |
| Remove the DNS redirect   | `DELETE /v1/networks/{network}/dns-redirect`                    | none                                                 | Only on a network of the caller, or one whose bridge is gone or half made                                                                                                                                                                                                                                                                    |
| Remove a host's uplink    | `DELETE /v1/networks/{network}/uplinks/{host}`                  | none                                                 | Only a tap the daemon made on a network of the caller, and the caller's own unless they are root. Refused while a VM holds the tap open                                                                                                                                                                                                      |
| Remove a vSwitch          | `DELETE /v1/networks/{network}/vswitches/{vlan}`                | none                                                 | Only a VLAN interface the daemon made on a network of the caller. Every host is detached from it first                                                                                                                                                                                                                                       |
| Remove a network          | `DELETE /v1/networks/{network}`                                 | none                                                 | Only a network of the caller, and only what the daemon made for it                                                                                                                                                                                                                                                                           |
| Make the caller's root    | `PUT /v1/trusted-root`                                          | `{"public_key":"<DER, base64>"}`                     | An ECDSA P-256 public key, the engine's (the rule, below). The daemon makes a new root for the caller, in place of the caller's last one, signs an intermediate for the key, and puts the root in the store. Answers `{"uid":1000,"sha256":"…","root":"<DER>","intermediate":"<DER>"}`                                                       |
| Read the caller's root    | `GET /v1/trusted-root`                                          | none                                                 | Answers `{"uid":1000,"sha256":"…"}`, or `not_found` when the store holds no root of the caller                                                                                                                                                                                                                                               |
| Untrust the caller's root | `DELETE /v1/trusted-root`                                       | none                                                 | Only the caller's root                                                                                                                                                                                                                                                                                                                       |

- **Names come from the numbers.** Network 0 is the bridge `a8s0`, host 1's uplink is the tap `a8s0-h1`, vSwitch 4000 is `a8s0.4000`, the network's nftables table is `autark8s_dev_0`, and its DNS redirect's is `autark8s_dev_0_dns`.
- **The caller is who the kernel says is at the other end of the socket.** A request cannot name a user.
- **A route that covers everything is not an overlap:** a default route, or the `0.0.0.0/1` and `128.0.0.0/1` a VPN replaces it with. An address the workstation holds is one, with or without a subnet route.
- **A caller has 15 seconds to send a request,** and 32 connections are served at once; one more is closed.
- **A repeated create of a network or a vSwitch sets its gateways to the list.** It adds the new ones and removes the missing ones, and the network's rules follow. Each new one is held to the limits of a create, and may overlap only a route of a gateway it replaces. A network keeps the gateway its names' resolver is on, and the one its DNS is redirected to: stop routing the names or remove the redirect first. A network made new, its bridge gone or half made, starts with no redirect. The daemon knows nothing of the hosts' addresses, so it does not refuse a removal on their account. The rules stop allowing a removed range before its address goes, and allow an added one only once its address is there, so a change cut off at any step allows no range the network does not hold.
- **A removal touches only what it names,** and leaves the rest of the network working. Repeated, it answers 204 again. A detach or a removal whose network, vSwitch or tap does not exist answers 204: there is nothing left to take.
- **A tap a VM holds open is not removed.** The kernel would delete it, and QEMU would then read and write nothing but `EBADFD`: the VM keeps running with a dead network card. The daemon tells it by the tap's carrier, which is on while a process holds the tap and the tap is up. A held tap that root set down has no carrier, so it is removed; only root can set it down, and only the caller's own VM loses its card. Removing the network removes a held tap all the same.
- **The private ranges** are `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16`. **The documentation ranges** are `192.0.2.0/24`, `198.51.100.0/24` and `203.0.113.0/24`. IPv4 only. **A gateway's prefix** is `/20` to `/30`, for a network and for a vSwitch.
- **The types and a client** are in the package `protocol`.

#### The rule for a root and its intermediate

The member sends a public key and nothing else. The daemon makes the root itself, with the rule in `internal/rootca`, which the engine also checks what it receives with. Every user of the workstation trusts what the root signs, so the rule holds the root and the intermediate to the names of the caller's own namespaces, and leaves no key of the root:

- **The key is one ECDSA P-256 public key,** as a DER SubjectPublicKeyInfo and nothing after it. Bytes that are not one key, PEM, or a trailing byte is `invalid`; an RSA, Ed25519 or other curve's key is `refused`. Nothing else is taken from the member, so no certificate a member wrote is ever judged or trusted.
- **The root's key never leaves the daemon's memory.** The daemon makes it for the request, signs the root and the one intermediate with it, and drops it before it answers: it is a local of `rootca.Issue`, which answers only the two certificates, and the daemon encodes and writes no key. The store then holds a root that nothing more can be signed under, but by the intermediate's key, which only the engine holds.
- **Both are CAs for server authentication only,** with an ECDSA P-256 key: their extended key usage is that one purpose. Go, GnuTLS and NSS then refuse a certificate under them for a client, email or code signing, and OpenSSL for a client or email; Fedora's store keeps the root out of its email and code-signing bundles.
- **Both carry one name constraint, critical:** DNS names that are `u<uid>.autark8s.internal` or under it, with the caller's UID, email addresses and URIs only at hosts under it, and no address: every IPv4 and IPv6 address is excluded, since a verifier may read a limit without a family's range as leaving that family open. Nothing else. So no user's root holds for another user's names. A subject cannot be limited: Go refuses every certificate under a CA that limits directory names. Java enforces the limit on the intermediate, though not on the root.
- **Path lengths:** the root's lets the intermediate and one CA below it sign; the intermediate's, one CA below it (a namespace's ACME service's), and no deeper. That one can sign no CA.
- **Both are valid for 10 years** from their making, in the same window. Nothing rotates them: `ca rm` and `ca show` make a new pair. What is signed below them is short-lived: an ACME service's CA lasts a year, and its certificates 30 days.
- **The subjects name the caller:** `O=autark8s-dev, CN=autark8s-dev root CA of uid <uid>`, and `CN=autark8s-dev CA of uid <uid>` for the intermediate.
- **Whose a root is** is in its file's name, `autark8s-dev-uid-<uid>`; the caller is the one the kernel names at the socket. No request names a user or a file, so a user can neither replace nor remove another's root.
- **One request on a user's root at a time:** a second, while one makes or removes it, is refused as `conflict`, and can be sent again.

### The answers

A request that succeeds answers 200 with what it made, or 204 with nothing. Any other answer carries `{"error":{"code":"…","message":"…"}}`:

| Code          | HTTP | Means                                                                                                                                                                                                        |
| ------------- | ---- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `invalid`     | 400  | The request is malformed                                                                                                                                                                                     |
| `refused`     | 403  | The request is outside a limit: a public range, a gateway wider than `/20`, a resolver the network's bridge does not hold, a bridge it did not make, a network of another user, a key the rule does not take |
| `not_found`   | 404  | The network, uplink, vSwitch or the caller's root does not exist                                                                                                                                             |
| `conflict`    | 409  | The workstation's state forbids it: an overlapping route, a name in use, another user's uplink, a tap a VM holds open, the gateway of the names' resolver, a request on the caller's root under way          |
| `unsupported` | 501  | The workstation's firewall is `ufw`, IPv4 forwarding is off, firewalld's zone `trusted` lacks `a8s+`, systemd-resolved does not answer, or the system trust store is not Fedora's, Debian's or Ubuntu's      |
| `internal`    | 500  | A step on the workstation failed; the message names the tool and what it printed                                                                                                                             |

### What it changes on the workstation

| For                 | It makes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A network           | A VLAN-aware bridge, up, with the gateways as its addresses                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| A host's uplink     | A tap on the bridge that the caller's user can open, so QEMU runs without root                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| A vSwitch           | A VLAN interface of the bridge with the gateways as its addresses. A tap carries the VLAN, tagged, only while its host is attached. Its subnets are public IPv4 subnets: the workstation routes them to and from the bridge, another vSwitch and anywhere else, as a provider does. A vSwitch has no IPv6 subnet yet. At layer 2 it is apart from the bridge and from every other vSwitch                                                                                                                                                                                                                                                                                                                                                   |
| Outbound traffic    | An nftables table of its own per network. It masquerades what the workstation routes from the network's subnets to anywhere else, TCP and UDP to source ports 1024-65535 so none leaves the workstation from a reserved port. It drops traffic that leaves its network with a source address outside the network's subnets: to the workstation, or routed to another interface. A second table, for IPv6, drops what the workstation routes out of the network. What stays within one network is not checked, whatever its source and family: what the bridge switches between its hosts, also where `br_netfilter` hands it to the firewall, and what the workstation routes from the bridge or a VLAN interface back onto the same bridge |
| Docker              | Four rules in IPv4's `DOCKER-USER` chain that accept what the bridge and its VLAN interfaces forward, and one in IPv6's that accepts what enters and leaves by the bridge itself: what it switches between its ports, which `br_netfilter` hands to it, and what is routed back onto it. Nothing in a family whose chain does not exist                                                                                                                                                                                                                                                                                                                                                                                                     |
| A namespace's names | The resolver and the namespace's suffix on the bridge, in systemd-resolved. Only names under the suffix go to the resolver                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| A trusted root      | The anchor `autark8s-dev-uid-<uid>`, in PEM, readable by every user: on Fedora `/etc/pki/ca-trust/source/anchors/autark8s-dev-uid-<uid>.pem`, then `update-ca-trust extract`; on Debian and Ubuntu `/usr/local/share/ca-certificates/autark8s-dev-uid-<uid>.crt`, then `update-ca-certificates --fresh`. A request to make a root writes the new root in place of the caller's last one and rebuilds the bundle; a removal rebuilds it when the anchor was there or the bundle still holds the user's root, so a removal cut off is finished by its repeat. Each checks the bundle after                                                                                                                                                    |

- **What marks an interface as the daemon's** is its name, its kind and its alias (`ip link show` prints it), and for a bridge VLAN filtering. Only root can set an alias. The daemon touches no interface without them, with the one exception below, and the engine counts a bridge as a user's network by the same rule.
- **The owner is in the alias.** A bridge's alias is `autark8s-dev network uid=1000`, and a tap's is `autark8s-dev uplink uid=1000`. A vSwitch belongs to its bridge's owner.
- **An interface it began and never marked is made again.** The daemon makes an interface and then marks it. One with a name of the daemon's, the right kind, on the network's bridge for a VLAN interface, no alias, no address and no port is what a daemon stopped between the two leaves: the next create request deletes it and makes it again, and removing the network removes it. Only root can make an interface.
- **A network's rules outlive its interfaces.** Every request that adds to a network first puts the network's tables back, and removing a network deletes its interfaces before its tables.
- **It talks to the workstation through its own tools,** each with a fixed list of arguments and no shell: `ip`, `bridge`, `nft`, `firewall-cmd`, `iptables`, `ip6tables`, `resolvectl`, `busctl`, `update-ca-trust` and `update-ca-certificates`. They are found in `/usr/sbin`, `/usr/bin`, `/sbin` and `/bin` only.
- **It tells the trust store by its tool and folder:** Fedora's when `update-ca-trust` and `/etc/pki/ca-trust/source/anchors` exist, Debian's and Ubuntu's when `update-ca-certificates` and `/usr/local/share/ca-certificates` do. With neither, or both, a root request is refused as `unsupported`, and nothing is changed.
- **It does not handle `ufw`.** On a workstation where `ufw` is enabled, creating a network is refused.
- **It puts no interface in a firewalld zone.** Installing it puts every interface named `a8s…` in the zone `trusted`. It refuses to create a network, an uplink or a vSwitch while a running firewalld lacks `a8s+` in that zone, now or after its next reload, or is older than 0.6.4, and says what to run.
- **It does not turn on IPv4 forwarding.** It reads `net.ipv4.ip_forward`, and refuses to create a network while it is 0. Docker and libvirt set it to 1.
- **It writes no file but the system trust store's.** Its unit lets it write only the trust store's folders: `/etc/pki/ca-trust` and `/etc/pki/tls/certs`, or `/usr/local/share/ca-certificates` and `/etc/ssl/certs`. So an `iptables` that is not built on nftables, which needs a lock file under `/run`, cannot add the Docker rules.
- **Any member of the group can have the workstation trust a root,** for every user of it: one the daemon makes, with no key left, whose one intermediate is for server authentication under the member's own names, `u<uid>.autark8s.internal`. What escapes that limit is under "What the limits do not hold" in the CA's section.
- **The hosts in the zone `trusted` reach every port of the workstation.**
- **A member of the group routes only names of their own,** for every user of the workstation, to a resolver on a network of their own. A request names no domain, so a member can ask for no name of another user's, of a company's network or of the internet.

## The engine

`autark8s-dev-engined` is a local provider of namespaces, servers, vSwitches and services, driven by `autark8s-dev` as Docker is driven by `docker`. It knows nothing of autark8s projects. Its services are DNS, Git, ACME, S3 and OIDC, and it holds the user's CA: its own key, and the intermediate and root the network daemon made for it.

- **It runs as the user,** never as root, as a unit of the user's systemd session.
- **systemd owns its socket,** `$XDG_RUNTIME_DIR/autark8s-dev/engine.sock`, open to the user alone (mode 0600). A request starts the engine; it exits 30 seconds after its last connection closes.
- **Its record is SQLite,** in `$XDG_STATE_HOME/autark8s-dev/engine.db`, by default `~/.local/state/autark8s-dev/engine.db`. The record carries its schema's version, and an engine brings an older record to its own version when it opens it. It refuses a record of a newer version. The folder is the user's alone (mode 0700), and one engine at a time holds the record: another one started on it exits, saying so.
- **A namespace is one network of the network daemon.** The engine picks the network's number, 0 to 99: the lowest that no namespace of the record holds and that has no bridge on the workstation. When another user's network takes the number first, it moves to the next.
- **Changes run one at a time,** each to its end or its 75 second timeout, whether or not the caller stays. Each is safe to repeat.

### Namespaces

- **A name** is 1 to 32 lower-case letters, digits and hyphens. It starts with a letter, and does not end with a hyphen.
- **Every name of a namespace is under its suffix,** `<namespace>.u<uid>.autark8s.internal`, such as `dev.u1000.autark8s.internal`: `namespace ls` shows it. The UID keeps two users' names apart, and the namespace's name two namespaces'. A project in a namespace takes its domain from it.
- **A namespace from a build whose names were not under a suffix** is listed as `creating`. `namespace up` brings it up under its suffix, with its servers, services, buckets, repositories and keys, and without its zones and their records. The user's CA from then is replaced by the next `ca show`, or by the next start of an ACME or S3 service.
- **Gateways** are given as the network daemon takes them, such as `198.51.100.1/24`: 1 to 16, IPv4, each `/20` or longer, apart from each other. The network daemon also holds each to a private or documentation range that overlaps no route of the workstation's.
- **A namespace that will hold a cluster takes a documentation range.** A host's firewall lets a cluster's nodes out only to addresses outside the private ranges, so in a private range the nodes cannot reach the namespace's services on its gateway, its DNS service among them. A private range is fine for a namespace of hosts alone.
- **Two namespaces never share a range, nor a namespace and a vSwitch.** The workstation routes them all. The engine refuses the second, and names the namespace or vSwitch that holds the range.
- **Create records the namespace, then makes its network, then starts its DNS service.** When the service cannot start, as when Podman is missing, its image cannot be pulled or its port is taken, the create fails, names the cause and leaves nothing of the namespace.
- **A create of a namespace that already holds every gateway it names** makes its network again, whatever other gateways the namespace holds; a create that names a gateway the namespace lacks is refused.
- **When the network daemon refuses a new namespace** and made nothing, the namespace is not kept. When the outcome is not known, such as when the engine stops or the request times out, it stays as `creating`; the next create or `up` of it finishes it, and `rm` removes it.
- **Remove removes the network, then the record,** and touches no other namespace. Removing a namespace that is not recorded succeeds. When the network daemon fails or cannot be reached, the namespace is kept, to be removed again once it answers.
- **After a restart of the workstation** the record is there and the networks are not. The list shows each as `down`; `up` makes it again, and so does starting one of its servers.
- **Remove removes the namespace's DNS service first,** with its zones, key and files, then its servers, each as `server rm` does, then its vSwitches, each as `vswitch rm` does, then its network.

### Servers

A server is a local VM that stands in for a provider's dedicated server: hardware, a base OS image and an address go in, a provider ID such as `srv-7f3a` comes out. It exists until it is removed, and a listing shows it whether it runs or not.

- **What a create takes:** a namespace whose network was made (`namespace up` makes it when its creation was cut off); a name, optional, unique in the namespace, and the guest's hostname (the ID when it has none); the image's path; memory in MiB, 256 or more and no more than the workstation has; CPUs, no more than the workstation has; 1 to 16 drives; the uplink's MAC address, made in the locally administered range `02:…` when left out; the address, in one of the namespace's ranges and not its gateway, network or broadcast address, nor another server's; a resolver, the namespace's first gateway when left out, where its DNS service answers; and 1 to 16 SSH public keys for root.
- **A drive** is `nvme`, `ssd` (SATA, not rotational) or `hdd` (SATA, 7200 rpm), with a capacity in GiB, and optionally a model (up to 40 printable ASCII characters) and a serial (up to 20). A serial left out is made from the ID, such as `SRV-7F3A-1`. The guest names it as a host file does: `nvme-<model>_<serial>` or `ata-<model>_<serial>` under `/dev/disk/by-id`, with spaces as underscores. Each drive is a sparse file: it takes the workstation's disk only as the guest writes.
- **The image** is an ordinary Linux disk image, as distributions publish for clouds: qcow2 or raw, with cloud-init, booting through UEFI, and with no backing file or external data file. The engine first copies the file into the server's folder, sharing its blocks where the file system can and keeping its holes, then checks that copy and writes it onto the first drive with `qemu-img`, so a change to the file named after the check never reaches the drive; it never changes the file named. The first drive must be at least the image's size; the guest grows its file system to the drive. A copy may take up to 30 minutes, and stops when its request ends: meanwhile the create waits, the server is listed as `creating`, and the engine answers other requests. Once the first drive holds the image, the file is no longer needed.
- **The guest learns its address, gateway, resolver, hostname and root's keys** from cloud-init's NoCloud data source: a small read-only ISO 9660 drive labelled `cidata`, which the engine writes itself, on a SATA CD-ROM, so the guest sees no extra disk. It has no other user: log in as root with a key.
- **Each server has UEFI firmware with its own variables,** copied from OVMF's template when it is created, so what an install leaves in them survives a stop and a start. No drive has a boot index: the firmware boots the first drive that boots, and keeps the boot order an install writes.
- **The uplink** is a tap of the network daemon on the namespace's network, `a8s<network>-h<n>`, where the engine picks `n`, 0 to 999. It is made again on each start.
- **systemd keeps the VM running,** as a transient unit of the user's systemd session, `autark8s-dev-<id>.service`, made on each start. QEMU runs as the user, with KVM, and logs to the journal. The engine may exit and the VM runs on; a new engine sees it. **The user's systemd session ends at their last logout, and stops every server with it, as a power cut,** unless lingering is on for the user (`loginctl enable-linger`); neither the engine nor the live proof turns it on. A unit that exists only while the VM runs leaves nothing to install and nothing stale after a restart of the workstation, and QEMU's arguments are made afresh on each start, as the network's number can change. The unit denies QEMU `io_uring_setup`, so QEMU runs its event loop on epoll: on io_uring, QEMU 11.1 can miss a wakeup and leave a guest's boot stalled until something reaches the VM.
- **The state** is what systemd shows now: `running`, `stopped`, `failed`, `starting` or `stopping`. After a restart of the workstation every server is `stopped`.
- **Stop** is a provider's power-off: it asks the guest to shut down through QEMU's QMP socket, and cuts the power after 30 seconds. When the socket does not answer within 5 seconds, as when another client holds it (QEMU serves one at a time), the power is cut at once. Cutting the power stops the unit, whose QEMU systemd ends with SIGKILL, so a wedged QEMU is stopped too. A stop of a stopped server, or a start of a running one, answers it as it is.
- **Start** boots the server again from its drives, with the same hardware, address and firmware variables. When its namespace's network is missing, as after a restart of the workstation, it makes the network and the uplink again first. It makes each vSwitch the server is attached to again, and the uplink carries its VLAN, before the VM starts. When the network daemon refuses one, the server does not start, and the failure names the vSwitch and the command that detaches the server from it; a server not attached to that vSwitch starts.
- **Reset** is a provider's hardware reset: the guest is not asked, so nothing is flushed, and a guest that hangs or ignores a shutdown comes back. The VM boots again from its drives with the same hardware, address and firmware variables. QEMU resets it in place, through the QMP socket. When the socket does not answer within 5 seconds, the power is cut and the server started again. A stopped server is refused, with a message that says to start it, and so is one stopping, being created or being removed. A reset repeated resets the server again.
- **Remove** stops the VM, removes its unit, then its uplink, which detaches it from every vSwitch, then its files, then its record with its attachments. Removing a server that is not recorded succeeds.
- **A request that is cut off is finished by the next one.** A server whose creation was cut off is listed as `creating`; the same create again, or `start`, finishes it, and `rm` removes it. A server whose removal was cut off is listed as `removing`, and the next `rm` finishes it. Each file is written beside its name and moved there once whole.
- **The record holds what was asked for,** with the MAC address and serials the engine made.

A server's files are in `$XDG_STATE_HOME/autark8s-dev/servers/<id>/`, by default `~/.local/state/autark8s-dev/servers/<id>/`:

| File                       | Holds                                            |
| -------------------------- | ------------------------------------------------ |
| `drive0.raw`, `drive1.raw` | Each drive, in order; the first holds the image  |
| `efivars.fd`               | The firmware's variables                         |
| `seed.iso`                 | The seed drive cloud-init reads                  |
| `console.log`              | The serial console, kept across stops and starts |

Its QMP socket, while it runs, is `$XDG_RUNTIME_DIR/autark8s-dev/<id>.qmp`.

### vSwitches

A vSwitch is a provider's virtual switch: a VLAN ID and its subnets go in, a provider ID such as `vsw-91c2` comes out. On the workstation it is a VLAN interface of the namespace's bridge, `a8s<network>.<VLAN ID>`, holding the workstation's gateway on each subnet. A server is attached to it or detached; an attached server's uplink carries the VLAN, tagged. The server tags the VLAN itself, as on real hardware: the engine does not configure the guest. Its subnets are public IPv4 subnets, as a provider's are: the workstation routes them, so a server not attached, or of another namespace, reaches an address on them through the gateway. A server that holds an address of a vSwitch's subnet replies through that subnet's gateway, with source routing, as on a provider; without it the workstation's firewall drops the connection after the handshake. Only an attached server reaches the VLAN itself: at layer 2 a vSwitch is apart. A private network on a vSwitch, such as a cluster's node network, is one the servers put on the VLAN themselves, with no gateway: the workstation holds no address on it and routes nothing to it.

- **What a create takes:** a namespace whose network was made; a name, optional, unique in the namespace, as a server's; a VLAN ID, 4000 to 4091, one vSwitch to each in a namespace; and 1 to 16 subnets, each given as the workstation's gateway on it, as a namespace's are, such as `192.0.2.1/24`.
- **A vSwitch's ranges overlap no namespace's and no other vSwitch's,** in any namespace: the workstation routes them all. The engine refuses one that does, and names the namespace or vSwitch that holds the range.
- **The same create again answers the vSwitch,** finishing it when its creation was cut off: the vSwitch its namespace holds on that VLAN ID, with the same name and gateways in any order. Another request for a taken VLAN ID or name is refused, naming the vSwitch that holds it.
- **Create records the vSwitch, then has the network daemon make it,** making the namespace's network first when it is missing. When the network daemon refuses a new vSwitch and made nothing, it is not kept. When the outcome is not known it stays as `creating`; the next create finishes it, and `rm` removes it. A server is not attached to a vSwitch being created or removed.
- **Attach** takes a vSwitch and a server of the same namespace, by their IDs, whether the server runs or not. It records the attachment, then puts the VLAN on the server's uplink when the uplink exists. An uplink made later, by a start, carries it as it is made, so an attachment outlasts a stop and a start, and a restart of the workstation. When the network daemon refuses and made nothing, the attachment is not kept; when the outcome is not known it is kept, and the next attach or start finishes it.
- **Detach** takes the VLAN off the server's uplink, then removes the attachment from the record. A detach cut off is finished by the next one.
- **Remove** has the network daemon remove the vSwitch, which detaches every server, then removes the record with its attachments. The servers keep running, and keep their addresses on the namespace's network. A vSwitch whose removal was cut off is listed as `removing`, and the next `rm` finishes it. Removing a vSwitch that is not recorded succeeds.
- **Attaching, detaching and removing again does no harm.**
- **After a restart of the workstation,** a start makes again the vSwitches its server is attached to, an attach makes its vSwitch again, and `namespace up` makes every vSwitch of the namespace again. `namespace up` tries each one, and its failure names each the network daemon refused. Until then the vSwitch shows no `interface`.

### Services

A service is a stand-in for an outside party, of one namespace, named by its namespace and its kind. The kinds are `dns`, `git`, `acme`, `s3` and `oidc`.

- **Every namespace has its DNS service:** it is made with the namespace, started again whenever the namespace's network is made, and removed with it. `service rm dns` is refused.
- **A namespace has a Git service once it is started,** by `service start git`: creating a namespace pulls no image for it. Its network made again starts it again, as the DNS service's does. `service rm git` removes it with its repositories and keys, and so does removing the namespace. The Git service is optional: when it does not come up as the network is made, the namespace's network, servers and vSwitches come up without it, and `service ls` and `service show` say `failed` until it is stopped or started; the server start, vSwitch create or `namespace up` that met the failure does not mention it, and `service start git` says why.

- **A namespace has an ACME service once it is started,** by `service start acme`, in the same way: optional, started again with the network, and removed by `service rm acme` or with the namespace. It needs the DNS service, so stopping the DNS service stops it first, and starting the DNS service, or a server, starts it again.
- **A namespace has an S3 service once it is started,** by `service start s3`, in the same way: optional, started again with the network, and removed with its buckets by `service rm s3` or with the namespace. Its start starts the namespace's ACME service too, and makes one when there is none, saying so.
- **A namespace has an OIDC service once it is started,** by `service start oidc`, in the same way: optional, started again with the network, and removed with its users and signing key by `service rm oidc` or with the namespace. Its start starts the namespace's ACME service too, as the S3 service's does.

#### The DNS service

- **It is a rootless Podman container,** run as the unit `autark8s-dev-<kind>-<namespace>.service` of the user's systemd session, on the workstation's network, with a read-only root, no capabilities and SELinux's container label. While the namespace has an ACME service, it is on a network of its own instead, with the capability `NET_BIND_SERVICE`. It needs Podman (tried with 6.2.1).
- **Its image is pinned by digest:** BIND 9.20, `docker.io/internetsystemsconsortium/bind9@sha256:978201d9…`, built for amd64 only. The engine pulls it when it is missing, outside its lock, before any request that runs or reconfigures the service; with the image present every request works offline. Removing a namespace keeps the image.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/dns/`: `etc/` (the configuration and the key, read-only to the container) and `zones/` (each zone's file and journal). They are the user's alone (mode 0700, files 0600).
- **It listens on the namespace's first gateway, port 10053.** The network daemon redirects DNS sent to that gateway's port 53, from the namespace's network or its vSwitches, to it; DNS sent to the namespace's other gateways or its vSwitches' gateways is not redirected. So a new server's resolver is the first gateway, also for a server whose address is in a second range or on a vSwitch's subnet, and resolves with nothing to configure.
- **It answers the namespace's zones and forwards every other name** to the workstation's resolver, systemd-resolved at `127.0.0.53`. It answers only the namespace's ranges and its vSwitches' subnets, which hold the gateway the workstation's own queries come from, and follows them as vSwitches come and go (when it refuses a vSwitch's ranges, `vswitch create` fails saying the vSwitch was made, and the same create again finishes it); a server of another namespace reaches the port and is refused. It opens no control channel.
- **A server resolves only its own namespace's `.internal` names.** The service answers every other name under `internal` as not existing, names under `autark8s.internal` of other users and namespaces included, without asking the workstation, so namespaces stay apart and no query loops. A name a company's network serves under `.internal` is thus unknown to a server.
- **A zone** is the namespace's suffix or a name under it. The suffix is a zone from the start, and goes with the namespace. `zone add lab` adds `lab.<suffix>`; a name ending in `.internal` is taken as a full one, and refused when it is not under the suffix. `acme.<suffix>`, `s3.<suffix>` and `oidc.<suffix>` name services, so no zone is added there. A zone has 1 or more lower-case labels, and 253 characters with the suffix. Removing one removes its records and its journal, so a zone added again starts empty. A removal cut off is finished by the next. Adding or removing one has the service read its configuration again (SIGHUP), after BIND's `named-checkconf` accepted it; a running service keeps serving meanwhile. The workstation routes the suffix alone, so a zone changes nothing there.
- **The workstation resolves a namespace's names while its bridge has a carrier:** before the namespace's first server starts, and while one runs. Once the last one stopped or was removed, the bridge has none, systemd-resolved no longer asks the service, and every name of the namespace is unknown to the workstation until a server runs again. The namespace's services still answer on the gateway's address.
- **A name looked up before it exists** stays unknown to the workstation for up to a minute after it is added, as systemd-resolved keeps the answer.
- **Its records are changed with TSIG dynamic updates (RFC 2136),** such as by `nsupdate` or external-dns, with the namespace's key: named as the namespace, `hmac-sha256`, made when the service is first made. Unsigned updates are refused. `service show` prints the key's secret; no list, log or failure carries it.
- **Stop and start** stop its unit and start it again. Starting a service whose network is missing makes the network first.
- **systemd starts a service that failed again,** 2 seconds later, up to 5 times a minute; after that it is listed as `failed` until it is started.
- **Before a server starts, its namespace's DNS service runs:** starting a server starts the service when it does not run, whatever the reason: a restart of the workstation, the end of the user's session, or a service that failed. A service systemd is starting again is waited for until it answers, and started afresh when it does not; a start that fails stops the unit, so systemd does not keep trying behind the error. A zone or vSwitch changed meanwhile is read as the service starts. After a restart of the workstation the service is stopped, as its servers are: the network is gone, and the service listens on it. `namespace up` makes the network and starts the service. A namespace recorded before services existed gets its DNS service the same way.
- **Removing a namespace removes its DNS service last,** after its servers, vSwitches and network: a removal that fails leaves a namespace that still resolves, with its key, and the next `rm` finishes it.
- **Logs** go to the journal: `journalctl --user -u autark8s-dev-dns-<namespace>.service`.

#### The Git service

- **It is Soft Serve,** run as the DNS service is: a rootless Podman container, the unit `autark8s-dev-git-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: Soft Serve v0.12.4, `docker.io/charmcli/soft-serve@sha256:8f3b8b2d…`, built for amd64 only. `service start git` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it.
- **It listens over SSH only, on the namespace's first gateway, port 2222.** Its HTTP, `git://` and statistics listeners are off. A person, a server of the namespace and a cluster reach it there; the network daemon redirects nothing.
- **It is never open.** It starts with anonymous access `no-access` and keyless access off, set in its environment, which Soft Serve reads over its own settings on every check from its first start. A key it does not know, and a client with no key, list nothing and clone nothing; Soft Serve's own `settings` command cannot open it.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/git/data/`: Soft Serve's database, its host key in `ssh/` and the repositories in `repos/`, the user's alone.
- **Its host key** is an ed25519 key the engine makes before the first start, in the data folder, so it outlasts a restart and a new container. The engine checks it on each connection. `service show git` prints its `known_hosts` line, `[<gateway>]:2222 ssh-ed25519 …`.
- **The engine drives it over SSH with an admin key of its own:** ed25519, made when the service is first started, held in the engine's record and given to Soft Serve as its first admin's public key. No list, show, log or failure carries the private key, and the engine writes it to no file. Removing the service removes it.
- **A repository is added by name,** `repo add <name>`, and pushed to and cloned from at `ssh://git@<gateway>:2222/<name>.git`. A name is up to 100 lower-case letters, digits, dots, hyphens and underscores, starting and ending with a letter or digit, not ending in `.git`. `repo rm` removes it with its history; the same name added again starts empty.
- **A key is registered for the namespace,** `git-key add <name> --key <file> --access read|write`, and applies to every repository of the namespace, those added later too: `read` clones, `write` also pushes. A name is up to 63 lower-case letters, digits and hyphens, starting with a letter. The same key, name and access again is answered as it is; another key or access under a held name, and a key held under another name, are refused. A file holds one public key, without options.
- **A repository is added to a running service only.** `repo add` while it is stopped is refused, and so is a name Soft Serve holds that the record does not, one a key made by pushing. The refusal says that its key, while it is registered, can delete it, and that otherwise only `service rm git` frees the name. `repo rm` and the key requests are recorded while it is stopped, and applied as it starts.
- **The engine's record is the truth.** Each repository or key request records the change first, then has a running service take it, and a start does the same, over one SSH connection: what changed while the service was stopped, and a request cut off halfway, is in Soft Serve once a start is done. Soft Serve refuses to make what exists, so the engine reads what it holds first.
  - **Users:** the engine knows a key's Soft Serve user by the key the record holds, not by its name, which the user may change. Each sync reads every user but its admin: a user named for a recorded key keeps that key alone, losing any other a user attached; every other user loses every key, which ends its access at once, and is deleted. Users the record does not name go first. A user who owns a repository it pushed cannot be deleted: it is kept with no key, renamed when the record wants its name.
  - **Repositories:** a repository added is recorded as being added until the sync has made it. Once made, it stays the record's whatever a key does to it: each sync makes it private again and sets its collaborators to the recorded keys at their recorded access, so a level or privacy a key changed is set back. A name still being added that a key took by pushing first is given up, and `repo add` of it is refused. A repository being removed is kept in the record until Soft Serve has deleted it. A repository Soft Serve holds that the record never did is left alone.
  - **A clone or push that lands in the middle of a sync can fail once:** the sync takes each key off each repository and puts it back.
- **When the service does not take a change,** the request fails, saying what was recorded and that the same command again finishes it. A key removed from the record but still held by a running service is named as such; stopping the service also ends its access. A start whose sync fails stops the unit, so no service runs that the record does not describe.
- **What a registered key can do beyond its access, known:**
  - **Accepted:** a key, a read key too, can make a repository by pushing to a name that does not exist. It owns that repository: it pushes to it, manages its collaborators and deletes it. The repository is public, so every registered key of the namespace reads it. Removing the key ends its access to it; the repository stays.
  - **Until the next sync:** a write key can raise a read key to write on a repository, or lower another key, with Soft Serve's `repo collab` commands. The next request on the namespace's repositories or keys, or the next start, sets it back.
  - **Until the next sync:** a key can rename its own user or attach another key to it. The engine puts the user right, or removes it, at the next sync; `git-key rm` ends the access of every key the user held.
  - **Until the next sync:** a write key can make a repository the engine made public, which every registered key then reads. The next sync makes it private again.
  - **A rename:** a write key can rename a repository the engine made. Its history moves to the new name, which the engine does not hold: it stays in Soft Serve, owned by the admin, readable by the keys that collaborated on it, until `service rm git`. The next sync makes the recorded name again, empty.
  - It cannot make a user or change a setting, and beyond its access it cannot change a repository the engine made except as above.
- **Not closed:** a key removed while the service is stopped can still reach it between the container's start and the start's sync, which removes it first: under a second.
- **Logs** go to the journal: `journalctl --user -u autark8s-dev-git-<namespace>.service`.

#### The ACME service

It issues certificates for names under the namespace's suffix, to a cluster's cert-manager or any ACME client, and to the engine. A client that trusts the workstation's root needs nothing else.

- **It is step-ca,** in a rootless Podman container, the unit `autark8s-dev-acme-<namespace>.service`, with a read-only root and SELinux's container label. Its image is pinned by digest: step-ca 0.30.2, `docker.io/smallstep/step-ca@sha256:a2b17872…`. `service start acme` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. Its one capability is `NET_BIND_SERVICE`, in a network that is not the workstation's: the image's program does not start without it.
- **It listens on the namespace's first gateway, port 8443,** and answers at the name `acme.<suffix>`, which its certificate is for. `service show acme` prints its directory, `https://acme.<suffix>:8443/acme/acme/directory`, and the root: the two settings an ACME client needs. The suffix's zone holds the record of the name from the start.
- **A client on the workstation resolves that name only while the workstation resolves the namespace's names** (the DNS service, above). When no server of the namespace runs, start one, or tell the client the address: curl takes `--resolve acme.<suffix>:8443:<gateway>`, and any other client a line `<gateway> acme.<suffix>` in `/etc/hosts`. The namespace's servers always resolve it, and the engine reaches it at the gateway itself.
- **It has a CA of its own,** made at its first start and signed by the engine's CA, one level below it and the last: it can sign no CA. It carries the same limits (under the network daemon's rule), with the names narrowed to the namespace's suffix: what it signs for another namespace is refused by every client that enforces the limits. step-ca holds that CA's key, and never the engine's.
- **Its CA lasts a year, and keeps its key.** A start signs it again when it has under 90 days left, or when the engine's CA was replaced. A service that runs when `ca show` replaces the engine's CA keeps issuing under the old one until its next start.
- **It issues only after a DNS-01 challenge:** the client writes a TXT record in a zone of the namespace, with the namespace's TSIG key. An address is offered no challenge, so a certificate carries names only. step-ca is started with one provisioner, ACME's; it has no admin API and no password, and renews nothing without a new order. Anyone who reaches the port can make an account, which alone gets them nothing.
- **It signs for names under the namespace's suffix alone,** at any depth, whatever a challenge said: step-ca's configuration refuses any other, a name of the user's other namespaces included. An address, an email address or a URI in a request is refused too. A client gets the answer `serverInternal` for another name; the reason is in the service's log.
- **A certificate lasts 30 days,** and comes with the whole chain below the root: the ACME service's CA, then the engine's.
- **It looks its records up in the namespace's DNS service alone.** While a namespace has an ACME service, its DNS service runs on a network of its own (Podman's pasta), which step-ca joins, and listens on port 53 of that network's loopback too. step-ca is told to ask there, and nowhere else. The lookups never touch the workstation, so no other user of it can read or answer them, also while the DNS service is down. The DNS service answers them from the namespace's zones alone.
- **The DNS service's network holds both services' ports** on the gateway: 10053, and 8443 also while the ACME service is stopped. The first `service start acme`, and `service rm acme`, start the DNS service again, on the other network. What the servers and the workstation resolve does not change.
- **When the DNS service crashes, step-ca goes with it,** and systemd starts both again within seconds. While the DNS service stays away, systemd goes on trying to start step-ca, and `service ls` shows it as `starting`.
- **Its files** are in `$XDG_STATE_HOME/autark8s-dev/services/<namespace>/acme/`: `etc/` (its configuration, its two CA certificates, its key and the root, read-only to the container) and `data/` (the accounts and orders). They are the user's alone. The engine's record holds the CA's key too, as it holds the TSIG secret; no list, show, log or failure carries it.
- **It keeps its CA and accounts** through a stop and a start, the DNS service's restart, and a restart of the workstation.
- **`service rm acme` removes its CA, key and accounts.** Started again it has a new CA, and a client makes a new account. Certificates it issued cannot be revoked in their clients: they are accepted until they end, 30 days at most.
- **The engine gets certificates from it for the services it runs,** for names under the namespace's suffix, a wildcard included, with a key of their own. It makes an account for each order and forgets its key. It keeps the certificate in its record, and gets a new one as the service starts with under 10 days left, with other names, or after the engine's CA was replaced. The S3 service's is one.
- **`service rm acme` leaves a running S3 or OIDC service as it is,** on the certificate it has. The next `service start s3` or `service start oidc` makes an ACME service again.
- **Logs** go to the journal: `journalctl --user -u autark8s-dev-acme-<namespace>.service`.

#### The S3 service

It is the namespace's object storage, for OpenTofu's state and any client of S3. A client that reads the workstation's trust store needs its endpoint and key pair, and no CA setting. The AWS CLI as published on PyPI carries its own list of CAs: give it the system's with `AWS_CA_BUNDLE`.

- **It is RustFS,** as one node with one disk, in a rootless Podman container, the unit `autark8s-dev-s3-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: RustFS 1.0.7, `docker.io/rustfs/rustfs@sha256:69bd3c4d…`. `service start s3` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. The image is 360 MB unpacked, and the service takes about 30 MB of memory when idle.
- **It listens on the namespace's first gateway, port 9000,** over HTTPS alone. It is on a network of its own (Podman's pasta), which brings it that port and no other. RustFS's web console is off, and so is its check for a newer version.
- **Its names are `s3.<suffix>` and `*.s3.<suffix>`,** whatever zones the namespace has. A bucket answers at `https://s3.<suffix>:9000/<bucket>` and at `https://<bucket>.s3.<suffix>:9000`. The engine adds the two records at each start, pointing to the gateway, and `service rm s3` removes them, which needs the DNS service running.
- **The workstation resolves its names only while one of the namespace's servers runs,** or before the first one was started (the DNS service, above). The namespace's servers always do.
- **Its certificate** is for those two names and no address, from the namespace's ACME service, and is served with the whole chain below the root. A start with under 10 days left gets a new one, and restarts RustFS, which reads its certificate only as it starts. - **A running service does not renew its certificate,** which lasts 30 days. One that runs that long without a start serves a certificate that ended: clients refuse it, and OpenTofu cannot reach its state, until `service start s3`, which also works on a running service. `service ls` then shows it as `running, its certificate ended`.
- **One key pair per namespace,** made by the engine at the first start. `service show s3` prints the endpoint and the pair. No list, log or failure carries the secret key, and it is in no command line or environment: RustFS reads it from a file of the user's alone. RustFS refuses a request with another key, and one with none. Without a key it answers only its health paths, and an empty list of its sign-in providers.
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
- **Logs** go to the journal: `journalctl --user -u autark8s-dev-s3-<namespace>.service`.

#### The OIDC service

It is the namespace's identity provider, for signing in to clusters, Grafana, Radar, OpenBao and Forgejo. A client needs the issuer's URL, which `service show oidc` prints, and any client ID. One that reads the workstation's trust store needs no CA setting; `service show oidc` prints the root for the others.

**It has no passwords and no clients, so it protects nothing.** Whoever reaches its port signs in by typing a user's name: every user of the workstation, and everything that runs on a server of any namespace on it, another user's included. Any client ID, client secret and redirect address is taken. Use it only where everyone who reaches it may be everyone it knows.

**Its list of users is not a limit on who can get a token.** It keeps a mistyped name from signing in, and gives each user their claims. It stops nobody who means to get past it:

- **The sign-in page has a field for more claims,** which the server puts in the token over its own: a user with no role can give themselves one, and anyone can set the token's end (`exp`), its client (`aud`) and its issuer (`iss`).
- **A request that spells the issuer's path another way,** as `/default%2F/token` does, is taken for another issuer with no list of users, and signed with the same key. That token can carry the real issuer's URL, any name and any role, so a client accepts it.
- **Any other first part of the path is an issuer too,** such as `/other`, for any name. It signs with a key of its own, and names itself in its tokens, so a client of this issuer refuses them.
- **The server's debugger page,** at `/debugger` and `/default/debugger`, is open to them too. It walks through a sign-in, and gives nothing the sign-in page does not.

How it works:

- **It is navikt's mock-oauth2-server,** in a rootless Podman container, the unit `autark8s-dev-oidc-<namespace>.service`, with a read-only root, no capabilities and SELinux's container label. Its image is pinned by digest: 8.1.0, `ghcr.io/navikt/mock-oauth2-server@sha256:67da9243…`. `service start oidc` pulls it when it is missing, outside the engine's lock; removing the service or the namespace keeps it. The service takes about 210 MB of memory.
- **Its issuer is `https://oidc.<suffix>:8444/default`,** which is a project's `issuer_url` as it is. It listens on the namespace's first gateway, port 8444, over HTTPS alone, on a network of its own (Podman's pasta), which brings it that port and no other. The engine adds the record `oidc.<suffix>` at each start, and `service rm oidc` removes it, which needs the DNS service running. The workstation resolves it as it does the S3 service's names.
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
- **Logs** go to the journal: `journalctl --user -u autark8s-dev-oidc-<namespace>.service`.

### The CA

One private CA per user's engine, shared by all of the user's namespaces, whose root the workstation's tools trust with no step by the user. It is two certificates: a root the network daemon makes and keeps no key of, and under it the engine's intermediate. It signs one thing: the CA of each namespace's ACME service, which issues the certificates.

- **`ca show` prints the root,** and makes the CA first when the engine holds none. The engine makes its own key and asks the network daemon for a root: the daemon makes one, signs an intermediate for the engine's key, puts the root in the system trust store and answers both. curl, Go, OpenTofu, git, Python's `urllib` and Podman started afterwards then trust what the intermediate signs, with no CA setting, when the server sends the intermediate. A program already running does not see a root added or removed until it restarts.
- **The engine holds no root key.** Its record holds its own key, the intermediate and the root. It checks the two certificates with the rule before it records them: the intermediate is for its key and signed by the root, the root is the user's and self-signed, and both carry the limits. No answer, list, log or failure carries the key, and the engine writes it to no other file.
- **It is for TLS servers under the user's own names,** `u<uid>.autark8s.internal`, and for no address, by the limits the rule puts on the root and the intermediate (under the network daemon's rule). curl, Go, OpenTofu, git, Python, Podman, OpenSSL, GnuTLS, NSS and Java (OpenJDK 21, 25 and 27) enforce the names, and refuse every address. Browsers on Fedora read the system store; browsers on Debian and Ubuntu do not, and warn.
- **What the limits do not hold:**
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

A namespace is `{"name":"dev","network":0,"gateways":["198.51.100.1/24"],"state":"created","network_exists":true,"suffix":"dev.u1000.autark8s.internal"}`. `state` is `creating` until its network was made once, then `created`; `network_exists` says whether its bridge is on the workstation now, as `/sys/class/net` shows it. A client accepts a `state` it does not know. `network` can change when the network is made again, as when another user's network took the number while the workstation restarted.

A server's request is `{"namespace":"dev","name":"web-1","image":"/images/debian-13.qcow2","memory_mib":2048,"cpus":2,"drives":[{"type":"nvme","capacity_gib":20,"model":"EXAMPLE NVME","serial":"S0001"}],"mac":"02:00:00:00:00:01","address":"198.51.100.10","resolver":"1.1.1.1","ssh_keys":["ssh-ed25519 AAAA… me@example"]}`; `name`, `mac`, `resolver`, `model` and `serial` may be left out. A server is its request with what the engine made filled in, and `id`, `gateway` (the namespace's, with its prefix length), `state` (`creating`, `created` or `removing`), `vm` (the state systemd shows), `unit`, `uplink`, `files` and `vswitches` (the IDs of the vSwitches it is attached to). A client accepts a `state` or `vm` it does not know. The same create again answers the server it made, finishing it and starting it: the server its namespace holds by that name or, without a name, at that address. Another request for a taken name or address is refused, naming the server that holds it.

A vSwitch's request is `{"namespace":"dev","name":"private","vlan":4000,"gateways":["192.0.2.1/24"]}`; `name` may be left out. A vSwitch is its request with `id`, `state` (`creating`, `created` or `removing`), `servers` (the IDs of the servers attached to it) and `interface` (its VLAN interface on the workstation, left out while it is not there). An attachment is a sub-resource of the vSwitch, named by the server's ID: `PUT` makes it and `DELETE` takes it away, each safe to repeat, and each answers the vSwitch.

A service is `{"namespace":"dev","kind":"dns","state":"running","unit":"autark8s-dev-dns-dev.service","files":"…/services/dev/dns","image":"docker.io/internetsystemsconsortium/bind9@sha256:…","address":"198.51.100.1:10053","zones":["dev.u1000.autark8s.internal"],"key":{"name":"dev","algorithm":"hmac-sha256","secret":"…"}}`. `state` is `running`, `starting`, `stopping`, `stopped` or `failed`, and a client accepts one it does not know. Only reading one service carries `secret`. A Git service is `{"namespace":"dev","kind":"git","state":"running","unit":"autark8s-dev-git-dev.service","files":"…/services/dev/git","image":"docker.io/charmcli/soft-serve@sha256:…","address":"198.51.100.1:2222","known_hosts":"[198.51.100.1]:2222 ssh-ed25519 AAAA…"}`, with no zones or key; `known_hosts` is left out until its first start. An ACME service has `directory`, the URL of its directory, and `root`, the root it runs with in PEM, left out until its first start. An S3 service has `endpoint`, `access_key` (`{"id":"autark8s-dev-dev","secret":"…"}`, its `secret` carried as the DNS service's is) and `certificate_ends`. An OIDC service has `issuer`, the URL of its issuer, `root`, as an ACME service has it, and `certificate_ends`; nothing of it is secret to its user but its signing key, which no answer carries. The answer to a start that made another service for it names that one's kind in `made`. A create of a namespace, its network made again and a service's start may pull the image, and have 10 minutes.

A repository is `{"name":"app","url":"ssh://git@198.51.100.1:2222/app.git"}`, and a Git key `{"name":"me","key":"ssh-ed25519 AAAA…","access":"write","fingerprint":"SHA256:…"}`, its key without its comment. A repository or key request on a namespace without a Git service answers `not_found`, naming `service start git`. Each answers the namespace's repositories or keys after the change, and each is safe to repeat.

A bucket is `{"name":"state","versioning":"on","object_lock":true}`; `versioning` is `off`, `on` or `suspended`, and a request sets the last two. A bucket request on a namespace without an S3 service answers `not_found`, naming `service start s3`, and on one that does not run `conflict`. Each answers the namespace's buckets after the change, and each is safe to repeat.

A user is `{"name":"alice","roles":["admin"],"email":"alice@example.com"}`; `roles` and `email` are left out when there are none. A user request on a namespace without an OIDC service answers `not_found`, naming `service start oidc`. Each answers the namespace's users after the change, and each is safe to repeat.

The CA is `{"certificate":"-----BEGIN CERTIFICATE-----\n…","subject":"CN=autark8s-dev root CA of uid 1000,O=autark8s-dev","sha256":"…","not_after":"2036-12-14T04:40:40Z","intermediate":"-----BEGIN CERTIFICATE-----\n…"}`: the root, its fingerprint over its DER and its end of validity, and the intermediate, never a key. `PUT` makes it when there is none, or when the store no longer holds its root.

A failure answers as the network daemon's do, with the same codes, and with a `source`: `engine` for the engine's own, `netd` for one of the network daemon's, which keeps its code and puts its message after `the network daemon:`. When the network daemon cannot be reached, the code is `unavailable` (HTTP 503), and the message says what to do. A request the engine does not know answers `not_found` with the same body.

### The CLI

```sh
autark8s-dev namespace create <name> --gateway <address/prefix> [--gateway ...] [--json]
autark8s-dev namespace ls [--json]
autark8s-dev namespace up <name> [--json]
autark8s-dev namespace rm <name> [--json]

autark8s-dev server create --namespace <name> [--name <name>] --image <path> --memory-mib <MiB> --cpus <n> \
  --drive type=nvme|ssd|hdd,capacity_gib=<GiB>[,model=<model>][,serial=<serial>] [--drive ...] \
  --address <address> --ssh-key <public key file> [--ssh-key ...] [--mac <MAC address>] [--resolver <address>] [--json]
autark8s-dev server ls [--namespace <name>] [--json]
autark8s-dev server show <id> [--json]
autark8s-dev server stop <id> [--json]
autark8s-dev server start <id> [--json]
autark8s-dev server reset <id> [--json]
autark8s-dev server rm <id> [--json]

autark8s-dev vswitch create --namespace <name> [--name <name>] --vlan <ID> --gateway <address/prefix> [--gateway ...] [--json]
autark8s-dev vswitch ls [--namespace <name>] [--json]
autark8s-dev vswitch show <id> [--json]
autark8s-dev vswitch attach <id> <server id> [--json]
autark8s-dev vswitch detach <id> <server id> [--json]
autark8s-dev vswitch rm <id> [--json]

autark8s-dev service ls [--namespace <name>] [--json]
autark8s-dev service show dns|git|acme|s3|oidc --namespace <name> [--json]
autark8s-dev service stop dns|git|acme|s3|oidc --namespace <name> [--json]
autark8s-dev service start dns|git|acme|s3|oidc --namespace <name> [--json]
autark8s-dev service rm git|acme|s3|oidc --namespace <name> [--json]

autark8s-dev zone add <zone> --namespace <name> [--json]
autark8s-dev zone ls --namespace <name> [--json]
autark8s-dev zone rm <zone> --namespace <name> [--json]

autark8s-dev repo add <name> --namespace <name> [--json]
autark8s-dev repo ls --namespace <name> [--json]
autark8s-dev repo rm <name> --namespace <name> [--json]

autark8s-dev git-key add <name> --namespace <name> --key <public key file> --access read|write [--json]
autark8s-dev git-key ls --namespace <name> [--json]
autark8s-dev git-key rm <name> --namespace <name> [--json]

autark8s-dev bucket add <name> --namespace <name> [--object-lock] [--json]
autark8s-dev bucket set <name> --namespace <name> --versioning on|suspended [--json]
autark8s-dev bucket ls --namespace <name> [--json]
autark8s-dev bucket rm <name> --namespace <name> [--json]

autark8s-dev user add <name> --namespace <name> [--role <role> ...] [--email <address>] [--json]
autark8s-dev user ls --namespace <name> [--json]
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
autark8s-dev service show dns --namespace dev
(umask 077 && autark8s-dev service show dns --namespace dev --json |
  jq -r '"key \"\(.key.name)\" { algorithm \(.key.algorithm); secret \"\(.key.secret)\"; };"' >dev.key)
printf 'server 198.51.100.1 10053\nzone %s\nupdate add web.%s 300 A 198.51.100.10\nsend\n' "$zone" "$zone" |
  nsupdate -k dev.key
resolvectl query "web.$zone"
ssh root@198.51.100.10 getent hosts "web.$zone"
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
s3=$(autark8s-dev service show s3 --namespace dev --json)
export AWS_REGION=us-east-1
export AWS_ENDPOINT_URL=$(jq -r .endpoint <<<"$s3") AWS_CA_BUNDLE=/etc/ssl/certs/ca-certificates.crt
export AWS_ACCESS_KEY_ID=$(jq -r .access_key.id <<<"$s3") AWS_SECRET_ACCESS_KEY=$(jq -r .access_key.secret <<<"$s3")
aws s3 ls s3://state
```

And an OIDC service with an admin, a developer and a user with no role:

```sh
autark8s-dev service start oidc --namespace dev
autark8s-dev user add alice --namespace dev --role admin --email alice@example.com
autark8s-dev user add bob --namespace dev --role developer --email bob@example.com
autark8s-dev user add carol --namespace dev
curl "$(autark8s-dev service show oidc --namespace dev --json | jq -r .issuer)/.well-known/openid-configuration"
```

For example, a server of one NVMe drive for the image and an HDD beside it:

```sh
autark8s-dev server create --namespace dev --name web-1 --image ~/images/debian-13-genericcloud-amd64.qcow2 \
  --memory-mib 2048 --cpus 2 \
  --drive type=nvme,capacity_gib=20,model="EXAMPLE NVME 960GB",serial=S0000001 --drive type=hdd,capacity_gib=4000 \
  --address 198.51.100.10 --mac 02:00:00:00:00:01 --ssh-key ~/.ssh/id_ed25519.pub
ssh root@198.51.100.10
```

And a vSwitch it is attached to, which the guest then tags itself on its uplink. The uplink's name depends on the image and on the server's drives, because QEMU puts each NVMe drive on a PCI slot before the NIC: on Debian 13's generic cloud image it is `enp0s1` with no NVMe drive, `enp0s2` with one and `enp0s3` with two. The guest finds it by the server's MAC address:

```sh
autark8s-dev vswitch create --namespace dev --name public --vlan 4000 --gateway 192.0.2.1/24
autark8s-dev vswitch attach vsw-91c2 srv-7f3a
ssh root@198.51.100.10 'dev=$(grep -lx 02:00:00:00:00:01 /sys/class/net/*/address | cut -d/ -f5) && ip link add link "$dev" name vsw type vlan id 4000 && ip address add 192.0.2.10/24 dev vsw && ip link set vsw up'
```

- `namespace ls` prints a table of each namespace's name, network number, gateways, suffix and status: `up`, `down` (its network is not on the workstation) or `creating`.
- `server ls` prints a table of each server's ID, name, namespace, address, hardware in short, and status: the VM's state, or `creating` or `removing`. `server show` prints every field of one server, with its unit, uplink, files, console and vSwitches.
- `vswitch ls` prints a table of each vSwitch's ID, name, namespace, VLAN ID, gateways, attached servers and state. `vswitch show` prints one in full, with the ID, name and address of each server attached to it.
- `service ls` prints a table of each service's namespace, kind, status, address and zones. `service show` prints one in full: its address and port, for DNS its zones, key name, algorithm and secret, for Git its `known_hosts` line, for ACME its directory's URL and, last, the root, for S3 its endpoint, key pair and its certificate's end, for OIDC its issuer's URL, its certificate's end and, last, the root, and its image, unit and files.
- `repo ls`, `repo add` and `repo rm` print a table of the namespace's repositories and their URLs; `git-key ls`, `git-key add` and `git-key rm` a table of its keys' names, access and fingerprints.
- `bucket ls`, `bucket add`, `bucket set` and `bucket rm` print a table of the namespace's buckets, their versioning and object lock.
- `user ls`, `user add` and `user rm` print a table of the namespace's users, their roles and email addresses.
- `zone ls`, `zone add` and `zone rm` print the namespace's zones, its suffix first, one to a line.
- `ca show` prints the root in PEM, and with `--json` also its subject, fingerprint and end of validity, and the intermediate.
- `--ssh-key` reads a public key file; each line that is not empty or a comment is one key. A private key is refused.
- `--json` prints the engine's answer as it is, for scripts, and a failure as the engine's error body on stderr.
- It exits 0 when done, 1 when the request failed, with what to do next, and 2 when it was called wrongly.

## Install the engine

On Linux with systemd, as yourself, after the network daemon (below). Servers also need KVM open to you (`/dev/kvm`), QEMU with `qemu-img` (Fedora: `qemu-kvm qemu-img`; Debian: `qemu-system-x86 qemu-utils`) and OVMF (Fedora: `edk2-ovmf`; Debian: `ovmf`). Namespaces need rootless Podman (Fedora and Debian: `podman`), for their DNS service, on amd64. The engine reaches the network daemon with the groups your systemd user session started with. So, as with the `docker` group, after you join `autark8s-dev` start a new login session, or reboot, before the engine can reach the network daemon: until then a request that needs it answers that you may not open its socket.

```sh
cd dev-platform
go build -o ~/.local/bin/ ./cmd/autark8s-dev-engined ./cmd/autark8s-dev
mkdir -p ~/.config/systemd/user
install -m 0644 systemd/autark8s-dev-engined.socket systemd/autark8s-dev-engined.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now autark8s-dev-engined.socket
autark8s-dev namespace ls
```

`journalctl --user -u autark8s-dev-engined.service` shows each request and how it ended.

## Remove the engine

Remove each namespace first, with `autark8s-dev namespace rm <name>`, which removes its services, servers and vSwitches, then the CA, then the rest:

```sh
autark8s-dev ca rm
systemctl --user disable --now autark8s-dev-engined.socket
rm ~/.config/systemd/user/autark8s-dev-engined.socket ~/.config/systemd/user/autark8s-dev-engined.service
rm ~/.local/bin/autark8s-dev-engined ~/.local/bin/autark8s-dev
systemctl --user daemon-reload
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

**A network no namespace names,** such as after the record was deleted while a namespace existed, stays until the next restart of the workstation. Your networks are the bridges whose alias names your user:

```sh
grep -l "uid=$(id -u)\$" /sys/class/net/a8s*/ifalias
curl --unix-socket /run/autark8s-dev/net.sock -X DELETE http://autark8s-dev/v1/networks/<number>
```

The number is the bridge's name after `a8s`.

## Install the network daemon by hand

On Linux with systemd. Every step needs root.

1. Build the daemon, as yourself:

   ```sh
   cd dev-platform
   go build -o autark8s-dev-netd ./cmd/autark8s-dev-netd
   ```

2. Make the group, and join it:

   ```sh
   sudo groupadd --system autark8s-dev
   sudo usermod -aG autark8s-dev "$USER"
   ```

   The group reaches your shell at your next login. A member of the group can make networks, and change or remove the ones they made.

3. Install the daemon and its units:

   ```sh
   sudo install -m 0755 autark8s-dev-netd /usr/local/bin/autark8s-dev-netd
   sudo install -m 0644 systemd/autark8s-dev-netd.socket systemd/autark8s-dev-netd.service /etc/systemd/system/
   sudo systemctl daemon-reload
   sudo systemctl enable --now autark8s-dev-netd.socket
   ```

   On a workstation with SELinux, also run `sudo restorecon /usr/local/bin/autark8s-dev-netd`.

4. Where firewalld runs, put the daemon's interfaces in its zone `trusted`, permanently and now. Each command adds the binding only where the query before it prints `no`; note which did, to remove only those:

   ```sh
   sudo firewall-cmd --permanent --zone=trusted --query-interface=a8s+ || sudo firewall-cmd --permanent --zone=trusted --add-interface=a8s+
   sudo firewall-cmd --zone=trusted --query-interface=a8s+ || sudo firewall-cmd --zone=trusted --add-interface=a8s+
   ```

   The hosts reach the workstation and each other only through a zone that lets them, and firewalld's next reload drops a binding made at runtime only.

5. Turn on IPv4 forwarding, unless `sysctl net.ipv4.ip_forward` already prints 1:

   ```sh
   echo 'net.ipv4.ip_forward = 1' | sudo tee /etc/sysctl.d/90-autark8s-dev.conf
   sudo sysctl --system
   ```

6. Check it, after your next login:

   ```sh
   curl --unix-socket /run/autark8s-dev/net.sock -X PUT -d '{"gateways":["8.8.8.1/24"]}' http://autark8s-dev/v1/networks/0
   ```

   It answers `{"error":{"code":"refused","message":"8.8.8.1/24 is outside the private and documentation ranges"}}`.

`journalctl -u autark8s-dev-netd.service` shows each request, who sent it and how it ended.

**When the socket refuses every connection,** the daemon failed to start five times in a row, and systemd stopped the socket: `systemctl status autark8s-dev-netd.socket` says `failed`. Read why in the journal, fix it, then start the socket again:

```sh
journalctl -u autark8s-dev-netd.service -n 20
sudo systemctl restart autark8s-dev-netd.socket
```

## Remove the network daemon

Remove each network first, with `DELETE /v1/networks/{network}`, as its owner or as root; a reboot removes them too. The first command removes every user's root CA from the system trust store, and names each:

```sh
sudo /usr/local/bin/autark8s-dev-netd --remove-roots
sudo systemctl disable --now autark8s-dev-netd.socket
sudo rm /etc/systemd/system/autark8s-dev-netd.socket /etc/systemd/system/autark8s-dev-netd.service /usr/local/bin/autark8s-dev-netd
sudo systemctl daemon-reload
sudo groupdel autark8s-dev
```

Where step 4 of the install added `a8s+` to firewalld's zone, take out each binding it added:

```sh
sudo firewall-cmd --permanent --zone=trusted --remove-interface=a8s+
sudo firewall-cmd --zone=trusted --remove-interface=a8s+
```

## Prove the network daemon on a workstation

The Go tests run the daemon against a workstation in memory, and its `ip`, `bridge` and `nft` commands in a private network namespace. They do not reach firewalld, Docker, systemd-resolved or a VM. This does:

```sh
dev-platform/tests/net-live/run
```

Run it as yourself. It calls `sudo` to install the daemon, to reload and restart firewalld and to restart Docker, which stops the containers that run. It makes a network with two host VMs and a vSwitch, checks what a project needs from it, removes one thing at a time and checks the rest still works, and removes everything, the daemon included. Its header lists the checks. Its result lists each check it did not try, with why, such as the IPv6 probe on a workstation that does not forward IPv6.

To leave out the firewalld reload and restart and the Docker restart, and keep your containers running, set `NET_LIVE_SKIP_RESTARTS=1`:

```sh
NET_LIVE_SKIP_RESTARTS=1 dev-platform/tests/net-live/run
```

It refuses to run when a daemon is already installed, since it installs its own build and removes it at the end; `--replace` lets it. It also refuses while another live proof runs on the workstation, the engine's included, whoever started it, and names that run.

## Prove the engine on a workstation

The Go tests run the engine against a fake network daemon, on a real record in a temporary folder. This runs it with the real network daemon and the CLI:

```sh
dev-platform/tests/engine-live/run
```

Run it as yourself. It calls `sudo` to install the network daemon, and to make the group `autark8s-dev` and add you to it when needed. When your systemd user session is in the group, it installs the engine's user units without root, and the engine's socket starts it. When it is not, as just after joining, it starts the engine itself with `sg autark8s-dev` on the same socket, and its result says that the run does not prove socket activation with the group. It checks a namespace is refused, with the command to run, while firewalld's zone `trusted` holds `a8s+` at runtime only. It creates two namespaces, removes one, restarts the engine, makes the other's network again after removing it behind the engine, then creates servers from a real image, reaches each over SSH and checks what it shows, hangs one and resets it twice, stops and starts it. It makes a vSwitch in each namespace on the same VLAN ID, attaches servers that tag the VLAN themselves, checks who reaches whom on it and that the two namespaces' VLANs are apart, checks that a server not attached reaches an address on the VLAN through the workstation but not on the VLAN itself, detaches and attaches one while it runs, stops and starts one, removes a vSwitch and a server, and removes everything it made. Along the way it checks each namespace's DNS service: the suffix and a zone under it resolved from the workstation and from servers through their gateway, signed and unsigned updates, the two namespaces kept apart, the service through an engine restart, a stop and a start and its network made again, and nothing of it left after removal. It pulls the DNS service's image first when it is missing, then runs the engine with its proxy set to a closed port, so every namespace is created without the registry. The image is the path in `SERVER_IMAGE`; without it, the run fetches Debian 13's generic cloud image into `.cache/host-vm/engine-live` (or under `$HOST_VM_CACHE`) and checks it against Debian's published SHA-512 sums. Its header lists the checks. It refuses to run when the network daemon, the engine or its record is already installed; `--replace` lets it. Like the network daemon's proof, it refuses while another live proof runs.

## Prove the CA on a workstation

The Go tests check the rule, the network daemon against a trust store in memory and in a temporary folder, and the engine against a fake network daemon. This proves it on a Fedora workstation's own trust store, with the real network daemon, an engine and the CLI:

```sh
dev-platform/tests/ca-live/run
```

Run it as yourself. It calls `sudo` to install the network daemon, to make the group `autark8s-dev` and add you to it when needed, to send requests as a second user (a numeric ID with no account), and to take the root out of the store behind the engine. It runs its own engine, with its record in `.cache/ca-live` and its socket in a temporary folder, started with `sg autark8s-dev`. It writes into the workstation's trust store only roots the network daemon made, and removes every one it added, also when it is cut off; its result compares the store's anchors, bundles and Java keystore with those before it. It makes no network and changes no firewalld setting. It asks Java too, by default SDKMAN's (`CA_JAVA` names another), with a scratch trust store of the root alone. Its header lists the checks. It refuses to run when the network daemon is installed, or a root of the dev platform is in the store, and while another live proof runs.

Debian's and Ubuntu's store, the spike's other clients (OpenTofu, git, Python, Podman) and each distribution's own JDK are proven in rootless Podman containers of `fedora:latest`, `debian:stable` and `ubuntu:latest`, with the network daemon's own code:

```sh
dev-platform/tests/ca-live/containers
```

It changes nothing on the workstation, and removes the images it pulled. Both proofs also have OpenSSL, GnuTLS, Go, Java and, on Fedora, NSS verify leaves of the intermediate for other names and purposes, and list each gap above that they meet as a finding, not a failure.

## Prove the S3 service on a workstation

The Go tests run the engine against a stand-in for RustFS. This proves it on a Fedora workstation, with the real network daemon, RustFS, step-ca, BIND and the CLI:

```sh
dev-platform/tests/s3-live/run
```

Run it as yourself. It calls `sudo` and runs its own engine as `acme-live` does, with its record in `.cache/s3-live`, and also needs OpenTofu and uv, which fetches the AWS CLI. It makes two namespaces and a server, reaches buckets by path and by name with curl, a Go program, the AWS CLI and OpenTofu, tries versioning, object lock and what must be refused, has another user ID of the workstation try the service's port, files and process, restarts the service, and removes everything, the root in the trust store included. Its header lists the checks and what it does not try. `--replace`, the server's image and the lock are as for the others.

## Prove the OIDC service on a workstation

The Go tests run the engine against a stand-in for mock-oauth2-server. This proves it on a Fedora workstation, with the real network daemon, mock-oauth2-server, step-ca, BIND and the CLI:

```sh
dev-platform/tests/oidc-live/run
```

Run it as yourself. It calls `sudo` and runs its own engine as `acme-live` does, with its record in `.cache/oidc-live`. It makes two namespaces and a server, signs three users in by the code flow with PKCE, with a program playing the browser, and holds each token to its claims, the key set and the engine's own key. It tries what the issuer refuses, has another user ID of the workstation try the service's port, files and process, restarts the service, and removes everything, the root in the trust store included. Its header lists the checks and what it does not try. `--replace`, the server's image and the lock are as for the others.

## Prove the ACME service on a workstation

The Go tests run the engine against a stand-in for step-ca, and its ACME client against a small ACME server and DNS server of their own. This proves it on a Fedora workstation, with the real network daemon, step-ca, BIND and the CLI:

```sh
dev-platform/tests/acme-live/run
```

Run it as yourself. It calls `sudo` to install the network daemon, and to make the group `autark8s-dev` and add you to it when needed. It runs its own engine, with its record in `.cache/acme-live`, started with `sg autark8s-dev` on the engine's socket. It makes two namespaces and a server, gets certificates with an ACME client and with the engine's own code, has curl and a Go program accept them through the system trust store alone, tries what must be refused, has another user ID of the workstation try to answer the ACME service's lookups and to enter its network, restarts each service, and removes everything, the root in the trust store included. Its header lists the checks and what it does not try. It refuses to run when the network daemon is installed; `--replace` lets it. The server's image is the one `engine-live` takes. Like the others, it refuses while another live proof runs.
