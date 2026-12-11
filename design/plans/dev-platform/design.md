# The dev platform: design as it stands

## 1. The interface is a project

The dev platform takes an ordinary autark8s project, as `autark8s init` creates one. Nothing in the project says it runs locally, except that its domains end in `.internal`.

1. **Apply the project to the dev platform.** Each host in the project's topology is created on the engine.
2. **Use autark8s as on real hosts:** render cluster vars, run the OpenTofu roots, bootstrap clusters.
3. **Reach every public ingress from the workstation** under the domain name the project's clusters declare.

**First target:** the whole fixture project, with any number of clusters.

**Who uses it:** the platform's developers, and people evaluating autark8s. An evaluator brings a project of their own; it does not need the fixture's hosts. autark8s needs little memory or CPU, so a project of 4 GiB hosts runs on a workstation.

## 2. The engine interface

The dev platform works through one engine interface. The local engine is its first implementation, and the only one in the first iteration.

What the local engine provides through it:

| Function          | What it does                                                                                                                        |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Create host       | Takes hardware and base OS parameters; creates a local VM that stands in for a provider's dedicated server running that OS          |
| Reset host        | Force-reboots a host, or boots it once into a rescue system running from memory, as any provider's panel, API or BMC does           |
| Attach to vSwitch | Gives a host's uplink a vSwitch's VLAN, as ordering the attachment at a provider does                                               |
| DNS               | A local authoritative DNS server that takes dynamic updates signed with a TSIG key, for `.internal` zones only                      |
| Split DNS         | Names under the dev platform's domain resolve through the local DNS server; every other name resolves as the workstation does today |
| ACME CA           | A local ACME certificate authority                                                                                                  |
| Root certificate  | Hands out the CA's root certificate                                                                                                 |

## 3. Hosts

A host VM presents what its host file declares.

- **Memory and CPUs** as declared. Memory is taken from the workstation only when touched, so the workstation is overcommitted.
- **Drives** by type, model, serial and capacity, as sparse files: NVMe, SATA SSD and HDD. QEMU gives an NVMe drive a model and a serial, and a SATA drive a model, a serial and a rotation rate; the guest then shows the ID a host file carries, and the right type. Tried: [findings.md](findings.md).
- **The uplink** with the MAC address the host file declares.
- **Size is not what matters.** A fixture's hosts can be small, as long as each fits a couple of nodes.
- **Fixtures are small.** Maintainers do not run 128 GiB hosts for local fixtures and end-to-end tests. The fixtures the dev platform runs declare small hosts, sized for a workstation; fidelity comes from the mechanisms in the list below, not from size.

What must be real, because autark8s has mechanisms of its own there: the vSwitch, HAProxy routing to the Kubernetes and Talos APIs, mixed drive types that become arrays and are encrypted, and every remote writer reaching a central observability cluster.

## 4. The network

The engine plays the provider.

- **One bridge on the workstation is the provider's network.** Each host VM's uplink is a tap on it. The root daemon creates the bridge and the taps; the taps belong to the user, so the VMs run without root.
- **The workstation holds the gateways:** the gateway of each host's public address, and the gateway of each vSwitch subnet on a VLAN interface of the bridge with the vSwitch's VLAN ID. The hosts tag the VLAN themselves, as on real hardware.
- **So the workstation reaches every address directly:** a host, a load balancer address on the vSwitch, an API through a host's HAProxy. No port is forwarded. DNS does the rest.
- **Outbound traffic** from the hosts is NATed to the internet, for packages and images.
- **The bridge is VLAN-aware.** A host's tap carries a vSwitch's VLAN only once the host is attached to that vSwitch.
- **The workstation's firewall is left in charge.** The root daemon puts its interfaces in a firewalld zone, adds its masquerade rule in a table of its own, and adds an exception to Docker's `DOCKER-USER` chain where Docker is installed, since Docker drops what other bridges forward.
- **Each network belongs to the user who made it.** The root daemon refuses another user's request on it.
- **A host cannot forge its source address:** the workstation drops a packet from a network's bridge whose source is outside that network's ranges, whether it is for the workstation or routed through it.
- **The bridge is a switch between a network's hosts:** what it switches from one host to another passes whatever its source and family, as on a provider's vSwitch. A cluster's pod addresses, a DHCP client's `0.0.0.0` and IPv6 link-local need it. This holds also where `br_netfilter` is loaded, which hands switched frames to the workstation's firewall.
- **A network carries no IPv6 through the workstation:** a network has no IPv6 range, so the workstation drops IPv6 forwarded from its bridge. IPv6 to the workstation itself stays.
- **The rules outlast a firewalld reload and a Docker restart,** with nothing put back. Tried: [findings.md](findings.md).
- **Forwarding must already be on.** The root daemon does not turn it on; it refuses to create a network while it is off.
- **Only allow-listed ranges.** The root daemon refuses a project whose addresses are outside the documentation and private ranges, or that overlap a route the workstation already has.

Tried on one workstation: [findings.md](findings.md).

**The root daemon's requests, all of them:**

| Request                | Does                                                                      | Limit it checks                                                     |
| ---------------------- | ------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| Create a network       | The bridge with the hosts' gateway address, its firewall zone and its NAT | A name of its own; a range on the allow-list that overlaps no route |
| Create a host's uplink | A tap on the bridge, owned by the calling user                            | Only on a bridge it made                                            |
| Create a vSwitch       | A VLAN interface of the bridge with each subnet's gateway                 | A VLAN ID in the provider's range; ranges as above                  |
| Attach, detach         | Adds or removes a vSwitch's VLAN on a host's tap                          | Only its own taps and vSwitches                                     |
| Route a domain         | Sends one domain's names to the local DNS server                          | Only `.internal` domains; only a resolver address on its own bridge |
| Remove a network       | Everything the requests above made for it                                 | Only what it made                                                   |

## 5. How clusters use the local DNS and CA

No chart is modified.

- **DNS:** a third DNS provider variant, `rfc2136`, beside `route53` and `azure-dns`, for external-dns and for the certificate issuer's DNS-01 solver. Both tools speak RFC 2136 with TSIG.
- **Certificates:** the issuer's ACME server and CA bundle become settings. `caBundle` is a field of the ClusterIssuer, which is the platform's own manifest.
- **cert-manager resolves through the local DNS server:** its recursive nameservers become a setting of the variant. With the cluster's DNS it cannot find an `.internal` zone, and the challenge never completes.
- **The same variant for the cluster's API records:** the OpenTofu root writes them through its own DNS provider list, which gets `rfc2136` too.
- **A project's private CA is trusted by whatever calls the identity provider:** the Kubernetes API server, Grafana, and kubelogin through the kubeconfig. The platform has no setting for it today.
- **A platform feature, not a dev-only one:** an adopter with their own DNS server and a private CA uses the same variant and the same settings.

Tried against the pinned cert-manager and external-dns, outside Flux: [findings.md](findings.md). The issuer is named `acme-dns01` in every project, with its ACME server and CA bundle as settings; the platform calls it `letsencrypt-dns01` today.

## 6. Components

The dev platform is a collection of small tools. Each does one thing.

- **Daemons on Unix domain sockets.** A daemon does a narrow set of things and listens on a Unix domain socket. Access is limited to members of the Linux group `autark8s-dev`.
- **One privileged daemon.** The parts that need root live in one small daemon, and only that daemon runs as root. Everything else in the local engine runs without it. It is the one place where limits and safety are enforced.
- **Narrow verbs.** The root daemon takes requests such as "create a bridge" or "route this domain to that resolver", never commands, and checks each one's limits itself: only interfaces it named, only `.internal` domains, only address ranges on an allow-list.
- **systemd owns the sockets.** Socket activation creates each socket with its group and mode, and the root daemon runs only while a request is open.
- **One versioned protocol,** defined once: HTTP with JSON over the socket, versioned by path, with its types in one Go package. The engine side is a daemon, not a library the CLI links.
- **A CLI** operates the engine.
- **A web server** shows the platform's state. It is one more component, and it uses the same interface the CLI uses.

## 7. The outside parties the engine stands in for

A project talks to parties outside itself. The engine provides a stand-in for each, reachable under an `.internal` name.

| Outside party         | Stand-in                                                                           | Why a project needs it                                          |
| --------------------- | ---------------------------------------------------------------------------------- | --------------------------------------------------------------- |
| The provider          | The engine's own verbs, through its CLI: force reboot, rescue, attach to a vSwitch | Recovering a stuck host or a failed install; the vSwitch        |
| The Git host          | A local Git service                                                                | Flux syncs each cluster from the project's repository           |
| The DNS provider      | The local DNS server, with TSIG dynamic updates                                    | external-dns and the issuer's DNS-01 solver                     |
| The public CA         | The local ACME CA                                                                  | Certificates for every ingress                                  |
| Object storage        | An S3 stand-in, named by the project's `state.endpoint`                            | The OpenTofu state bucket and the observability stack's buckets |
| The identity provider | A mock OIDC server, with claims per user from a config file                        | Sign-in to the clusters, Grafana, Radar, OpenBao and Forgejo    |

**autark8s needs a flow that assumes no provider.** It assumes only that the adopter can reach the machine over SSH, on whatever Linux it runs. From there autark8s starts the install itself: it `kexec`s into the installer, as the install already does from a rescue system, and where `kexec` is refused it boots the installer once through a one-shot GRUB or `BootNext` entry. Describing the host, installing it, recreating and retiring it all follow that flow. `autark8s-robot` is a convenience for Hetzner on top of it, not the flow itself, and the dev platform does not run it. The runbooks do not have this flow yet: issue #76, and [findings.md](findings.md).

**Rescue is for recovery only.** Resetting a machine and booting it into a system running from memory is needed when a server is stuck or an install failed. Every provider has a way to do it: a panel, an API, a BMC, PXE or a person with a USB stick. The engine offers the same three things a provider does, with no provider's API in front of them: force reboot, boot into rescue, and attach to a vSwitch.

**The dev platform runs the provider-neutral flow only:**

- **Install:** a host VM boots an ordinary Linux image with the admins' SSH keys, and autark8s takes over through SSH. No rescue is involved.
- **Recovery:** the engine's CLI force-reboots a host, or boots it into a system running from memory, as a person, a panel or a BMC would.
- **vSwitch:** the engine's CLI attaches a host to a vSwitch. Until then the host's uplink does not carry that VLAN.

Applying a project to the dev platform is ordering its hardware: the servers exist and run an ordinary Linux reached over SSH, and nothing is installed or attached to a vSwitch yet. From there the documented path runs unchanged.

## 8. The pieces (proposed, not decided)

| Piece         | Does one thing                                                                                                   | First iteration |
| ------------- | ---------------------------------------------------------------------------------------------------------------- | --------------- |
| Root daemon   | The workstation's network for a project: bridge, taps, VLAN interfaces, gateways, NAT, the resolver's route      | Yes             |
| Engine daemon | Holds the state of applied projects; creates, starts, stops and resets host VMs as the user; speaks the protocol | Yes             |
| DNS server    | Authoritative for the project's `.internal` zones                                                                | Yes             |
| ACME CA       | Issues certificates; hands out its root                                                                          | Yes             |
| S3 stand-in   | Buckets for state and observability                                                                              | Yes             |
| Git service   | Hosts the project's repository for Flux to sync from                                                             | Yes             |
| CLI           | Operates the engine                                                                                              | Yes             |
| Web server    | Shows the platform's state                                                                                       | Later           |
| OIDC stand-in | A ready-made mock OIDC server; one issuer, a signing key of the engine's                                         | Yes             |

Written in Go, like the `autark8s` CLI, as a module of its own in `dev-platform/`, on one shared protocol package. The root daemon is `autark8s-dev-netd`, on the socket `/run/autark8s-dev/net.sock` (#208). The daemons are systemd units: the root daemon a system unit, the rest user units.
