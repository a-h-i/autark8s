# The dev platform: findings

Facts looked up or tried for the plan, each with where it came from.

## The OIDC stand-in (2026-12-06)

Ahmed's rule: name an OIDC library if the effort is small, it can imitate variable claim shapes, and it needs little code of ours; otherwise Keycloak.

- **`zitadel/oidc` (Go), the provider package `pkg/op`:** it can put any claim in a token, per client. But a provider needs a storage of our own with about 22 methods (auth requests, codes, tokens, keys, clients, claims) and a login page, which the library leaves out. Its own example storage is about 60 KB of Go across six files. Source: the library's documentation through Context7, and the sizes of `example/server/storage` in its repository.
- **So the library route fails the rule:** the claims are flexible, the code is not little.
- **`navikt/mock-oauth2-server`:** a ready-made OIDC server for tests. MIT, active (last push 2026-11-30), runs standalone as a container (`ghcr.io/navikt/mock-oauth2-server`). Its README lists the authorization code flow with PKCE, and claims set per request from a JSON config, including in the ID token. It runs on the JVM. Source: its README.
- **Not checked for either:** serving the issuer over HTTPS with a certificate from the local CA, which the API server requires; kubelogin against it; a userinfo endpoint with the same claims.

## The mock OIDC server, tried (2026-12-06)

A spike on the workstation, in a temp folder: `ghcr.io/navikt/mock-oauth2-server:6.1.1` in a container, with a JSON config.

- **HTTPS with our own certificate works.** A PKCS12 keystore made from a throwaway CA, named in the config's `httpServer.ssl`. The discovery document names an `https` issuer. The server answered 2 seconds after start and held about 240 MB.
- **kubelogin works against it.** The pinned kubelogin (1.36.5) signed in through the authorization code flow with PKCE, trusting the throwaway CA, with `curl` playing the browser at the login page.
- **Claims come from the config, by the user name typed at the login page.** Three users in one config: one with `roles: [admin]`, one with `roles: [developer]`, one with no `roles` claim. Each ID token carried `iss`, `aud` (the client's ID), `preferred_username`, `roles` as a list, `email` and `email_verified` as configured.
- **The token is signed with RS256,** and its signature verifies against the server's JWKS.
- **The userinfo endpoint returns the same claims** for an access token from the web flow.
- **PKCE is enforced:** a token request with a wrong verifier got HTTP 400.

What it does not do, by design: it knows no clients and no passwords. Any client ID and any redirect address are accepted, and the login page takes a user name only.

Not tried: a Kubernetes API server accepting its tokens, Grafana's sign-in against it, and whether its signing key survives a restart.

## The rescue step in the documented path (2026-12-08)

- **The runbooks reach a host's rescue only through Robot.** `docs/procedures/describe-a-host.md` boots it with `autark8s-robot host rescue <ip> --reset`, and `docs/runbooks/retire-a-host.md` and `recreate-a-host.md` do the same. A host outside Hetzner has no documented way into rescue. Needed: the same steps with no provider specifics, assuming only that the adopter gets the machine into rescue and reaches it over SSH.
- **A lead to verify, not checked:** OpenStack's `sushy-tools` emulates a Redfish BMC for libvirt VMs, which a Redfish stand-in could build on.

## RFC 2136 and `caBundle` at the pinned versions, tried (2026-12-10)

A spike on the workstation, without root: a `kind` cluster, BIND 9.20 taking TSIG updates for `dev.internal`, Pebble as a private ACME CA, and the pinned external-dns (chart 1.24.0, app 0.24.0) and cert-manager (v1.21.3). Upstream sources read at the pinned tags.

- **All three assumptions hold, live.** One Ingress got its record from external-dns and a certificate through DNS-01 from the private CA, which chained to the private root. Deleting the Ingress removed the record.
- **external-dns:** `provider.name: rfc2136`, with the server, port, zone, key name and algorithm as flags. The TSIG secret comes from a Secret through the environment variable `EXTERNAL_DNS_RFC2136_TSIG_SECRET`. The port has no default.
- **external-dns needs `--rfc2136-axfr`** for the platform's `policy: sync`, so the DNS server must allow zone transfers to the key, not only updates. Without `--rfc2136-min-ttl` records have TTL 0.
- **cert-manager:** the solver is `dns01.rfc2136`, with `nameserver`, `tsigKeyName`, `tsigAlgorithm` and `tsigSecretSecretRef`. Its default algorithm is MD5, and it spells them differently from external-dns (`HMACSHA256` against `hmac-sha256`). SHA-256 and SHA-512 are in both.
- **`caBundle` on an ACME issuer is inline only:** base64 of the PEM, no reference to a Secret.
- **cert-manager must be told where to resolve the zone.** It looks up the zone's SOA before presenting a challenge, by default through the cluster's DNS, which does not know `.internal`: the challenge stayed pending. It was issued once the chart values `dns01RecursiveNameservers` and `dns01RecursiveNameserversOnly` pointed at the local DNS server. cert-manager must also resolve the CA's name, and the CA must resolve the zone.
- **Nothing in the platform refuses a third variant:** the check `dns-provider`, the chart's schema and the component registry all take one.
- **What the platform must change:**
  - The issuer's server is fixed to Let's Encrypt and has no `caBundle` (`kubernetes/configs/letsencrypt-dns01/clusterissuer.yaml`).
  - The apps' Certificates name the issuer `letsencrypt-dns01` (Radar, Forgejo, the observability stack).
  - The cert-manager HelmRelease has no provider variants, and the nameserver values belong to it.
  - `autark8s add cluster:tofu --dns` allows only `route53` and `azure-dns` for the cluster's API records (`cli/internal/project/tofu.go`).

Not tried: the platform's `gateway-httproute` source with this provider; the variant under Flux with substitution and a SOPS Secret; Cilium's network policies toward an address on the dev platform's bridge; step-ca as the CA.

## The mock OIDC server against an API server and Grafana, tried (2026-12-10)

A spike on the workstation, without root: the mock server 6.1.1 over HTTPS from a throwaway CA, a `kind` cluster at Kubernetes v1.37.0 with the authentication config the platform's Talos patch renders, the pinned kubelogin (1.36.5), and Grafana 13.4.0 with the platform's generic OAuth settings.

- **The API server accepts its tokens.** The admin lists nodes, the developer is read-only, and a user with no `roles` claim is refused.
- **Grafana signs in against it,** and maps `roles` as the platform configures: Admin, Viewer, and no sign-in without a role.
- **The signing key needs a setting.** The image bundles five RSA keys, which are public, and hands them to issuers in the order they are first asked. `tokenProvider.keyProvider.initialKeys` sets one key of our own, which survives a restart for the first issuer only. So: one issuer per server, with a key the engine generates.
- **A changed key needs no restart of the cluster:** the API server fetches the JWKS again and refuses the old tokens.
- **The platform has no setting for trusting a private CA,** for any issuer with a private certificate:
  - The authenticator the Talos patch renders has no `certificateAuthority`. On Talos the API server's pod reads the node's trusted roots: "A node's trusted roots reach the API server on Talos, tried".
  - Grafana's OAuth settings carry no CA.
  - `autark8s-kubeconfig` passes kubelogin no CA for the issuer. The spike used `SSL_CERT_FILE`.

Not tried: a Talos control plane (the API server ran on `kind`, whose pod sees the node's roots); Radar, OpenBao and Forgejo.

## Drive identity in QEMU, tried (2026-12-10)

A spike on the workstation, without root: QEMU 11.1.3 with KVM, the Debian guest of the host VM test, two NVMe and three SATA drives as 8 TiB sparse files, and the repository's own probe run in the guest.

- **The guest shows the names a host file carries:** `nvme-<model>_<serial>` and `ata-<model>_<serial>` under `/dev/disk/by-id`. The probe wrote the right type, model and capacity for each drive.
- **A SATA SSD needs `rotation_rate=1`.** Without a rotation rate a SATA drive reads as rotational, and the probe writes `hdd`. An HDD takes its rate in rpm.
- **A SATA WWN can be set;** an NVMe drive's EUI-64, NGUID and UUID cannot: the kernel discards them for QEMU's controller. The probe skips both kinds of name, so nothing follows for a host file.
- **Sparse files work:** 8 TiB per drive, far above the free space, booted and showed the declared size.
- **The arguments:** `-device nvme,serial=…` with `-device nvme-ns` and a `model` on the controller; `-device ide-hd,model=…,serial=…,rotation_rate=…` on an AHCI bus.

Not tried: an install and the storage role on these drives; booting through UEFI from them; SMART.

## The network model, tried (2026-12-10)

A spike on the workstation (Fedora 45, NetworkManager, firewalld, systemd-resolved, Docker): root commands run once by hand, then two host VMs started without root on the Debian guest of the host VM test, with the fixture's addresses.

- **The model works as designed.** One VLAN-aware bridge holding the hosts' gateway (`198.51.100.1/24`), one tap per host owned by the user, and a VLAN interface of the bridge holding the vSwitch's gateway (`192.0.2.1/29`, VLAN 4000).
- **The workstation reaches a host directly,** by SSH on its public address, with no port forwarded. Host to host on the bridge works.
- **QEMU runs as the user** on a tap the user owns: `-netdev tap,ifname=…,script=no,downscript=no`.
- **Attaching to a vSwitch is one bridge command.** With `vlan_filtering` on, a tap carries VLAN 4000 only after `bridge vlan add vid 4000 dev <tap>`. Before it, a host's vSwitch address was unreachable from the workstation and from the other host; after it, the attached host answered and the other still did not.
- **Outbound traffic needs two things:** a masquerade rule, in an nftables table of our own, and a way past Docker.
  - **Docker drops it.** Docker sets the policy of the `FORWARD` chain to drop and accepts only its own bridges. Two rules in its `DOCKER-USER` chain, the place Docker gives for exceptions, let the bridge through.
  - **firewalld needed only a zone.** Both interfaces in the `trusted` zone, at runtime; forwarding to the uplink's zone then worked with no policy.
- **Split DNS needs no privileged port.** `resolvectl dns <bridge> 198.51.100.1:5354` with `resolvectl domain <bridge> ~dev.internal` sent only those names to a DNS server run as the user on port 5354. Other names resolved as before. SSH to a host by its `.internal` name worked.
- **What needed root, all of it:** `ip link` and `ip addr` for the bridge, the taps and the VLAN interface; `bridge vlan`; `firewall-cmd`; `nft`; `iptables` for `DOCKER-USER`; `resolvectl`.
- **`br_netfilter` was not loaded.** If something loads it, such as a container runtime for Kubernetes, host-to-host frames on the bridge pass through the firewall too.

Not tried: IPv6; an MTU other than 1500; a firewalld reload or a Docker restart while the network is up, which may remove the runtime rules; a workstation without firewalld, or with `ufw`; the address allow-list and the overlap check; a real host with its own bridges and nodes behind the tap.

## The root daemon on the workstation, tried 2026-12-10

`autark8s-dev-netd` at `3fdcbe5` (#211), installed by its live proof (`dev-platform/tests/net-live/run`) on Fedora 45 with SELinux enforcing, firewalld 2.5.2 and Docker 29.10.1. 54 checks passed, none failed.

- **The six requests work, and each is idempotent.** Two host VMs run by the user on the uplinks reached each other and the internet, and the workstation reached them by address and by `.internal` name.
- **The limits refuse:** a public range, a range that overlaps a route, a VLAN outside 4000 to 4091, a domain outside `.internal`, a resolver off the bridge, and a user outside the group.
- **A firewalld reload and a Docker restart change nothing.** After each, the network worked with no request repeated: the zone binding, the NAT table and the rules in `DOCKER-USER` were all still there. Why they survive was not looked into.
- **A forged source and forwarded IPv6 are dropped,** and the host still reaches the internet.
- **Removal leaves nothing:** no interface, table, rule, zone binding or routed domain.
- **The daemon exits when idle** and the socket starts it again. It runs in the SELinux domain `unconfined_service_t`.
- **systemd cannot give the unit one sysctl path.** `ReadWritePaths=/proc/sys/net/ipv4/ip_forward` beside `ProtectKernelTunables=yes` is refused by SELinux (`mounton` on `sysctl_net_t`), and the unit fails with `226/NAMESPACE`.
- **A single ping right after an unanswered one can fail falsely.** The first leaves a neighbour entry still resolving for about 3 seconds, and the next packet fails with it. A check that expects an answer must retry.

Not tried: a workstation without firewalld or Docker, or with `ufw`; two users with a network each; `br_netfilter` loaded; a real installed host with nodes behind the tap.

## A firewalld reload drops the zone binding (2026-12-11)

Tried by hand on the test laptop (Fedora 45 Server, firewalld 2.5.2), one network with two VMs, with `br_netfilter` loaded and not loaded. It corrects "a firewalld reload changes nothing" above.

- **A reload drops the runtime binding of the network's interfaces to the `trusted` zone, in both cases, and nothing else.** The NAT table, the IPv6 table and the rules in `DOCKER-USER` stay. The bridge falls into the default zone.
- **Without `br_netfilter`,** traffic between two VMs is switched and never reaches firewalld, and a VM still reaches the internet. A VM reaches the workstation only on the ports the default zone opens. The live proof did not test such a port, so it saw nothing.
- **With `br_netfilter`,** traffic between two VMs reaches firewalld's forward chain, and the default zone rejects it.
- **Proven by** binding the bridge to `trusted` again by hand, which brings both back, and unbinding it, which breaks both again.
- **Rules of the daemon's own cannot override it:** a reject in firewalld's chain is final.
- **firewalld takes a wildcard:** `--zone=trusted --add-interface=a8s+` becomes a match on `a8s*`. Tried at runtime only.

## `br_netfilter` and Docker's IPv6 chain (2026-12-11)

Found on #218, in the change that closed it (#234).

- **With `br_netfilter` loaded, Docker's IPv6 forward policy also drops what the bridge switches.** So the root daemon adds an IPv6 exception for traffic that enters and leaves by the same bridge.

## A restart of the workstation (2026-12-12)

Tried once on a test laptop (Fedora 45 Server, SELinux enforcing, firewalld, lingering off), with both daemons installed by hand as `dev-platform/README.md` says, at `main` before the routing change of #289.

- **The engine starts from its systemd user socket with the group.** After the restart the first CLI call started `autark8s-dev-engined.service`, and its process had `autark8s-dev` among its groups. Before the restart, in the session that joined the group, it does not: the user's systemd manager keeps the groups it started with.
- **The record survives and nothing else does.** The namespace was listed `down`, its server `stopped`, with no bridge. The firewalld binding of `a8s+` and the root daemon's socket were there.
- **A start puts everything back.** Starting the server made the bridge, the uplink and the vSwitch's VLAN again. The server answered SSH in about 9 seconds with a new boot ID and the file written before the restart, and answered on its vSwitch address once it tagged the VLAN.
- **A vSwitch is listed `created` while its namespace is `down`.** Its status does not say the VLAN interface is gone.
- **`modprobe -r br_netfilter` deletes every bridge.** It also unloads the `bridge` module, which no bridge device holds in use, and that removes each bridge on the machine, Docker's included. `rmmod br_netfilter` leaves it. Seen in the journal and checked both ways.
- **The Debian 13 cloud image names its uplink `enp0s2`,** not `eth0` as the README's vSwitch example has it.
- **Not tried:** a logout with servers running, two users, and a restart with several namespaces.

## A release candidate's host install on a server (2026-12-12)

`v0.1.0-rc.2` was installed on one dev platform server on a Fedora 45 laptop: 8 CPUs, 16 GiB, two 60 GiB NVMe drives, the Debian 13 cloud image, the project made by the candidate's `autark8s init`.

- **Nested virtualisation works.** Inside the server KVM creates a VM and a vCPU, and `virt-host-validate` passes, warning only about IOMMU and SEV.
- **The runbook's steps ran as written,** from the installed Debian by kexec, with no rescue system. Install 8m48s, host apply 3m02s, a second apply changed nothing.
- **The host came back** after a reboot from inside, a `server reset` and a `server stop` and `start`, each time with the same pools, volume groups and firewall.
- **The interface name and the address stayed the same** from Debian through the installer to AlmaLinux.
- **The seed did nothing after the install:** AlmaLinux has no cloud-init.
- **OpenSSH ignores `HOME`:** a trial that sets `HOME` aside still offers the user's keys and writes the user's `known_hosts`. A trial's `ssh` needs `-F /dev/null`, its own key and its own `UserKnownHostsFile`, as the live proofs use.
- **Not tried:** a VM started on the host.
- **Gaps seen in the dev platform:**
  - A user's systemd session lacks the group `autark8s-dev` until a fresh login, so the engine was started through `sg`.
  - The console is serial only, and the candidate's installer and installed kernel print nothing there.

## The stalled boot upstream (2026-12-13)

The boot stall of [issue 334](https://github.com/a-h-i/autark8s/issues/334) is a QEMU defect, open upstream as [qemu-project/qemu#4581](https://gitlab.com/qemu-project/qemu/-/issues/4581). It is in every release since v10.2.0 and in `master` at v11.2.0-rc4.

- **Cause, traced:** a vCPU thread that polls the main loop's context, as OVMF's writes to its variables make it do, queues the main loop's wakeup poll again and does not submit it. The main loop sleeps and nothing can wake it.
- **Who is hit:** KVM with OVMF and an NVMe or IDE drive. virtio-blk, SeaBIOS and TCG are not.
- **The engine's workaround stays** until a fixed QEMU is what distributions ship: the VM's unit cannot set up io_uring.
- **QEMU's rules for contributions:** issue comments, commit messages and cover letters are written by a person; a small fix made with an AI tool carries an `AI-used-for:` line.

## A fourth release candidate on a server (2026-12-13)

rc.4 on one server, as rc.2 before it. Logs are on the test laptop, in `.planning/rc4-host-trial/`.

- **Reading a server's hardware works:** `autark8s add host --read-hardware` and `autark8s host pull` name both NVMe drives by the serials the engine sets (`nvme-<model>_<serial>`), and leave the seed's CD-ROM out. After the install only `memory_mib` changes.
- **The serial console arguments work,** when given as JSON. In the `key=value` form Ansible splits the value at the space, and the installed system gets `console=tty0` only.
- **Those commands use the user's own SSH configuration.** A project has no setting for it, so a trial keeps its own `HOME` and wrappers to stay out of `~/.ssh`.
- **Gaps of the dev platform, unchanged:** the user's systemd manager does not get the new group until the next login; a server lives only as long as the user's session without lingering.

## The shared test laptop (2026-12-11, 2026-12-13)

- **Two live proofs collided.** Two workers each started a live proof on the test laptop in the same second, and one's cleanup removed the other's install. The same afternoon the proofs' firewalld and Docker restarts very likely took down another project's containers there.
- **Three pre-push hooks at once,** each using every core, took the laptop to a load of 105.
- **The pre-push hook checks only the tip of each pushed branch** (#396). Only the hook's header and the docs said "each commit".

## A cluster on two dev platform hosts (2026-12-13)

The documented path of a new project, from `autark8s init` to Flux syncing, on two dev platform servers on a test laptop (Fedora 45, 20 CPUs, 62 GiB, SELinux enforcing, firewalld and Docker running). The dev platform at `68eb6cd`; the CLI, the modules and the Kubernetes artifact at `v0.1.0-rc.4`, the newest release candidate, the CLI installed with `mise use -g github:a-h-i/autark8s@0.1.0-rc.4`. Logs are on the test laptop, in `.planning/dev-platform-cluster-spike/`.

- **The whole path ran,** with seven recorded workarounds, in 55 minutes of wall clock from the first server to every Flux layer Ready:
  - Two servers, each 6 CPUs, 16 GiB, NVMe 60 and 100 GiB, the Debian 13 cloud image, in one namespace (`10.79.0.1/24`) with a vSwitch on VLAN 4000. Proven.
  - Both hosts described with `add host --read-hardware`, installed (in parallel: 11m19s and 11m36s), unlocked (9 s each) and applied (4m23s and 4m26s). Proven.
  - Cluster `dev`: one control plane on host-1 and one worker on host-2, on the vSwitch, made by `autark8s-tofu dev apply` as Talos v1.14.7 VMs nested in the host VMs: 19 resources in 5m14s, Kubernetes v1.37.3. A second plan showed no changes. Proven.
  - `autark8s-cluster-bootstrap dev` in 1m42s: Cilium 1.20.5, two nodes Ready, the security policies, the Flux Operator. Proven.
  - Flux: the platform's artifact pulled from `ghcr.io` and its cosign signature checked; `infra-controllers`, `infra-configs`, `apps` and the 9 HelmReleases Ready. A ConfigMap pushed to the repository was applied 82 s later. Proven.
- **The smallest topology the platform accepts** is one control plane VM on one host, with no vSwitch; `add cluster:topology` writes it (2 vCPU, 6 GiB). Not tried: its control plane keeps the scheduling taint, so it has nowhere to run Flux. The spike ran one control plane (2 vCPU, 6 GiB) and one worker (2 vCPU) instead.
- **A 4 GiB worker is too small.** Talos keeps about 1.6 GiB, and Alloy (1 GiB), Cilium (832 MiB) and two Flux controllers took 98% of the rest. Six pods, Flux's source and helm controllers among them, stayed Pending for 14 minutes. At 7.5 GiB everything was Ready 3.5 minutes later, with 2.9 GiB in use on the worker and 2.0 GiB on the control plane.
- **Changing a VM's memory restarts it.** The plan said "update in-place"; the apply took 52 s and the worker rebooted, with no drain.
- **Sizes:** the spike held about 19 GiB of the laptop's memory at the end (QEMU 19.3 GiB: the hosts preallocate the nodes' memory) and 14 GiB of disk for 320 GiB of sparse drives. Load peaked near 8 during the parallel installs and settled under 3. The smallest workstation that fits this run is 32 GiB and 8 CPUs, with the hosts cut to 12 GiB each and a 4 GiB reserve; that cut was not tried.

### What each outside party was asked for

- **Git host:** a throwaway bare repository behind sshd in a rootless Podman container on the namespace's gateway, `ssh://git@10.79.0.1:2222/…`, user `git` with `git-shell`, the admin's and the deploy key's public keys. Flux reached it from the pods. It needed the host's key in Flux's Secret: the bootstrap writes GitHub's keys only (`autark8s-tools/bin/autark8s-cluster-bootstrap:215`). A stand-in must give an SSH URL, accept a deploy key read-only, and publish its host key where the bootstrap can take it.
- **DNS provider:** the dev platform's DNS service, as it is. One record was needed: the API name `k8s.dev.spike.internal` to host-1, where its API proxy listens. The root writes it only for Route 53 or Azure DNS, so it went in by `nsupdate` with the namespace's key. Hosts and nodes resolved through the first gateway, which the project names as both `primary` and `secondary`: the inventory refuses one alone. The base cluster runs no external-dns.
- **Public CA:** nothing. The base cluster installs cert-manager with no issuer, so running without certificates broke nothing on this path. The HTTPS routes component, which would need an issuer, was not tried.
- **Object storage:** the roots demand an S3 backend (`cli/internal/project/tofu/versions.tf.tmpl:7`) and `state set` an https endpoint (`cli/internal/project/state.go:42`), so local disk was not possible. A stand-in ran instead: versitygw on `https://10.79.0.1:9000`, with a throwaway self-signed certificate that OpenTofu trusted through `SSL_CERT_FILE`. MinIO's images are no longer pullable. A stand-in must speak S3 over HTTPS with a certificate the workstation trusts; no locking is used.
- **Container registry:** `ghcr.io` (the artifact, the modules, Flux), `quay.io` and others for the charts' images, `factory.talos.dev` for the Talos ISO and installer: all public, reached through the hosts' NAT. Nothing private was needed.
- **Identity provider:** nothing. With `talos/oidc.yaml` left at its placeholders the API server runs with no OIDC authenticator, and the admin kubeconfig from `autark8s-kubeconfig` worked.

### The order for the remaining services

1. **A Git host.** Every cluster syncs from one, the run needed a hand-built one, and the bootstrap must learn its host key. Small: sshd and a bare repository.
2. **Object storage, with a private CA.** The roots refuse local state and plain HTTP, so every cluster needs it before its first plan. Its certificate is the first thing that needs the CA, and the same CA is what an issuer and an identity provider need next.
3. **An RFC 2136 path for the cluster's API record.** The DNS service is there; only the root's record and external-dns lack a variant. Until then one `nsupdate` per cluster does it.
4. **A private issuer for cert-manager,** once a cluster takes HTTPS routes: the CA from step 2, as an ACME server.
5. **An identity provider,** for people signing in; the admin kubeconfig needs none.
6. **A registry,** last: the public ones served everything.

### Faults, each an issue draft in the spike's folder

- **The engine's DNS check failed in Podman** when the engine ran from a systemd user unit: `disk I/O error: bad file descriptor` from Podman's state. The engine leaves `LISTEN_FDS` and `LISTEN_PID` to its children; unsetting them fixed it. The trigger was not reproduced by hand.
- **A namespace in a private range cannot serve a cluster.** The hosts' firewall lets nodes out only to addresses outside 10/8, 172.16/12 and 192.168/16, so nodes could not reach the DNS service or the Git host on `10.79.0.1`. One accept rule per host got past it. A documentation range, as the fixture uses, would not hit it (not tried).
- **The libvirt provider fails on the host key the install records:** `knownhosts: key mismatch` with only the ED25519 key in known_hosts. It also reads the user's real `~/.ssh/known_hosts`, whatever `HOME` says (seen with strace; nothing written).
- **The bootstrap trusts only GitHub's SSH host keys** (above).
- **A cluster without an Alloy writer fails `alloy-syntax`**, though the quickstart lists the writer as optional.
- **`autark8s-ansible` exits 0 when the inventory fails** and no host runs.
- **Putting a cluster on a vSwitch is documented only through Hetzner Robot;** the dev platform's `vswitch create` and `attach` stood in.
- **The smallest accepted cluster has nowhere to schedule** (above).

Seen and not faults of rc.4's path: `add cluster:tofu` and `add cluster:kubernetes` need `--modules` and `--artifact --tag` at rc.4, and the second pins no digest; main's quickstart already describes the fix (#385). The quickstart runs `mise run check` before `autark8s-tofu init`, when `tofu-validate` fails for want of a lock file. The installer printed nothing on the serial console between kexec and the passphrase prompt, where rc.4's trial saw its output.

### What the spike changed on the laptop, all removed

The network daemon, the group `autark8s-dev`, the firewalld binding of `a8s+` (permanent and runtime, no reload), the engine as a transient user unit through `sg` (#386), the namespace, its servers and vSwitch, two containers and three images. Lingering was already on. `br_netfilter` was not loaded and nothing loaded it.

### Not tried

- A namespace in a documentation range; a cluster of one control plane only; a second bootstrap (it would write GitHub's keys back over the stand-in's).
- Any optional component: TopoLVM, Envoy Gateway, external-dns, a cert-manager issuer, CloudNativePG, OpenBao.
- A Talos or Kubernetes upgrade, a node replaced, a host rebooted under the cluster, `autark8s-ansible host --apply` again (it would remove the extra firewall rule).
- Sign-in through an identity provider; the observability ingest (Alloy wrote to an address that does not exist).
- The engine installed from its systemd socket unit, which needs a fresh login for the group.

## Soft Serve as the Git service (2026-12-13)

Tried on the test laptop: Soft Serve v0.12.4 (`docker.io/charmcli/soft-serve`, built 2026-10-23) in rootless Podman 6.2.1, and Flux 2.10.1, the version the platform pins, in a kind cluster. Logs are on the test laptop, in `.planning/dev-platform-git-service/spike/`.

- **It runs as a service does.** On the host's network with only its SSH listener, by three environment switches; the image is 60.7 MB and it holds 14 to 17 MB of memory at rest. No config file is needed. Proven.
- **A new server is open:** anyone may read, with or without a key. Two settings close it (`anon-access no-access`, `allow-keyless false`), set before a repository exists. Proven.
- **It can start closed:** `SOFT_SERVE_ANON_ACCESS` and `SOFT_SERVE_ALLOW_KEYLESS` in its environment override those settings on every check, from the first start; the `settings` command then warns and changes nothing that applies. Proven in the build of #432.
- **Access is per repository:** a key is a user, and a user is a collaborator of a repository as read-only or read-write. With both settings closed, a read key clones and cannot push, a write key does both, and an unregistered key or none gets nothing. Proven.
- **A registered key, a read key too, can make a repository** and push to the one it made. It cannot change another repository, a user or a setting. No setting stops it. Proven.
- **It is driven over SSH with an admin key,** with no terminal: `settings`, `repo create`, `user create`, `repo collab add`, `user delete`. The first admin key comes from `SOFT_SERVE_INITIAL_ADMIN_KEYS`, on the first start only. Adding what exists fails, so a caller lists first. Proven.
- **The host key** is ed25519, in the data folder, the same after a restart and in a new container on the same data. One placed there before the first start is used. Proven.
- **Key types:** the platform's deploy key is ed25519 (`autark8s-tools/bin/autark8s-deploy-key-init`). Soft Serve took ed25519, RSA and ECDSA. Proven.
- **Flux reads from it:** a GitRepository over `ssh://` on a port that is not 22, with `identity` and `known_hosts` in its Secret, was Ready. Proven.
- **Flux pushes to it:** an ImageUpdateAutomation committed through a second GitRepository with a write key over SSH and no `provider: github`. With a read key in its place the source stayed Ready and the push failed as not authorized, with no commit. Proven.
- **sshd with `git-shell` and an 11-line forced-command wrapper** passed the same access checks, on the workstation and not in a container. It needs an image with sshd and git.
- **Not tried:** a cluster on a dev platform host with the Flux Operator, and Soft Serve's data across an upgrade.

## A private root in the system trust store, tried (2026-12-14)

Tried in rootless Podman containers of Fedora 45, Debian 13 and Ubuntu 26.04, with a root made by Go's `crypto/x509`: a critical name constraint permitting names under `internal` and the allowed address ranges. The program and logs are on the test laptop, in `.planning/dev-platform-private-ca/spike/`.

- **Trusted with no setting, once the store is rebuilt:** curl, a Go program, OpenTofu 1.13.11, git, Python and Podman, on all three.
- **The limit is enforced by every client tried,** directly and through an intermediate: a certificate for `x.dev.internal` or an allowed address is accepted, one for `example.com` or an outside address is refused. No client refused the root for the critical extension.
- **The address ranges must be in the limit.** With the name limit alone, a certificate for any address is accepted.
- **An intermediate need not repeat the limit.**
- **A certificate's subject must be empty or a DNS name.** GnuTLS, which Debian's git uses, refused one with another common name under the limit.
- **The store differs by family,** about 2 seconds each:
  - Fedora: `trust anchor`, or a file in `anchors/` and `update-ca-trust`.
  - Debian and Ubuntu: a file in `/usr/local/share/ca-certificates/` and `update-ca-certificates`, with `--fresh` on removal. `trust anchor` fails there.
- **Removal works for all.** A running Go or Python program keeps the roots it loaded until it restarts; a Go program also misses an added root until then.
- **Browsers:** Firefox and Chromium trust the system store on Fedora. On Debian neither does: each needs a write to a per-user NSS store, which needs no root, or for Firefox a policy file, which does. Firefox's switch for enterprise roots did not work there.

Not tried: browsers on Ubuntu, which are snaps; a running browser seeing a change; a real registry pull or provider download, since only the TLS step ran; certificates from a real ACME server; Node clients; other distributions. Java is under "The chain of two, tried".

## The chain of two, tried (2026-12-14)

Tried with #455's build, after the owner's choice (option c): the root daemon makes the root and signs the engine's intermediate; both carry the critical name constraint (DNS and the allowed ranges, email addresses and URIs only under `.internal`) and server authentication only. Leaves were signed by the intermediate, which the server sent or the verifier was given. Run on the test laptop (Fedora 45, Temurin 27 from SDKMAN with a scratch trust store of the root alone) and in rootless Podman containers of Fedora 45 (OpenJDK 27), Debian 13 (OpenJDK 21, `ca-certificates-java`) and Ubuntu 26.04 (OpenJDK 25). The logs are on the test laptop, in `.planning/dev-platform-private-ca/build/`.

- **Java holds a server certificate to the limit on the intermediate,** in all four: leaves for `example.com` and `8.8.8.8` refused ("name constraints check failed"), leaves for `x.ca-live.internal` and `198.51.100.7` accepted over TLS. With the root alone, Java had accepted every name (the review of #455).
- **curl, Go, OpenTofu 1.13.11, git, Python and Podman** accept the two leaves within the limit and refuse the two outside it, on all three distributions, with the intermediate sent by the server.
- **Leaves for other purposes,** against the system store:

| Leaf                                    | Go      | NSS (Fedora) | OpenSSL                                                                                                                              | GnuTLS                                                                         | Java                                     |
| --------------------------------------- | ------- | ------------ | ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------ | ---------------------------------------- |
| Email `ceo@example.com`                 | refused | refused      | refused                                                                                                                              | refused                                                                        | refused                                  |
| Code signing, `O=Example Corp`          | refused | refused      | refused given Fedora's code-signing bundle; **accepted** through OpenSSL's default paths on Fedora (4.0.3), and on Debian and Ubuntu | refused                                                                        | **accepted**                             |
| Client `CN=admin`                       | refused | refused      | refused                                                                                                                              | refused                                                                        | refused (the subject read as a DNS name) |
| Client `CN=Example Admin`               | refused | refused      | refused                                                                                                                              | refused                                                                        | **accepted**                             |
| Client for `x.ca-live.internal`         | refused | refused      | refused                                                                                                                              | refused                                                                        | **accepted**                             |
| Server with only `https://example.com/` | refused | refused      | refused                                                                                                                              | refused on Fedora (3.8.14); **accepted** on Debian (3.8.9) and Ubuntu (3.8.12) | refused                                  |

- **So the intermediate closes:** Java's name gap, and GnuTLS's client gap (GnuTLS checks an intermediate's purpose, not a trust anchor's).
- **Still open:** Java checks no CA's purpose, and holds a subject to the DNS limit only when it reads as a DNS name. OpenSSL does not check a CA's purpose for code signing, which Debian's single bundle and Fedora's default OpenSSL paths, the TLS certificates, expose. Debian's and Ubuntu's GnuTLS ignore the URI limit.
- **Java's store on Debian keeps a removed root.** `update-ca-certificates --fresh` does not take it out of `/etc/ssl/certs/java/cacerts`; Ubuntu's does. On a workstation the daemon's sandbox stops the hook entirely (the review of #455).

Not tried: browsers against the chain; a CA below the intermediate in a real ACME service (the rule's unit tests sign one).

## IPv6 and other names under the limit, tried (2026-12-14)

Tried after the second review of #455, which found that Debian's and Ubuntu's GnuTLS accepted a server leaf of the intermediate for an IPv6 address. Chains of a root and an intermediate like the rule's, made in scratch, with the root as the only trust anchor; leaves signed by the intermediate, each asked of OpenSSL (`-verify_ip` or `-verify_hostname`), GnuTLS (`certtool --verify-hostname`), NSS (`certutil -V`), Go (`Verify` with the name) and Java (PKIX validation and `HostnameChecker`). On the test laptop (Fedora 45: OpenSSL 4.0.3, GnuTLS 3.8.14, NSS 3.134, Temurin 27) and in rootless Podman containers of Fedora 45 (OpenSSL 4.0.4, OpenJDK 27), Debian 13 (OpenSSL 3.5.10, GnuTLS 3.8.9, OpenJDK 21) and Ubuntu 26.04 (OpenSSL 3.5.5, GnuTLS 3.8.12, OpenJDK 25). The program and results are on the test laptop, in `.planning/dev-platform-private-ca/build/`.

- **With IPv4 ranges only, Debian's and Ubuntu's GnuTLS accept every IPv6 address:** `::1`, `::`, `2606:4700:4700::1111`, `100::1`, the IPv4-mapped `::ffff:8.8.8.8` and `::ffff:198.51.100.7` (as 16 bytes; Go's encoder writes a mapped address as 4), the IPv4-compatible `::8.8.8.8`, NAT64 `64:ff9b::808:808` and 6to4 `2002:808:808::1`. Every other client on all three systems refuses them; Fedora's GnuTLS too.
- **Three forms of closing it:**

| Added to the limit   | IPv6 leaves refused                                               | What stays open  | IPv4 and `.internal` leaves |
| -------------------- | ----------------------------------------------------------------- | ---------------- | --------------------------- |
| Excluded `::/0`      | all, by every client; Java takes a mapped allowed address as IPv4 | nothing          | accepted, by every client   |
| Permitted `::/128`   | all but `::`                                                      | the address `::` | accepted, by every client   |
| Permitted `100::/64` | all but that prefix                                               | `100::/64`       | accepted, by every client   |

- **The rule excludes `::/0`.** With it, of 20 leaves times 5 verifiers on each of the four systems, the three within the limit (`x.ca-live.internal`, `X.CA-LIVE.INTERNAL`, `198.51.100.7`) are accepted by all five, and every IPv6 leaf is refused by all five but one: Java takes `::ffff:198.51.100.7`, since it reads an IPv4-mapped address as the IPv4 address, here within the limit. It refuses `::ffff:8.8.8.8` by the limit. A leaf with only a hand-made alternative name and no subject needs that name marked critical, or Java refuses it as malformed before the limit.
- **Other names on a server leaf, refused by every client on all three systems:** an address in a DNS name (`8.8.8.8`, `::1`), an outside address or a public name only in the common name (`8.8.8.8`, `2606:4700:4700::1111`, `EXAMPLE.COM`), an upper-case public DNS name, a URI at an address (`https://8.8.8.8/`, `https://[::1]/`), a common name `example.com` beside a DNS, email or URI name under `.internal` or a registered ID, and an SRV name `_https.example.com` or a directory name `CN=example.com` as the only name.
- **One accepted by NSS's own TLS check only:** a common name `example.com` with an allowed address as its only alternative name. `certutil -V` accepts the chain; over TLS, NSS's `tstclnt` (NSS 3.135, Fedora) accepts it for `example.com` and answers. The same check refuses the other forms above with "not permitted to issue a certificate with this name" or "requested domain name does not match".
- **The browsers refuse it.** In a Fedora 45 container with the root in the system store (`update-ca-trust`) and a server presenting the leaf and the intermediate at `example.com` through `/etc/hosts`: Firefox 162, driven over Marionette with a new profile, reaches `about:certerror` with `SSL_ERROR_BAD_CERT_DOMAIN`; Chromium 159 headless fails with `ERR_CERT_COMMON_NAME_INVALID`. Both load the page of a leaf for `x.dev.internal` from the same setup, and Firefox gives `SEC_ERROR_CERT_NOT_IN_NAME_SPACE` for a leaf whose DNS name is `example.com`.
- **Who uses NSS's own check, read from package dependencies, not run:** on Fedora 45, 46 packages link NSS's libssl (`libssl3.so`). Gecko programs (Firefox, Thunderbird, SeaMonkey, IceCat) use their own verifier. `nss-tools` holds `tstclnt`. libpurple and `purple-sipe` (Pidgin's NSS plugin) and `nordugrid-arc` are TLS clients that may rely on it. 389-ds, Dogtag, corosync, fence-virtd, systemtap, libreswan and `lighttpd-mod_nss` are servers or cluster tools with their own certificate databases. The rest use NSS for signatures, keys or disk encryption: `evolution-data-server` (S/MIME; its TLS goes through GLib), `xmlsec1-nss`, `volume_key`, `libblockdev-crypto`, `ecryptfs-utils`, `liboauth`, `k2hash`. On Debian 13 and Ubuntu 26.04, `libnss3`'s `libnssckbi.so` is Mozilla's built-in roots, not p11-kit, so NSS there does not trust the root.

Not tried: IPv6 over a TLS connection with the clients the spike tried, beyond NSS's `tstclnt`; an address of odd length in a certificate; Thunderbird; libpurple and the other NSS clients above.

## Which parts of autark8s need a private root (2026-12-14)

Read in the repository and in upstream sources at the pinned versions, not run. A pod does not read its node's trust store: each image carries its own.

- **The platform sets a private CA nowhere today,** and nothing spreads a CA bundle through a cluster: no trust-manager, no shared ConfigMap.
- **Talos:** the authenticator the Talos patch renders has no `certificateAuthority`; the field exists at Kubernetes v1.37. Talos v1.14.7 has a trusted roots document for the node, which serves image pulls; the module renders none.
- **Flux:** the OCI source of the platform artifact takes a CA through `certSecretRef`.
- **cert-manager:** the issuer's `caBundle` (#147).
- **Object storage clients, each with a key of its own:** Loki, Mimir and Tempo take a file path; the Postgres backups take a Secret reference, `endpointCA`; the OpenBao snapshot job has no key and would take an environment variable.
- **Sign-in clients:** Radar's chart has `auth.oidc.caCert`; OpenBao takes a PEM, written only when a cluster is new; Grafana's key was not confirmed; Forgejo's sign-in is set in the project, with no key found.
- **Hosts and remote clusters:** Alloy sends to the cluster's ingest over HTTPS with no TLS setting, and no role manages a host's trust store.
- **The workstation's tools read the system store.** `flux pull artifact` and `cosign verify` have no CA flag at the pinned versions.

Not checked: Mimir's and Tempo's keys at the pinned versions, read on `main` only; Alloy's field names; the snapshot job's variable.

## step-ca below the engine's intermediate, tried (2026-12-15)

Tried on the test laptop in rootless Podman and a `kind` cluster: step-ca 0.30.2 (`docker.io/smallstep/step-ca`), BIND 9.20 configured as the DNS service is, cert-manager v1.21.3, and a chain made with `dev-platform/internal/rootca`: the root with no key, the engine's intermediate, and a CA below it with path length 0. The programs and configuration are on the test laptop, in `.planning/dev-platform-acme/spike/`.

- **step-ca runs with a CA it is handed,** and a root it holds no key of. Its certificate file must hold both CAs, its own first: then every certificate it issues, and its own endpoint, come with the whole chain. With its own CA alone the engine's intermediate is missing from both.
- **The limits hold through three levels.** curl, a Go program, GnuTLS, Java with only the root in its store, and OpenTofu for names accept `x.dev.internal` and `*.s3.dev.internal`, and refuse `example.com`, an outside address and an IPv6 address, with the limit on the two upper CAs alone.
- **step-ca refuses an outside name itself,** when the certificates it holds carry the limit, and refuses to start with a name of its own outside it. Its default certificate, for server and client authentication, passes under a CA for server authentication only.
- **The DNS-01 challenge works against BIND with a TSIG key,** for a name and a wildcard. A member with an account and a namespace's key gets certificates only for names in a zone that key may update, inside the limit.
- **step-ca asks its container's resolver,** on port 53, unless `--resolver=<address>:<port>` names another; no setting of its configuration file does. Tried with 0.30.2: the lookups go to that address alone.
- **An address in a certificate needs http-01 or tls-alpn-01:** the requester must hold port 80 or 443 on that address while step-ca connects.
- **The engine's client:** `golang.org/x/crypto/acme`, already a dependency, with about 100 lines for the RFC 2136 update. lego adds 20 modules.
- **cert-manager v1.21.3 got certificates for a name and a wildcard,** with the root as `caBundle`, the `rfc2136` solver with `HMACSHA256`, and `dns01RecursiveNameservers` with `dns01RecursiveNameserversOnly`. The Secret's `tls.crt` holds both CAs; its `ca.crt` is empty.
- **A certificate lasts 24 hours by default and at most,** until the provisioner's claims say otherwise. Renewal is a new order with a new challenge.
- **As a service:** about 15 MB of memory, under a second to start, a 146 MB image. It keeps its accounts across a restart. With a configuration written by hand it has no admin API and no password, and one provisioner, which issues only after a challenge. Anyone who reaches its port can make an account.

Found while building it (#516, 2026-12-15):

- **step-ca's program carries a file capability,** so a container that drops `NET_BIND_SERVICE` cannot start it: `Operation not permitted`.
- **An order for an address is offered no challenge** when the provisioner allows DNS-01 alone, so it is never issued.
- **Its own endpoint's certificate lasts 24 hours** whatever the provisioner's and the authority's claims say. step-ca renews it itself.
- **Another user can answer for BIND on a high UDP port while BIND runs.** BIND sets `SO_REUSEADDR` on its UDP sockets, Linux then lets any user bind the same address and port, and the newest socket gets the queries. With step-ca's lookups on such a port, another user ID got a certificate for a name of the namespace.
- **BIND and step-ca on one pasta network:** the lookups stay on its loopback. Queries from a server and from the workstation still reach BIND with their own source address, so its limits by range hold. pasta's `--dns-forward` and `--dns-host` lead to systemd-resolved's stub.
- **A container that joined another's network is lost with it.** Podman refuses to remove the first while the second exists, unless told `--depend`. With systemd's `Restart=always` on the second, both are back about 4 seconds after a crash of the first. A container that joins one on the workstation's network is on the workstation's network too, with its resolver. While systemd keeps trying to start the second, it keeps the first's stopped unit, named in `After=`, and refuses a new unit of that name.
- **step-ca's name policy:** it is read from `authority.policy` alone, and ignored on a provisioner in the file. `*.<zone>` holds one label, and an empty list allows every name. A template of the provisioner's that calls `fail` refuses any other name when the order is finalized, with every challenge valid.
- **pasta gives a container the workstation's own address** by default. With only a gateway's address on the workstation and no route, connections from outside the container then time out; with a fixed link-local address they arrive.

Renewal with short lifetimes, tried in real time on the test laptop (#516, 2026-12-15), with no clock moved:

- **How the lifetimes were shortened,** for that run alone:
  - Its endpoint's: no setting does it, since 24 hours is fixed in step-ca's code. step-ca 0.30.2 was built from its source with that one value set to 5 minutes; the code that renews was as released.
  - The certificates it issues: the engine's lifetime, the default and the most, set to 5 minutes, and the 10 days before the end at which the engine replaces one set to 100 seconds, the same third.
  - step-ca dates each certificate a minute back, so each reads as 6 minutes long.
- **step-ca renews its endpoint's certificate** with about a third of its life left, with no restart. Over 13 minutes it served five, each with a new serial and new dates. A new connection every 5 seconds, 154 in all, with curl and the system trust store alone, was accepted each time, also after the first two certificates had expired. A client then still got a certificate, under the same CA.
- **The engine replaces a certificate that expired.** As at a service's start, it kept the first with 2 minutes left. Ten seconds after that one's end, when curl refused it, the engine got another with a new key. It replaced that one, still valid, with 90 seconds left, and curl accepted the third.
- **Not shown by it:** the released image over its 24 hours, and the engine's 30 days.

Not tried: an address through OpenTofu.

## RustFS as the S3 service, tried (2026-12-15)

Tried on the test laptop for #535, in rootless Podman 6.2.1 on a pasta network: RustFS 1.0.7 (`docker.io/rustfs/rustfs@sha256:69bd3c4d…`, an index for amd64 and arm64) with a throwaway chain of three, curl, the AWS CLI 1.46.3 and OpenTofu 1.13.11. Every point of the build's first task held.

- **It runs rootless with a read-only root,** as root of its own user namespace, with every capability dropped and no new privileges. It writes to its data folder alone. The image's entry point and its user 10001 are not used: files belong to the user.
- **Memory:** idle, its cgroup holds 31 MB (113 MB resident, of which 26 MB is its own). A minute after a put and a get of 200 MB, the cgroup holds 274 MB, page cache included, and 167 MB is resident. **The image** is 360 MB, 139 MB compressed. It is ready in under a second and stops in 0.3 seconds.
- **Ports:** with the console off, 9000 is the only one it listens on, also inside its network.
- **Settings it needs:** `RUSTFS_CONSOLE_ENABLE=false`; `RUSTFS_CHECK_UPDATE=false`, or it asks the Internet for a newer version; and an empty `RUSTFS_OBS_LOG_DIRECTORY`, or it fails to write its logs under a read-only root. The key pair can come from files, and is not in its log.
- **Buckets answer by path and by name** with `--server-domains`, under the wildcard certificate, for any region a request is signed for.
- **The certificate:** it serves the whole chain of the file it is handed, over TLS 1.3. It reads the file as it starts: a new one is not taken while it runs, nor on SIGHUP. `RUSTFS_TLS_RELOAD_ENABLE=true` with `RUSTFS_TLS_RELOAD_INTERVAL` has it read the file again without a restart.
- **Versioning is as S3 specifies.** While suspended, a write makes or replaces the version `null` and the earlier ones stay; a delete leaves a marker of version `null`.
- **Object lock:** a bucket made with it has versioning on, and refuses to suspend it (`InvalidBucketState`). A version under compliance mode or a legal hold cannot be removed, with the bypass header either; one under governance mode can with it.
- **Object lock can be turned on later through S3** on a bucket whose versioning is on, as AWS allows. On one whose versioning is not, it is refused.
- **OpenTofu keeps its state** with the backend settings `autark8s` writes. `use_lockfile` works too: a conditional write (`If-None-Match: *`) is refused the second time.
- **Refused:** another secret (`SignatureDoesNotMatch`), an unknown or the default access key (`InvalidAccessKeyId`), no key (`AccessDenied`). Without a key, `/health`, `/health/ready` and `/minio/health/live` answer 200, and `/rustfs/admin/v3/oidc/providers` an empty list; the admin, metrics, profile and RPC paths answer 403.
- **`delete-bucket` refuses one with an object, a version or a marker** (`BucketNotEmpty`). `create-bucket` of one that exists answers success.
- **Names:** `rustfs`, upper case, `_` and fewer than 3 characters are refused, and dots are taken. A bucket `health` can be made, but listing it by path fails, since `/health` is RustFS's own; by name it works.

Found while building it (#535, 2026-12-15):

- **The AWS CLI from PyPI does not read the system trust store.** It carries its own list of CAs, and takes the system's from `AWS_CA_BUNDLE`.
- **The workstation stops resolving a namespace's names when its last server stops or is removed.** The bridge then has no carrier, and systemd-resolved drops the link's DNS scope, though its server and domains stay set; `namespace up` does not bring it back, a running server does. A bridge that never had a port counts as having a carrier, so this does not show before the first server. The services still answer on the gateway's address. It is so for every name of the namespace, and was before the S3 service.
- **systemd-resolved keeps a missing name for 60 seconds,** the zones' negative lifetime, so a name looked up just before its record is added stays unknown that long.

Not tried: Debian and Ubuntu; a restart of the workstation; the arm64 image; Loki, Mimir and Tempo as clients.

## A namespace's network in a network namespace of its user, tried (2026-12-16)

A spike by hand on Fedora (kernel 7.3, Podman 6.2, pasta 2026-12-04), for decisions.md, "A namespace is a network namespace of its user, and root keeps one link to it". Nothing of it is in the code. Every point held, with no workaround.

- **The namespace:** `podman unshare unshare -n sleep infinity` as a unit of the user's systemd session holds it. Another process of the user enters it with `podman unshare nsenter --net=/proc/<pid>/ns/net`; plain `nsenter` is refused, since Podman's user namespace must be joined first.
- **Inside, with no root:** a bridge, a tap on it, addresses, forwarding, an nftables table, and `net.ipv4.ip_unprivileged_port_start`.
- **Root's link:** root makes a veth and moves one end in by the holder's PID. The workstation then reaches an address on the bridge inside by a route over the link, also with strict reverse-path filtering on it.
- **Whose a namespace is:** the kernel answers it. `NS_GET_USERNS` on the namespace, then `NS_GET_OWNER_UID`, gave the user's UID. `lsns` names the first process it finds, so it is no check.
- **The carrier:** the bridge inside has one while the link is up, with no server running.
- **Names:** the pinned BIND as a rootless container joined to the namespace, on its own address and port 53. With `resolvectl dns`, `domain ~<suffix>` and `default-route false` on the link, the workstation resolves the namespace's names and sends no other name there. The rule goes with the link.
- **A server:** QEMU with KVM, started inside on a tap the user made, booted and was reached from the workstation by `ping` and `ssh`.
- **The way out:** `pasta --userns … --netns … --config-net`, with no inbound port, gives the namespace its default route. From the server, lookups, HTTPS and `ping` worked, with no NAT inside. A download of 100 MB ran at 39 MB/s against 40 MB/s on the workstation; the WiFi was the limit.
- **Two services:** a second container on another address of the bridge, on port 80, was reached by name from the workstation and from the server.
- **Another user of the workstation** cannot enter the namespace, open it, or bind an address of it: the addresses are not the workstation's. They can reach the services over the route, as they reach a gateway's ports today.
- **firewalld:** the link needs no zone of its own. In the default zone the workstation reaches the namespace, and a server does not reach the workstation's own services.

What to know for a build:

- **pasta copies the workstation's address and default route into the namespace,** unless it is given others. A namespace's subnet that overlaps the workstation's network would break.
- **pasta passes no ICMP but echo,** so `traceroute` from a server shows nothing past the workstation's router, and nothing comes in from outside.
- **A container joined to the namespace shares all of it** with the other services: an address of its own is an address on the bridge, not a network of its own.
- **A namespace that is made again is another namespace:** every container and server in the old one must be made again.
- **`podman unshare` forks,** so the unit's main process is not the holder: the engine must keep the holder's own PID.

Tried by hand before the build (2026-12-16), each of which holds:

- **A VLAN-aware bridge and a vSwitch inside,** made with the daemon's own commands. Two servers whose taps carry VLAN 4000 reached each other and its gateway on it; a third that tagged the VLAN itself reached nothing until its tap carried it. The workstation and a server not attached reached an address on the vSwitch through the gateway.
- **Four servers going out through one pasta at once:** lookups, `ping`, 240 HTTPS requests of 240, and two downloads side by side at 52 MB/s together. With no WiFi in the way, from the workstation itself, pasta gave one server 195 MB/s and four servers 50 MB/s each: about 1.6 Gbit/s for the whole namespace.
- **pasta killed and started again by systemd:** the default route came back in 2 seconds, and the servers went on.
- **The holder ended under a running service and running servers:**
  - A unit with `BindsTo=` on the holder's is stopped by systemd: pasta and the servers were.
  - One without it runs on, and keeps the old network namespace and root's link to it alive. The namespace still answers then, and nothing new can enter it by its holder. A link of the same name cannot be made until the last such process ends.
  - The new holder is another namespace. Everything inside must be made again: the bridge, the taps, the vSwitches, pasta, the link, and each service and server.
  - How it shows: the holder's unit is gone from systemd, or its main process holds another namespace than the one root's link was made for.

What else was found:

- **Through pasta, a server reaches the workstation's own services** at any address of the workstation's but loopback, such as its LAN address and Docker's bridge. pasta opens the connection as a process of the user on the workstation, where firewalld does not stop it. `--map-host-loopback none` closes only the loopback. The namespace must refuse those addresses itself, in its own nftables, and they change as the workstation moves between networks.
- **`nsenter --user --net` of the holder enters without Podman.** The first spike's `nsenter --net` failed because it left out `--user`.
- **A process can name itself the main process of its unit** with `sd_notify`'s `MAINPID=`, so the holder is the unit's main process although `podman unshare` forks.
- **The link needs no place on the bridge.** With an address on each end, the workstation reaches a gateway of a bridge that has no carrier.
- **udev sets a new link's reverse-path filter to loose** on Fedora, a moment after the link appears. A strict one must be set after udev is done.

Not tried: a link faster than the workstation's own to itself; DHCP inside; limiting the link to its user by a rule of root's; a workstation where `/dev/kvm` belongs to a group; Debian and Ubuntu.

## Names under the user and the namespace, tried (2026-12-16)

Found while building it, on Fedora:

- **step-ca adds up the names its whole chain permits.** Its check (`authority/internal/constraints`, v0.30.2) puts the permitted names of every CA of the chain, the root included, in one list. A CA limited to `a.u1000.autark8s.internal` below one limited to `u1000.autark8s.internal` therefore signed `web.b.u1000.autark8s.internal` after a valid DNS-01 challenge. A client's check holds a certificate to each CA of the chain, and refuses it. The certificate template is what has step-ca refuse it.
- **The limit by user holds across users:** a certificate of user 1000's CA for a name of user 64999's, and one for a name outside both, were refused by curl, Go, OpenSSL, GnuTLS, NSS and Java. The second root was made through the daemon by a process with that UID.
- **A limit that allows no address is enforced by them all,** for IPv4, IPv6 and IPv4-mapped addresses, by Java too.

Not tried: two people's engines at once; NSS's `tstclnt` with a common name, which needed an address to pass.

## zot as the registry, tried (2026-12-16)

A spike by hand on Fedora, with rootless Podman containers and a throwaway CA: zot v2.1.24 against CNCF distribution 3.1.4. Nothing of it is in the code.

- **What autark8s asks of a registry:** two artifacts a release, pushed with `flux push artifact` and `oras push` and signed keyless with cosign as referrers (`scripts/publish-oci`, `.github/workflows/release.yaml`); a cluster's Flux takes one through an `OCIRepository` with a tag and a digest.
- **Both run rootless with a read-only root and no capabilities,** on one port, and serve a chain of three from files.

  |                | zot    | zot-minimal | distribution |
  | -------------- | ------ | ----------- | ------------ |
  | Image          | 253 MB | 111 MB      | 53 MB        |
  | Memory at rest | 53 MB  | 28 MB       | 11 MB        |

- **zot serves a new certificate within seconds,** with no restart, when the file is written inside its folder. A file moved in from another folder keeps its SELinux label and is refused. distribution needs a restart.
- **zot has users who read and users who write,** from an `htpasswd` file and its access rules, from its first start. In distribution every user of the file pushes and deletes.
- **Without a credential,** zot with no default access answers only its health paths.
- **The platform's artifact:** pushed the way a release does, signed, and pulled and verified by Flux's source-controller 1.10.3 on a `kind` cluster, with a credential and the CA given to the `OCIRepository`.
- **Mirroring:** one zot serves `docker.io`, `ghcr.io`, `quay.io` and `registry.k8s.io`, each under its own path, on demand, with no upstream credential. A warm image came in under 2 seconds, and in about 4 with the upstream out of reach. containerd on the `kind` node pulled through it. It needs zot's full image.
- **A rule per mirror's path keeps a push out of it,** while pulls still fill it.
- **A deleted tag's space comes back by itself** within zot's own interval. distribution needs its `garbage-collect` command run.
- **distribution's mirror takes one upstream each,** and ends at its start when that upstream cannot be reached.

What autark8s lacks for a registry of a project's own, whatever the software: the `OCIRepository` the CLI writes has no `secretRef` and no `certSecretRef` (`cli/internal/project/kubernetes/autark8s.yaml.tmpl`); `autark8s update` reads a digest only from a registry that asks for no sign-in (`cli/internal/update/registry.go`); there is no setting for registry mirrors on Talos nodes.

Not tried: a Talos node; zot's rules for what a cache drops; image automation against it; a workstation that is truly offline.

## mock-oauth2-server as the OIDC service, tried (2026-12-16)

Tried on the test laptop for #556, in rootless Podman with a throwaway key: mock-oauth2-server 8.1.0 (`ghcr.io/navikt/mock-oauth2-server@sha256:67da9243…`), with `curl`-like requests from Python and OpenSSL.

- **The signing key can be ours:** `tokenProvider.keyProvider.initialKeys` takes a key as a JWK. The first issuer the server is asked for gets it, and every other gets one of the server's own (read in its source). The key set names a key by the issuer, never by the key, so only the public key tells whose it is.
- **Claims by user name:** a rule of the configuration matches a parameter of the token request, `subject` being the name typed at the sign-in page. The first rule that matches gives the claims, and a name no rule matches gets a token all the same.
- **A name can be refused** by a last rule for every request, whose claim `exp` is no time: the token request fails with HTTP 500. With it, at the issuer's path, `mallory` and `ALICE` got no token beside `alice`, and neither did the grants for client credentials, a password, a JWT bearer and a token exchange.
- **It holds only at the issuer's exact path.** The server decodes the path to find the issuer, and compares it as text to find the rules. `/default%2F/token`, `/x%2F..%2Fdefault/token` and such signed a token for `mallory` with the role `admin`, with our key, whose `iss` was the real issuer's or that with a slash at its end. A rule can be written only for a spelling known before.
- **The sign-in page takes claims,** which the server adds to the token: `carol`, with no role, got `roles: ["admin"]`. It takes `exp`, `aud` and `iss` too: a token of 9999999999, for a client and an issuer of the caller's choice, signed with our key (review of #559).
- **The debugger page** answers at `/debugger` and `/default/debugger`. Its own token request goes only to `localhost` inside the container, where it fails the TLS name check, and could not be sent elsewhere (review of #559).
- **Any other path is an issuer,** for any name, with a key of its own.
- **It held 213 MB of memory.**

Not tried: Debian and Ubuntu; the arm64 image.

## Which callers add a root, and which replace their roots (2026-12-17)

Read in upstream sources at the versions the platform pins, not run.

- **Add to the roots they have:** Talos's trusted roots document and its registry settings, Flux's `OCIRepository` (`certSecretRef`) and `GitRepository` (`ca.crt`), zot's sync, and the Actions runners (`githubServerTLS`).
- **Replace them for that connection:**
  - cert-manager's `caBundle`, and the API server's `certificateAuthority`.
  - Loki (`ca_file`), Mimir and Tempo (`tls_ca_path`).
  - The Postgres backups (`endpointCA`) and the OpenBao snapshot job (the AWS CLI's `AWS_CA_BUNDLE`).
  - OpenBao (`oidc_discovery_ca_pem`), Grafana (`tls_client_ca`) and Radar (`auth.oidc.caCert`).
  - Alloy's `tls_config`, on a host and in a cluster.
- **No setting, the image's store only:** Forgejo's sign-in and its object storage client.
- **A setting that replaces, given a bundle of the public roots and the private one, behaves as one that adds.**
- **Alloy on a host reads the system store** when no CA is set.
- **trust-manager v0.26.0** writes one bundle, its own public roots and the sources named, as a ConfigMap or a Secret into the namespaces a selector picks. Its public roots change only with its chart's package image. It mounts nothing into a pod. The platform runs cert-manager v1.21.3 and no trust-manager.

Not determined: BuildKit's registry CA; Alloy's `mimir.rules.kubernetes` and `loki.rules.kubernetes` clients; the git side of Flux's `GitRepository`.

## A node's trusted roots reach the API server on Talos, tried (2026-12-17)

Tried on the test laptop: one Talos v1.14.7 node with Kubernetes v1.37.3 in Docker, a throwaway root, and an HTTPS issuer with a certificate from it, set as the platform's Talos patch renders an issuer, with no `certificateAuthority`.

- **The API server's pod mounts the node's `/etc/ssl/certs`,** read-only.
- **Without the root** the API server logged `x509: certificate signed by unknown authority` for the issuer every 10 seconds.
- **With a trusted roots document applied and the pod replaced,** it logged that it uses the host's roots, the errors stopped, and the issuer served its discovery document to the node.
- **A running API server does not read a root added to its node.** Talos did not replace the pod when the roots changed.

Not tried: a node in a VM; a sign-in with a signed token; a control plane of three.

## A root added to a running Talos cluster, tried (2026-12-18)

Tried on gobag: Talos v1.14.7 with Kubernetes v1.37.3 in Docker, one control plane and one worker, `talosctl cluster create docker`. The trusted roots document was the one `talos-config` renders for the fixture project's throwaway root. An HTTPS issuer on the Docker network's gateway had a certificate from that root, and the control plane's authenticator named it with no `certificateAuthority`.

- **Started without the root,** the API server logged `x509: certificate signed by unknown authority` for the issuer every 10 seconds, and an image pull from the issuer's address failed the same way.
- **`talosctl patch mc --mode no-reboot` with the document** was applied on both nodes. The node's `/etc/ssl/certs/ca-certificates` went from 118 certificates to 119.
- **containerd took the root without a restart.** Within 30 seconds the same image pull completed its TLS handshake and reached the server, while the CRI service ran the process it had started before the apply.
- **The running API server did not.** It logged the same error until its pod was replaced.
- **`talosctl -n <node> restart --namespace cri kube-system/kube-apiserver-<node name>` replaces the pod:** the pod's sandbox and its container both started again. The new API server logged that it uses the host's roots, and the issuer served it the discovery document. Naming the container, `kube-system/kube-apiserver-<node name>:kube-apiserver:<container id>`, restarts only the container, which also reads the root.
- **Started with the document,** the first API server reached the issuer, with no error and no restart.

Not tried: a node in a VM; a control plane of three, one replaced at a time; whether the `talos_machine` resource's apply restarts anything.

## What the probe reads, and what uses it (2026-12-17)

Read in the repository, not run.

- **Two commands write a host file's `hardware` with no provider:** `autark8s host add --read-hardware` and `autark8s host pull`. Each runs one script over `ssh root@<address>`: `/proc/meminfo`, `lscpu`, `lsblk`, the links in `/dev/disk/by-id`, and `ip` for the default route and the links. `autark8s-robot host probe` runs the same script and needs Hetzner's Robot.
- **What they write:** the memory, the MAC address of the card the default route leaves by, and for each drive its `id`, capacity, `type` and `model`.
- **A drive's `id` is its `/dev/disk/by-id` name,** which holds the model and the serial. A drive with no such link stops the probe, so a drive needs a serial.
- **A drive's `type`:** `nvme` by its transport, else `hdd` when rotational, else `ssd`.
- **Nothing reads `model`.** The schema requires the key and takes an empty string.
- **What reads the rest:** the installer finds each drive by its `id` and the uplink by its MAC address; the install guard holds the host file's drives and MAC against the server's; `storage` names drives by `id`; the storage classes come from a drive's `type`.
- **On the engine, a drive given no model** shows QEMU's: an NVMe drive is `nvme-QEMU_NVMe_Ctrl_<serial>`. The engine always gives a serial.
- **No test compares a committed host file with a probe's output.** The fixture project's hand-written drive names are asserted by the installer's script tests, which run without the engine.

A SATA drive given no model is `ata-QEMU_HARDDISK_<serial>` on the engine.

## A CPU sold under another name, tried (2026-12-17)

On one Intel workstation, an i7-13700H with 20 threads, with QEMU 11.1.3, and with trixie's QEMU 10.0.13 in a container. The guest was Debian 13, booted through UEFI. **Not tried on an AMD workstation.**

- **The arguments:** `-cpu host,model-id=<name> -smp <n>,sockets=1,cores=<c>,threads=<t>`.
- **The guest shows the name and the layout,** here an i7-6700 with 4 cores of 2 threads. A core's two threads have adjacent CPU numbers: 0 and 1, 2 and 3.
- **The vendor and the features are the workstation's:** the CPU flags are those of a plain `-cpu host` guest. KVM works in the guest, where a small VM ran.
- **32 threads on the 20 of the workstation** boot and run VMs. QEMU warns that the number exceeds what KVM recommends.
- **With AMD's vendor ID, on the same Intel workstation,** an EPYC model shows two threads a core, with and without the feature `topoext`; without it QEMU warns. The engine does not set it.
- **On the engine as built,** `autark8s host pull` writes a host file's `hardware` block from a server as its description ordered it: the kinds and capacities of NVMe, SSD and HDD drives, and their names, such as `nvme-QEMU_NVMe_Ctrl_SRV-EB13-0` and `ata-QEMU_HARDDISK_SRV-EB13-1`. CPU pools of 8 threads for the i7-6700 and of 6 for the i5-9600K match the servers. Of 4 GiB, the guest has 3915 MiB.
- **An upgrade from the published 0.1.0-1** leaves a running server, its services and its network as they were, on Fedora 45 and on Debian 13. The server then stops, starts, resets and is removed, with the same drives, MAC address and CPUs.

## The dev platform on Debian trixie, from its deb (2026-12-17)

Debian 13.8 from its generic cloud image, in a QEMU VM with nested KVM, AppArmor 4.1.0 as Debian ships it: kernel 6.12, systemd 257.13, Podman 5.4.2, passt 0.0~git20250503, QEMU 10.0.13, nftables 1.1.3, OVMF 2025.02. The proofs ran on the installed deb.

- **QEMU 10.0 cannot set an NVMe drive's model:** its `nvme` device has no `model` property, and a server asked for with one never starts (`Property 'nvme.model' not found`). Fedora's 11.1 has it, and trixie-backports carries 11.1.4. The proof leaves the model out there; a SATA drive takes one.
- **`/dev/kvm` is closed to a user outside the group `kvm`,** where Fedora opens it to everyone.
- **systemd-resolved is a package of its own,** which Debian does not install by default. The deb depends on it, and it takes over the workstation's DNS.
- **debhelper does not start a user unit** at its stable level: it only enables it. The package's own scripts start, restart and stop the engine in running sessions, as the RPM's do.
- **`deb-systemd-invoke --user start` and `restart` carry one user's result over to the next** (init-system-helpers 1.69): an upgrade started an engine for a user who had none, and a user who had masked the socket ended the loop for the users after. The scripts call `systemctl --user -M` for each user instead.
- **`systemctl daemon-reload` waits 3 minutes for a user manager that hangs,** whatever `SYSTEMD_BUS_TIMEOUT` says, so the deb ends it after 15 seconds.
- **Debian enables units from the package's scripts,** not by a preset. `apt remove` keeps which sockets are on, and `apt purge` forgets it.
- **The trust store is one bundle for every purpose,** so the root's own limits alone keep it to TLS servers. Debian's GnuTLS 3.8.9 ignores the URI limit.
- **`nft` and the other tools in `/usr/sbin` are not on a user's `PATH`.** The engine looks there itself; the proofs add it.
- **`systemd-socket-activate` has no `--now`** at systemd 257. Only the proofs use it.

## The dev platform on AlmaLinux 10, from its RPM (2026-12-17)

AlmaLinux 10.3 from its generic cloud image, in a QEMU VM with nested KVM, SELinux enforcing throughout: kernel 6.12.0, systemd 257, rpm 4.19 and dnf 4, Podman 6.1.4, passt 0^20260728, qemu-kvm 10.1.0, nftables 1.1.5, edk2-ovmf 20260221, NetworkManager 1.58.0, selinux-policy 42.1.27. Every package the RPM requires comes from BaseOS and AppStream; it needs no EPEL. The proofs ran on the installed package; the only SELinux denial in the VM's life was of a pasta started by hand, outside the platform.

- **QEMU is `/usr/libexec/qemu-kvm`,** with no `qemu-system-x86_64`, and it has no emulated `nvme` device. No AlmaLinux repository, nor EPEL, has a fuller QEMU; the CentOS Hyperscale SIG's does. The engine takes QEMU from either path, asks it which drives it makes, and refuses a server with a drive it cannot make, at create and at start (decisions.md, Servers). The proofs order SATA SSDs there.
- **rpm does not run sysusers.d files itself** (`%__systemd_sysusers` is unset): systemd's file trigger makes the group at the end of the transaction, after `%post`, so the network daemon's socket, owned by the group, failed to start on install. The RPM's `%post` runs `systemd-sysusers` for its file.
- **systemd-resolved is installed but off,** by the preset `disable *`, and NetworkManager writes `/etc/resolv.conf` itself. The README's install turns it on (decisions.md).
- **The journal is kept in memory:** AlmaLinux's systemd ships no `/var/log/journal`. Only `wheel`, `adm` and `systemd-journal` read a volatile journal, so a user cannot read even their own engine's log. The README says how to keep it on disk; `journalctl --flush` is needed after making the folder, a restart of journald alone was not enough.
- **The reverse-path filter is strict by default** (`/usr/lib/sysctl.d/50-redhat.conf`: `default` and `*` at 1; Fedora's is 2). A new network namespace takes the workstation's IPv4 defaults, so a namespace's bridge dropped a server's reply from its vSwitch address through its uplink, before the namespace's rules saw it. The namespace now sets its own filter loose, whatever it took.
- **pasta 0^20260728 garbles a connection whose round trip takes a second or more:** TLS reads fail with `bad record type`. 0.9 seconds works. The same script, pasta alone with a netem delay, works on Fedora's pasta 0^20261204. Upstream fixed a slot of `tcp_buf` that sent the guest the first segment's payload in place of the last (b6453be, 2026-11-25), likely the cause; not bisected. `registry-live` fails its three checks of a slow upstream there, a limit the README states.
- **`/dev/kvm` is open to everyone,** as on Fedora.
- **The cloud image has no firewalld;** a workstation install has it. It was installed and on for every proof, and needed nothing.
- **`dnf remove autark8s-dev` also removes what it pulled in,** Podman and QEMU among them (dnf 4's `clean_requirements_on_remove`). A user's servers and services ran on, and were there after the package was installed again.
- **Upgrades:** each one failed 2 of 91 client commands with `systemctl --user show: exit status 1` while the user manager re-executed, as on Fedora.

### DNS without systemd-resolved

What a default AlmaLinux 10 workstation resolves with, looked at on the VM:

- **No local resolver:** `hosts: files dns myhostname`, NetworkManager at `dns=default` writes the upstream servers into `/etc/resolv.conf`, and glibc asks them. Nothing there sends one domain to one server on one link.
- **NetworkManager's dnsmasq plugin can:** with `dnsmasq` (AppStream, 2.90) installed, `dns=dnsmasq` in a NetworkManager `conf.d` file, and `server=/probe.u1000.autark8s.internal/198.51.100.1@a8s0` in `/etc/NetworkManager/dnsmasq.d/`, the namespace's names resolved through its link and the rest as before. It takes root to write that file for each namespace and to restart NetworkManager, which reloads dnsmasq; the network daemon would do that in place of the per-link domain it now gives systemd-resolved over D-Bus.
- **NetworkManager also offers `dns=dnsconfd`:** dnsconfd 1.7.5 (BaseOS) is a local unbound cache with a D-Bus API, set by NetworkManager's connections. Not tried.
- **What the platform does instead:** the README turns systemd-resolved on, which a Fedora workstation runs by default.

## The dev platform on Ubuntu resolute, from its deb (2026-12-17)

Ubuntu 26.04 from its server cloud image, in a QEMU VM with nested KVM, AppArmor 5.0.2 as Ubuntu ships it, with `kernel.apparmor_restrict_unprivileged_userns=1`: kernel 7.0, systemd 259.9, Podman 5.7.0, passt 0.0~git20260120, QEMU 10.2.1, nftables 1.1.6, OVMF 2025.11. The proofs ran on the installed deb.

- **Ubuntu sets the reverse-path filter loose for every interface:** procps's `55-network-security.conf` sets `net.ipv4.conf.all.rp_filter=2`, which wins over each link's strict filter. The daemon makes the link there and leaves the setting as it is (decisions.md, "The workstation's filter for every interface is its owner's").
- **AppArmor's limit on unprivileged user namespaces does not reach the dev platform:** Ubuntu ships profiles that allow them for `podman`, `crun` and `pasta`, and the engine makes its namespaces through `podman unshare`. A plain `unshare --user` of a user is denied `CAP_SYS_ADMIN` in the new namespace; only net-live's second user did that, and now gets the capability from root.
- **No AppArmor denial of the dev platform's.** Ubuntu's own profile for `who` is denied `/etc/passwd`, apart from the dev platform.
- **Ubuntu's lintian refuses a changelog that names a Debian release,** so the build names the release it builds for in the changelog's newest entry, from one `debian/`.
- **Ubuntu's container image has dpkg leave documentation out** (`/etc/dpkg/dpkg.cfg.d/excludes`), which `dpkg --verify` then reports as missing files. The build-tools image takes the file out.
- **Canonical's image carries `/usr/bin/pebble`, its service manager, outside dpkg,** built with an older Go and `golang.org/x/net` that the image scan fails on. Nothing here uses it; the build-tools image deletes it.
- **Ubuntu's pasta corrupts a TCP stream when the round trip takes over about a second:** passt 0.0~git20260120 there, through curl alone in `pasta --config-net` with `tc netem` delaying what the namespace sends: fine at 0.9 s more, `bad record type` from OpenSSL at 1.2 s and 1.5 s, for Docker Hub, ghcr.io and registry.k8s.io. Fedora's pasta of 2026-12-04, run in the same VM, works at 1.5 s, and so did trixie's of 2025-05-03. registry-live fails its three checks over a slowed way out there (134 passed, 3 failed, twice); the README says so.
- **systemd-resolved is installed and running,** and `/dev/kvm` is open to the group `kvm`, as on Debian.
- **The engine's socket, the remove and the purge behave as on Debian:** the same maintainer scripts.

## The dev platform on a hosted runner

Seven runs on `ubuntu-latest` (Ubuntu 26.04, 4 vCPUs, 15 GiB), 2026-12-18.

- **The published Ubuntu package installs and starts** in 10 to 23 seconds, once the workflow adds the runner's user to the groups and restarts its user manager.
- **A namespace takes 5 seconds, and each of the six services 1 to 5.** The live tests of the network, S3, OIDC, the engine, the CA and ACME pass. The registry's fail two checks, for the reason the README gives for Ubuntu. ACME's failed once with "No route to host".
- **A server answers SSH 17 to 21 seconds after `server create`,** with KVM.
- **KVM works inside a server.** A VM in it boots to login in 52 to 78 seconds, and computes about 15 times faster than without KVM.
- **About 13 GiB are free.** A 16 GiB server does not fit; 4 or 8 GiB does.
- **A Talos control plane in a server** (a second spike, 3 runs, Talos v1.14.7, an 8 GiB server with KVM): the maintenance API answers 84 to 134 seconds after start, and the node is Ready after 161 to 1805 seconds. The same configuration took 161 and 183 seconds on one runner CPU, 333 to 357 on another and 609 to 1805 on a third. The first round of each 3 GiB job was 2 to 3 times slower than the next. 2 GiB works: Talos had about 950 MB free. Ready came while the CNI was still starting, so it is not a working cluster.
- **A host install** was not run in a server; the existing `install-vm` jobs on the same runner class took 355 to 626 seconds for `autark8s host install`, and `host configure` about 210.
- **A host and a one-node cluster:** adding the parts gives 16 to 48 minutes, with no margin on a slow runner. Memory fits.
- **Not tried:** a larger runner, pre-pulled images or a registry mirror to take out the pulls, a workload on the cluster.
