# The dev platform

How the dev platform is built, and why: the local provider that runs a project's hosts and clusters on one Linux workstation. For people who change `dev-platform/`, or who wonder why a stand-in behaves as it does. How to install and run it, and every command: [dev-platform/README.md](../dev-platform/README.md). How a test uses it: [dev-platform-tests.md](../docs/contributing/dev-platform-tests.md).

Each statement is a rule, a choice or a sample ([the kinds](README.md#three-kinds-of-statement)). A rule names what enforces it.

## 1. What it is for

- **Choice: a provider, not a test harness.** The engine is a local provider of namespaces, servers, vSwitches and services, driven by `autark8s-dev` as Docker is driven by `docker`. It reads no project and describes no environment. A test is a script of its commands, followed by the ordinary `autark8s` commands.
  - **Why:** one set of verbs serves a developer's end-to-end run and a stranger evaluating autark8s with a project of their own. Nothing in the engine can drift from a project.
  - **Rejected:** a layer that reads a project's topology and turns it into engine calls, and an ordinary autark8s project as the engine's own interface.
- **Choice: it is not for CI.** A host with a one-node cluster is estimated at 16 to 48 minutes on a hosted runner (the control plane's wait, a host install and `host configure` added up), with a wide spread between runners. The end-to-end run is started by hand on a workstation or the test rig, and its result goes under `Proven live:` in the pull request ([dev-platform-tests.md](../docs/contributing/dev-platform-tests.md#6-why-it-is-not-in-ci)).
- **Choice: Linux only.** It is built from what only Linux has: a network namespace for each user and a link into it, rootless Podman with pasta, QEMU with KVM, and systemd for the daemon, each user's engine and every server and service. A project's own workstation may be a Mac; the dev platform is not.
  - **Rejected:** a Linux VM on the Mac that holds the whole platform (the servers need nested virtualisation, and Apple Silicon needs arm64 builds of the package and of every pinned image); the CLI on the Mac with the engine elsewhere (a namespace's names and addresses are not reachable from the Mac).
- **Choice: fixtures are small, and fidelity sits where autark8s has mechanisms of its own.** A server presents the hardware ordered for it and overcommits the workstation. What must be real is the vSwitch, HAProxy routing to the Kubernetes and Talos APIs, mixed drives that become encrypted arrays, and every remote writer reaching a central observability cluster. A fixture's hosts are 8 or 16 GiB, not production sizes.
  - **Measured:** a 4 GiB worker is too small for Talos, Alloy, Cilium and Flux (Talos keeps about 1.6 GiB, and six pods stay Pending); at 7.5 GiB everything is Ready.

## 2. The parts, and the line between them

- **Choice: small tools that each do one thing.** A root daemon, an engine daemon and a CLI, in one Go module apart from the `autark8s` CLI, which does not import it. Each daemon listens on a Unix socket that systemd creates and owns.
- **Choice: the CLI is built on Cobra,** as the `autark8s` CLI is. It gives each command its own help. A group with an unknown command exits 2, and a long flag may be given with one dash, as scripts may have it; `cmd/autark8s-dev` adds both, since Cobra has neither.
- **Rule: Tab only reads, and offers no name a shell could evaluate.** It asks the engine for names with the requests that list them, gives up after two seconds, and drops every name outside a fixed set of characters (`cmd/autark8s-dev/completion.go`, held by its tests).
- **Choice: one privileged daemon, with narrow verbs.** `autark8s-dev-netd` takes five requests (a namespace's link, made and removed; the caller's root CA, made, read and untrusted) and checks each one's limit itself: only network namespaces of the caller's, only names derived from the caller's UID, only ranges on an allow-list. It keeps no state, and exits when idle.
  - **Why:** one small place where limits and safety are enforced; everything else runs as the user.
- **Choice: the group is one trust domain.** The boundary is between the group `autark8s-dev` and root. Membership gives less than the `libvirt` group does, and members are not guarded from each other.
  - **How to apply:** a finding that gives a member root, or the whole workstation's traffic, is fixed. One member affecting another's namespace is a fault only if it can happen by accident. Ownership by user keeps two engines from taking each other's link by accident.
- **Choice: hardening goes as far as a local test platform needs.** A service is a stand-in for someone's own workstation, or a machine a team shares for testing; it is never exposed to the internet. A finding that only affects the user's own processes is recorded and left. [dev-platform/README.md](../dev-platform/README.md#the-network-daemon) lists what a member of the group can still do.
- **Choice: HTTP with JSON over the socket,** versioned by path (`/v1/…`), its types in one Go package. Go's standard library is enough, `curl --unix-socket` debugs it, and any client can speak it.
  - **Rejected:** gRPC, which brings a code generator and a dependency into a daemon that runs as root, for streaming nothing needs.
- **Choice: systemd keeps the VMs and services running,** each as a transient unit of the user's session, so an engine restart or upgrade stops nothing and logs go to the journal. Changes with: an engine that must run without systemd.
  - **Rejected:** the engine supervising children itself, which is writing a supervisor; libvirt, which brings a network model beside ours, resists the raw QEMU arguments a drive's identity needs, and does nothing for the services.
- **Choice: the record is SQLite,** durable and light, with a driver in pure Go so the engine builds without a C compiler. Servers and vSwitches live at flat paths by provider ID, with the namespace as a field.
- **Choice: a service is a rootless Podman container,** pinned by digest, as a unit of the user's session. One way to run every service, the same version for everyone, and a digest that changes only with a commit. The digests are constants in the engine; Renovate does not update them.
  - **Cost:** Podman is a requirement.
  - **Rejected:** the distribution's packages (versions differ and some services are packaged nowhere); our own Go code for each (fine for DNS, not for an ACME CA or S3).

## 3. The network

The engine plays the provider. [A namespace's network](../dev-platform/README.md#a-namespaces-network) says how.

- **Choice: a namespace is a network namespace of the user's, and root keeps one link to it.** The bridge, each server's tap, the vSwitches and the services are in it, made with no root; root makes a veth pair, moves one end in, and adds the routes to the namespace's subnets and the rule that sends its names to its DNS service. Nothing else of a namespace is on the workstation.
  - **Why:** only root can make an interface on the workstation or attach one to a bridge there, so rootless services sat beside the bridge on ports of the workstation, which another user can share, and a bridge with no running server lost its carrier and with it the workstation's names. Inside a namespace of the user's own none of that needs root, and no other user can enter it.
  - **Rejected:** a permanent dummy port on each bridge; a tap for the services with a relay of the engine's, which is a part that must always run in every service's path; no root at all, since a browser on the workstation would then reach nothing without a proxy or a published port; a container that holds the namespace (it needs an image before any service does) and a namespace bound to a file (it outlives the user's session and has no unit to ask).
- **Rule: a link is held to its owner.** Its alias holds the owner, the namespace and the network namespace; a request reaches only a link whose alias names its caller, and the kernel says whose a network namespace is (`internal/netd/manager.go`, `internal/netd/netns.go`).
- **Choice: the holder is the engine's own program,** `autark8s-dev-engined hold`, in a unit per namespace, and everything in the namespace is bound to that unit. When it ends, all of it stops, and the next start makes it again.
  - **Why:** what is left running in the old namespace keeps it, and its link, alive where no one reaches it, beside a new one.
- **Choice: servers reach the internet through pasta,** as a rootless container does: each connection of a server's is opened on the workstation as the user. The daemon adds no NAT and no rule, and turns forwarding neither on nor off. The namespace refuses every address the workstation holds, since pasta would otherwise carry a server's connection to any service listening there.
- **Choice: the workstation's firewall and sysctl settings are left alone.** No firewalld zone, no rule in Docker's chain. The workstation opens every connection to a namespace, so none is needed. Where it forwards for Docker or libvirt, a container or a guest behind NAT can use a namespace's services, which is a use of the platform. The link's own reverse-path filter is strict; the workstation's filter for every interface is its owner's, and where it is loose (Ubuntu ships it so) the link's source check is lost.
  - **Rejected:** refusing a link while that filter is loose, and shipping a sysctl file that turns it off: either overrides a setting that is the owner's. A packet filter of the daemon's own on the link would keep the source check without touching the setting; it is not built.
- **Rule: only allow-listed ranges.** A gateway is an IPv4 address in a private or documentation range, `/20` or longer, and overlaps no route of the workstation (`internal/netd/limits.go`; ranges in `protocol/net.go`). The `/20` stops a member from taking `10.0.0.0/8` from every user.
- **Choice: the engine assigns a documentation /28 when no gateway is given.** This leaves 13 server addresses and lets small networks share each /24. Consecutive user IDs start five subnets apart to reduce collisions while another user’s network is down. The engine skips its recorded namespaces, vSwitches and live workstation routes. The daemon checks routes again under its lock before making the link, so a route taken in between causes a refusal. Another user's network holds a route only while up.
- **Choice: a namespace that holds a cluster takes a documentation range.** A host's firewall lets a cluster's nodes out only to addresses outside the private ranges, so in a private range the nodes cannot reach the namespace's services. Nothing refuses or warns; the three documentation ranges are enough, since one namespace holds several clusters. Changes when someone needs more namespaces with clusters at once than they hold.
- **Choice: every name is under `<namespace>.u<uid>.autark8s.internal`,** which the daemon derives from the namespace's name and the caller's UID and routes alone; it takes no domain from a caller. A member can then route no one else's names, and the user's CA can be limited to them.
  - **Cost:** names are long, and a project cannot fix its zone's name: it takes it from the namespace.
- **Choice: a vSwitch's subnets are public, and the namespace routes them.** In a project they are the blocks the provider routes to the vSwitch, with the provider's gateway, where a cluster's public addresses live. A rule making them private would stop a host or a cluster off the vSwitch from reaching an ingress on it, which works on real hardware. What is private on a vSwitch has no gateway.
  - **How to apply:** before a rule that makes the network stricter "as a provider is", read what [a project declares](../docs/project/topology.md) and [Hetzner's behaviour](research/hetzner.md).
- **Choice: a server tags the VLAN itself,** as on real hardware; attaching it to a vSwitch lets its tap carry the VLAN.
- **Choice: only traffic that leaves a network is checked.** A packet leaving with a source outside the network's ranges is dropped. Between VMs of one network, and between two subnets of it, every source and both IP families pass, as on a provider's switch: a cluster's nodes talk from pod addresses and DHCP starts from `0.0.0.0`. Cost: one VM can use another's address inside its own network, as on a real switch.
- **Choice: IPv4 only.** autark8s configures no IPv6 on hosts or clusters, so nothing would use it. This is a limit of scope, not a security rule. Changes when autark8s gains IPv6.
- **Choice: a namespace's ranges are fixed when it is made;** a vSwitch's come and go with the vSwitch. Adding a range to a running namespace is [not built](not-doing.md).

## 4. Servers

- **Rule: an order without an address needs a name.** The name identifies a retry even when a lower address has since become free. For a new server the engine picks the first free address after reading the image, while it holds the lock through recording the order.
- **Choice: a server is ordered from a buyer's description,** as from a provider: a CPU by its model, 4, 8, 16 or 32 GiB of memory, and 1 to 16 drives by kind (`nvme`, `ssd`, `hdd`) and capacity. No model, serial or MAC address: the engine makes them, and they stay the same for as long as the server exists. A JSON Schema is published for the file; the engine holds every file to the same rules itself, since checking five fields does not justify a schema library (`internal/engine/description.go`).
  - **Why:** every adopter buys a server and probes it. A test that wrote each drive's serial into the host file would skip the probe, and the two could drift.
  - **Why 4 GiB at least:** a smaller server does not work as a host whose nodes are VMs.
- **Choice: autark8s probes the server,** with `autark8s host add --read-hardware` or `host pull`. Nothing writes a host file's hardware by hand to match the engine. The probe needs only SSH as root to any Linux.
- **Choice: a CPU is a name and a layout.** The server shows the model's name, its cores and its threads for each core, from a small table (six models: three Intel, three AMD, one with a thread a core). Its vendor and features stay the workstation's: nothing in autark8s reads them, and a model of the other vendor has none of the workstation's virtualisation, so its nodes could not run. A model with more threads than the workstation is allowed. A CPU with two kinds of core is left out, as a count of cores and threads cannot describe it.
  - **Why the layout:** a host file's CPU lists and the nodes' pinning come from it, so a fixture tests pinning on cores of two threads and on one.
- **Rule: drive types are those the workstation's QEMU can make.** `server create` and `server start` ask QEMU and refuse another, naming what it makes; nothing names a distribution (AlmaLinux's QEMU has no NVMe device). The engine runs `qemu-system-x86_64` from the `PATH`, else `/usr/libexec/qemu-kvm`.
  - **Rejected:** requiring a QEMU from outside the distribution; making an `nvme` drive a SATA one, which gives a server other than the one ordered.
- **Choice: the image is a path.** `server create` takes a cloud disk image that carries cloud-init; the engine fetches and keeps none. Cost: the caller has an image on disk first. The engine checks qcow2 metadata for damage and screens the first sector of raw files for text. It requires no particular partition table or boot signature, since UEFI can boot different layouts.
- **Choice: the first-boot seed stays attached,** a read-only CD-ROM the engine writes itself. A provider's server has none: a minor difference, to revisit if a system installed later runs cloud-init and is changed by it.
- **Choice: a reset is QEMU's reset in place;** a stop asks the guest to shut down and cuts the power after 30 seconds; either cuts power at once when QEMU's control socket does not answer within 5 seconds. Removing a server cuts power immediately because its drives are discarded. A boot that stalls under KVM with OVMF and an NVMe or IDE drive is a QEMU defect; the VM's unit forbids io_uring so QEMU runs on epoll (`internal/engine/machine.go`).
- **Choice: a host install on a server uses the serial console,** passed to the installer and the installed system, so every boot shows in the console log. It is a flag of the dev platform's runs, not a default of the platform.
- **Choice: lingering is the user's.** A last logout stops the user's servers unless lingering is on; the platform does not turn it on, and the CLI says so when a server starts in a remote session.

## 5. What it stands in for

A project talks to parties outside itself. Each has a stand-in, reachable under a name of its namespace; the table is the map.

| Outside party          | Stand-in                                           | Software and port (first gateway)         |
| ---------------------- | -------------------------------------------------- | ----------------------------------------- |
| The provider           | The engine's own verbs: reset, attach to a vSwitch | none                                      |
| The DNS provider       | The namespace's resolver, TSIG updates             | BIND 9.20, 53 (10053 for the workstation) |
| The Git host           | A Git service over SSH                             | Soft Serve, 2222                          |
| The public CA          | An ACME service                                    | step-ca, 8443                             |
| Object storage         | An S3 service                                      | RustFS, 9000                              |
| The container registry | A registry that mirrors the public ones            | zot, 5000                                 |
| The identity provider  | A mock OIDC server                                 | mock-oauth2-server, 8444                  |

- **Choice: every stand-in but the provider is a service of one namespace,** in that namespace's network, listening on its first gateway. No service has a port on the workstation. Each has the address of the gateway, not one of its own at its natural port: no stage of `tests/e2e/run` needed more ([not built](not-doing.md)).
- **Choice: no Robot stand-in, and no rescue.** The platform is provider-neutral: it assumes only SSH to a Linux. A stuck server is reset, or removed and created again from its base OS, which is what a provider's reinstall does. Cost: Hetzner's own sequence never runs end to end on a workstation; only a real server proves it. See [not-doing.md](not-doing.md).
- **Choice: the DNS service is always there,** made, started and removed with its namespace, and every server's resolver is the namespace's gateway on the ordinary port 53, since a host's `resolv.conf` and a Talos node's nameservers take no port.
  - **Rejected:** choosing the resolver by whether the service existed when the server was made (the order of commands would matter); giving everything an address and a port (nodes could not resolve the names).
- **Rule: records change only through TSIG updates,** with the namespace's key, which `service show dns` prints. A zone is the namespace's suffix or a name under it, so adding one needs nothing from the daemon. A server resolves only its own namespace's names; BIND answers the rest of `internal` as not existing.
- **Choice: the engine reads A records by signed zone transfer.** The DNS service holds the current addresses, including changes by external-dns and the ADI driver. To keep an update from overwriting a concurrent change, the DNS service checks that the name has neither an address nor an alias before adding, or still has exactly the set of addresses seen before removing them. Only the A records change.
- **Choice: every other service starts on demand,** by `service start <kind>`, so creating a namespace pulls no image for it. The S3, registry and OIDC services start the ACME service too.
- **Choice: one credential per namespace, kept in the record** (a TSIG secret, an S3 key pair, the registry's push credential), shown by `service show` and, for the S3 pair, `service env s3`, and given to a container by a file of mode 0600, never an environment variable or a command line, which Podman shows. The Git admin key stays in the engine's memory and record, and is never served, logged or written to a file.

### The Git service

- **Choice: Soft Serve, one per namespace, over SSH only.** Per-key read and write access is built in, the image is small, and Flux read from it and pushed to it. The service is closed from its first start through its environment (Soft Serve's `settings` cannot open it); the engine drives it over SSH in-process with `golang.org/x/crypto/ssh` and an admin key it keeps in its record (running the `ssh` program would need the key in a file), and keeps its users, repositories and access in line with that record on every request and start.
  - **Rejected:** one service shared by every namespace (it needs an access model of which namespace reads which repository); sshd with `git-shell` and a forced-command wrapper (it passed the same checks, and needs an image of our own to keep current); Forgejo (heavier, with an admin user and an HTTP API to set up); Gitolite (configured by pushes to an admin repository, with stale images).
- **Choice: a person pushes to it as to any remote,** to repositories they add by name. The engine mirrors no working tree and nothing maps a namespace to a project, since a project may have two namespaces set up differently. A repository is added, not made by a push, because access is per repository and the engine must know it.
- **Choice: a key belongs to a namespace, as read or write, for every repository of it.** A namespace's repositories belong together; per-repository access would be bookkeeping with nothing to protect. A registered key can still make a repository and push to it. That is left.
- **Choice: port 2222,** since a user cannot bind 22 and the workstation's SSH server may hold it.

### The ACME service and the certificates

- **Choice: HTTPS services take their certificates from the namespace's ACME service,** by ACME with DNS-01, as cert-manager does in a cluster, so the stand-ins prove the path a cluster takes. Cost: an HTTPS service cannot start without it, the engine carries an ACME client, and a service serves a chain of three.
  - **Rejected:** the engine signing its services' certificates itself.
- **Rule: a certificate carries names only, never an address,** and only names under the namespace's suffix. An address needs a challenge on port 80 or 443 that a user's service cannot hold. step-ca adds up the limits of its whole chain instead of taking the narrowest, so its certificate template refuses every name outside the suffix (`internal/engine/acme.go`). Its own name policy would not do: `*.<suffix>` holds one label and would refuse `*.s3.<suffix>`.
- **Choice: step-ca looks challenges up on the namespace's own loopback,** at BIND's port 53 there, which only the user can enter. The lookups decide who gets a certificate the whole workstation trusts, so no other user may answer or read them: another user can bind the same high UDP port beside BIND.
  - **Rejected:** the workstation's resolver (it answers other namespaces' zones, and caches); a relay or a second BIND.
- **Choice: a certificate lasts 30 days,** which the engine sets as the provisioner's default and its most. The engine asks again when a service starts with under 10 days left; nothing renews a running service's. step-ca's own renewal is off.

### Object storage, the registry and sign-in

- **Choice: RustFS for S3.** It has versioning and object lock, so a user tests those without a second stand-in. Buckets are set through plain S3 with about 200 lines of the engine's own, and are not in the record: RustFS is the truth. **Rejected:** versitygw (versioning experimental, no object lock); MinIO (its images can no longer be pulled).
- **Choice: zot for the registry,** open to pull, with one push credential per namespace. A user who may only read, a certificate served without a restart, signatures kept as referrers, and one instance mirroring every upstream decided it. Flux takes the platform's artifact from it and verifies its signature. autark8s gives Flux no credential for the artifact, and `autark8s update` cannot sign in to a registry. **Rejected:** CNCF distribution (smaller, but every user pushes, its mirror takes one upstream and ends at its start when it cannot be reached).
- **Choice: it mirrors `docker.io`, `ghcr.io`, `quay.io` and `registry.k8s.io`** from its first start, each as a store of its own, filled on demand and dropped 30 days after its last pull. A cluster built again and again pulls the same images. A cluster uses it only with a Talos patch that a project adds by hand, as autark8s has no setting for registry mirrors.
- **Choice: mock-oauth2-server for sign-in,** taken as it is. It signs in any name with no password and knows no clients, which is what a stand-in is. One issuer per namespace, `https://oidc.<suffix>:8444/default`, usable as a project's `issuer_url`, signed with a key the engine makes; users, roles and email addresses come from the engine's record. A name that is no user is refused by a last rule, which holds only at the issuer's exact path.
  - **Rejected:** an issuer of our own on `zitadel/oidc` (a storage of about 22 methods and a login page to write); Keycloak.

## 6. The private CA

- **Choice: a root the root daemon makes and keeps no key of, and the engine's intermediate.** The daemon makes the user's root, signs one intermediate with it for the engine's own key, puts the root in the system trust store and drops the key. The workstation then trusts it with no step by the user. Each namespace's ACME service holds a CA the engine signs below the intermediate.
  - **Why an intermediate:** Java ignores a name constraint on a root it trusts and enforces it on an intermediate, and GnuTLS ignores a root's purpose. What every user of the workstation trusts has no key, and the one key that exists is limited.
  - **Rejected:** the engine holding the root's key; deleting the root from Java's store after each rebuild (Fedora rebuilds that store on every `update-ca-trust`); step-ca as the CA of everything; the daemon keeping the root's key to sign short-lived intermediates on request (it keeps the root stable for clusters, but puts a long-lived key that Java treats as unlimited on disk and makes the daemon a permanent signing service).
- **Rule: both carry one critical name constraint:** names under `u<uid>.autark8s.internal` and no address, email addresses and URIs only under that name, server authentication only, path lengths 2 and 1 (0 for an ACME service's CA). The rule is written once, in `internal/rootca`; the daemon builds with it and the engine checks what it received with it, byte for byte.
  - **Why no address:** the ranges were shared by every user, and a certificate carries names only. With IPv4 ranges alone, Debian's and Ubuntu's GnuTLS accepted every IPv6 address; excluding `::/0` closes it for every client tried.
- **Choice: one CA for all of a user's namespaces.** A running program keeps the roots it loaded, so a root per namespace would leave each new namespace untrusted by what already runs. Cost: one user's namespaces trust each other's certificates. The root goes only by `ca rm` or removing the platform, never with a namespace.
- **Choice: the daemon asks for one ECDSA P-256 public key and nothing else,** takes no certificate from a caller, and makes no proof of possession: a member who asks for an intermediate of a key they do not hold gets one they cannot sign with, under a root that replaced their own.
- **Choice: root and intermediate last 10 years and are not rotated.** The root's key is gone, so the pair is replaced together, and a new root must be handed again to everything that trusts it. The workstation's store follows by itself; a cluster follows once its project names the new root ([trusted roots](trusted-roots.md)).
- **Choice: the system trust store only.** Firefox and Chromium read it on Fedora; on Debian and Ubuntu a browser needs the root by hand. Reopen when someone reports the need.
- **What the limits do not hold,** and is left: Java checks no CA's purpose, OpenSSL's code-signing check does not, Debian's and Ubuntu's GnuTLS ignores the URI limit, and Java's store lags on Debian ([dev-platform/README.md](../dev-platform/README.md#the-ca) lists them). How each client behaves: [trust stores](research/trust-stores.md).

## 7. What it needs from autark8s

The platform adds nothing of its own to a project's clusters. It uses what autark8s itself offers, which an adopter with their own DNS server and private CA uses too.

- **A host flow with no provider.** autark8s installs from any Linux over SSH, by `kexec`; `host add --read-hardware` and `host pull` describe a host with no provider ([install-a-host.md](../docs/procedures/install-a-host.md)). `autark8s hetzner` is a convenience on top of it, and the dev platform never runs it.
- **DNS through an ADI driver.** A cluster's names and API record are written by the `rfc2136` driver ([dns.md](dns.md)); the namespace's DNS service takes the signed updates.
- **A project names its private root in `trust.roots`** for hosts, nodes, the API server's pod and every pod's bundle ([trusted-roots.md](trusted-roots.md)). The sign-in stand-in's certificate, the registry's and the S3 service's are trusted that way. An ACME issuer names the root in its own `ca_roots`, by alias if wanted ([dns.md](dns.md)).
- **Not built, and tracked:** a Git host that is not GitHub for image automation's push (#429).

## 8. Installing it

- **Choice: one package, `autark8s-dev`,** an RPM (Fedora, AlmaLinux) and a deb (Debian, Ubuntu), holding the three programs, the units and the group; no second package for the root daemon, since no one installs one without the other. It is built, signed and published by the packages' own flow ([packaging/README.md](../packaging/README.md)), apart from an autark8s release.
- **Choice: the package turns the engine's socket on for every user,** so a user's first command starts their engine. A socket at rest costs no process.
- **Choice: the group is made once and never removed,** so a removal, a new install or a new version leaves its members. Putting a user in it is the administrator's step, with a new login after it; with lingering on, the group must come first.
- **Choice: systemd-resolved is the administrator's.** The package does not turn it on where a distribution leaves it off (AlmaLinux): it would change the whole workstation's DNS against the distribution's preset. The README's install does.
- **Rule: a live proof runs on the installed package** and installs and removes none of it; one worker at a time holds the test rig's lock, from install to the proof's end ([live-proofs.md](../docs/contributing/live-proofs.md#4-sharing-the-test-rig)).

## 9. What proves it

Each part has a live proof on a real workstation, run on the installed package ([dev-platform/README.md](../dev-platform/README.md#prove-it-on-a-workstation)). The packages are proven on Fedora, Debian, Ubuntu and AlmaLinux. The registry's checks of a slow upstream fail where pasta garbles a connection whose round trip takes a second or more (Ubuntu's and AlmaLinux's), which the README states. Not tried: a workstation with `ufw` or with no firewall, and `podman system migrate` while a namespace is held (stopping the holder's unit and `namespace up` would make the network again).
