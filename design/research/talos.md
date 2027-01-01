# Talos

What Talos Linux 1.14 does that this repo depends on: its config documents, config acquisition, firewall, policy routing, kube-apiserver settings and Kubernetes defaults. Checked against v1.14.6 unless a bullet says otherwise. Gathered on 2026-10-25 unless a section says otherwise.

## Releases and config model

- **Releases:** v1.14.0 shipped on 2026-09-03 and defaults to Kubernetes 1.37. Talos 1.14 supports Kubernetes 1.33–1.37. V: https://github.com/siderolabs/talos/releases/tag/v1.14.0, https://docs.siderolabs.com/talos/v1.14/getting-started/support-matrix
- **v1.14.6** was released on 2026-11-11: Linux 6.18.63, Go 1.26.11, updated pkgs and tools. Facts below marked v1.14.4 were checked on that version. V: https://github.com/siderolabs/talos/releases/tag/v1.14.6
- **1.14 config documents:**
  - Most v1alpha1 settings are deprecated in favour of separate documents: `KubeletConfig`, `KubeAPIServerConfig`, `KubeProxyConfig`, `KubeFlannelCNIConfig`, `KubePrismConfig`, `UnattendedInstallConfig`, `SysctlConfig` and others.
  - `ghcr.io/siderolabs/installer` is no longer published; use the Image Factory installer. V (release notes)

## Config acquisition and maintenance mode

- **Acquisition order:** STATE → embedded → `talos.config.early` → platform → inline → maintenance. V: https://docs.siderolabs.com/talos/v1.14/configure-your-talos-cluster/system-configuration/acquire
- **`nocloud` fails open.** A missing cidata volume, missing user-data, user-data starting with `#cloud-config`, or a 404 all return `ErrNoConfigSource`, and the node drops into maintenance mode. V (code): https://github.com/siderolabs/talos/tree/release-1.14/internal/app/machined/pkg/runtime/v1alpha1/platform/nocloud
- **`metal` with `talos.config=<url>` or `talos.config=metal-iso` fails closed.** Errors aren't mapped to maintenance mode; the node retries or errors instead. `metal-iso` reads `config.yaml` from a filesystem labelled `metal-iso`. V (code): https://github.com/siderolabs/talos/blob/release-1.14/internal/app/machined/pkg/runtime/v1alpha1/platform/metal/metal.go; https://docs.siderolabs.com/talos/v1.14/reference/kernel. A node reset onto a half-written config ISO did not come up and kept reading it, and took a corrected one in the same boot (L: v1.14.7, 2026-12-24).
- **The maintenance API** listens on `:50000` on all interfaces with no client authentication. It accepts `apply-config`, `wipe` and others. V: https://docs.siderolabs.com/talos/v1.14/configure-your-talos-cluster/system-configuration/insecure
- **A reset node** returns to maintenance mode. V (kernel reference)
- **Embedded config** (Talos ≥1.12, Image Factory `embeddedMachineConfiguration`) is stored unencrypted on the boot asset, and the schematic can be fetched by anyone with its ID. Don't put secrets in it. V: https://github.com/siderolabs/image-factory/blob/main/docs/api.md

## Image Factory

- Schematics are content-addressed.
- The extension `qemu-guest-agent` is available for v1.14.4.
- The Terraform provider exposes `talos_image_factory_schematic` and `talos_image_factory_urls`. V

## Kubernetes on Talos

- **Reservations:** in 1.14, `systemReserved`, `kubeReserved` and eviction settings live in `KubeletConfig`. **Setting `systemReserved` replaces all of Talos's defaults.** V (code): https://github.com/siderolabs/talos/blob/release-1.14/internal/app/machined/pkg/controllers/k8s/kubelet_spec.go
- **Kubelet serving certificates:** Talos sets `rotateCertificates` (client certificates) but not `serverTLSBootstrap`, so by default the kubelet serves a self-signed certificate. `serverTLSBootstrap` isn't in `ProtectedConfigurationFields`, so `KubeletConfig` can set it. V (code): https://github.com/siderolabs/talos/blob/release-1.14/internal/app/machined/pkg/controllers/k8s/kubelet_spec.go and https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/kubelet/kubelet.go
- **Control-plane scheduling:** the control plane is tainted `NoSchedule` by default. V
- **Pod Security:** Talos enforces `baseline` cluster-wide, and exempts only `kube-system`. Privileged pods need the namespace label `pod-security.kubernetes.io/enforce=privileged`. V: https://docs.siderolabs.com/kubernetes-guides/security/pod-security

## The kube-apiserver audit log and authentication

Checked on 2026-11-11.

- **On by default.** Each control plane writes it to `/var/log/audit/kube/kube-apiserver.log`, on the ephemeral `/var`. V (code): https://github.com/siderolabs/talos/blob/release-1.14/internal/app/machined/pkg/controllers/k8s/control_plane_final.go
- **Rotation:** Talos sets `audit-log-maxsize=100` (MB), `audit-log-maxbackup=10` and `audit-log-maxage=30` (days). They aren't among the flags Talos denies in `extraArgs`, so `extraArgs` overrides them. V (code): same page
- **The default policy is one rule, `level: Metadata`,** for every request: who, what, which resource and the response code, without request or response bodies. V (code): https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/config/types/k8s/audit_policy.go
- **`KubeAuditPolicyConfig`** sets the policy. Its `configuration` is the literal `audit.k8s.io/v1` `Policy`, and it replaces the default wholesale (`merge:"replace"`). It's valid only on control planes. V (code): same page
- **Generated configs already hold the default.** `talosctl gen config` and the provider's config generation add `DefaultAuditPolicyConfig()` to a control plane's documents, so a patch replaces an existing document rather than adding one. V (code): https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/config/generate/kubernetes.go
- **`KubeAuthenticationConfig`** holds the literal Kubernetes `AuthenticationConfiguration` and replaces the default wholesale (`merge:"replace"`). Talos always sets `--authentication-config`, so the `--oidc-*` flags are rejected in `extraArgs`. Its default allows anonymous requests only to `/livez`, `/readyz` and `/healthz`, and has no `jwt` issuers; a replacement must keep those conditions. V (code): https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/config/types/k8s/authentication.go
- **Changing these documents restarts kube-apiserver.** Talos adds the versions of the admission, audit, authorization and authentication configs to the config version that the kube-apiserver static pod is rendered from, so a change replaces the pod. A node reboot for it: not found (I). V (code): https://github.com/siderolabs/talos/blob/release-1.14/internal/app/machined/pkg/controllers/k8s/render_config_static_pods.go
- **A Kubernetes audit rule matches only if every field it sets matches.** A rule with both `users` and `userGroups` needs the user in both lists. V (code): https://github.com/kubernetes/kubernetes/blob/master/staging/src/k8s.io/apiserver/pkg/audit/policy/checker.go

## Ingress firewall and API exposure

- **Ingress firewall** (since v1.6): `NetworkDefaultActionConfig` plus `NetworkRuleConfig`. V: https://docs.siderolabs.com/talos/v1.14/networking/ingress-firewall
- **Exposing the APIs:** Sidero's recommended rules leave the control plane's apid (50000) and 6443 open to 0.0.0.0/0. V: same page
- **Scope:** the firewall limits access to services on the host. It "doesn't affect the traffic between the Kubernetes pods/services". In block mode, traffic from the pod and service subnets (native-routing CNIs) and rate-limited ICMP are allowed. Rules match source subnets and ports. V: same page
- **Cilium can bypass it.** With Cilium's kube-proxy replacement, NodePort traffic on 80/443 stayed reachable despite block rules. A Talos maintainer: with Cilium terminating traffic, "the packets might never reach the firewall". Closed as documented behaviour. V: https://github.com/siderolabs/talos/issues/12955
- **kube-proxy DNAT ran before the firewall**, so NodePort traffic passed unfiltered (Talos 1.9, fix in PR #10354). V: https://github.com/siderolabs/talos/discussions/10347
- **Pod traffic to a node's own IP is filtered, after Cilium's policy.** A pod reaching a host-network listener on its node's IP on 4318 was allowed by Cilium and timed out at Talos's firewall. With a `NetworkRuleConfig` admitting the pod range on that port, it got HTTP 200. That differs from the "Scope" bullet above. V: observed on a test cluster (Cilium 1.20.4, default action block), 2026-11-19
- **A `NetworkRuleConfig` change applies live,** without a reboot. V: observed on a test cluster, 2026-11-19

## Policy routing

- **`RoutingRuleConfig`** (since v1.13) declares a policy routing rule as a config document of its own: `name` is the priority (lower first), plus `src`, `dst`, `table`, `action` (`unicast`, `blackhole`, `unreachable`, `prohibit`), `iifName`, `oifName`, `fwMark` and `fwMask`. A rule with `src` sends traffic from that prefix to the table it names. V: https://docs.siderolabs.com/talos/v1.14/reference/configuration/network/routingruleconfig
- **Routes go into a custom table** through a static route's `table:` field, which defaults to `main`. V: https://docs.siderolabs.com/talos/v1.13/networking/advanced/routing-rules (the field isn't in the static-config page's examples; LinkConfig's reference not checked)
- **Verified on v1.14.6** (2026-11-20):
  - `RoutingRuleConfig`'s `name` is the priority (1 to 32765, not 0, 32500 or 32501), and `table` is required. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/pkg/machinery/config/types/network/routing_rule.go
  - A table is `1` to `252`, `default`, `main` or `local`: `talosctl validate --mode metal --strict` rejects `2100` and passes `210`. L, V (code): https://github.com/siderolabs/talos/blob/v1.14.6/pkg/machinery/nethelpers/routingtable.go. The kernel takes any number.
  - `LinkConfig.routes[]` has `table` and no on-link flag. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/pkg/machinery/config/types/network/link.go#L132-L171
  - A route with a destination and no gateway becomes a link-scope route. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/pkg/machinery/resources/network/route_spec.go#L136-L146
  - **The reply path of a public address:** a default via the subnet's gateway in a custom table is refused by the kernel until a link-scope route to the gateway exists in that table. With both and a rule from the subnet, `ip route get <dst> from <subnet address>` uses the table and other traffic uses main. L (`unshare -rn`, Linux 7.2). Talos retries a default route that came first. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/pkg/machinery/resources/network/route_spec.go#L107-L125
  - Talos removes only the rules it created (`RTPROT_STATIC`), so Cilium's rules survive. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/internal/app/machined/pkg/controllers/network/routing_rule_spec.go#L334

## KubePrism and cluster discovery (v1.14.6, checked 2026-11-21)

- **KubePrism's upstreams** include every address of each control-plane discovery member. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/internal/app/machined/pkg/controllers/k8s/kubeprism_endpoints.go#L74-L84
- **A member's addresses** are all the node's routed addresses minus the pod and service ranges. No setting filters them; KubeSpan's `filters.endpoints` covers KubeSpan endpoints only. V (code): https://github.com/siderolabs/talos/blob/v1.14.6/internal/app/machined/pkg/controllers/cluster/local_affiliate.go#L166, https://github.com/siderolabs/talos/blob/v1.14.6/internal/app/machined/pkg/controllers/cluster/local_affiliate.go#L244-L247 and https://github.com/siderolabs/talos/blob/v1.14.6/internal/app/machined/pkg/controllers/cluster/local_affiliate.go#L289-L293
- **A second NIC's address** therefore becomes a KubePrism upstream on every node. Only turning cluster discovery off (`cluster.discovery.enabled: false`) keeps it out. I: KubePrism health-checks its upstreams and skips a dead one.
- **Observed with two NICs:** each `Member` lists both of its node's addresses, and `talosctl get kubeprismendpoints` lists both addresses of the control plane, on the control plane and on a worker of the other host. The second is on a bridge of the control plane's own host, which that worker doesn't reach. `get kubeprismstatuses` still reports `HEALTHY true` on all three nodes, also after a restart of both hosts. V: observed on a cluster, 2026-11-21

## Nodes with two NICs (v1.14.6, 2026-11-21)

Observed on a cluster whose nodes have a node NIC and a way-out NIC.

- **Two virtio NICs** come up as `enp1s0` and `enp2s0`, in the order of the domain's interfaces, and `LinkAliasConfig` by MAC gives them the aliases `net0` and `net1`. V: `talosctl get links`
- **Routes and rules:** `talosctl get routes` shows one default route, via the way-out gateway on `enp2s0`, and in table 210 the link-scope route to the public subnet's gateway and the default via it, on `enp1s0`. `get routingrules` shows `2100`, from the public subnet to table 210. V: observed on a cluster, 2026-11-21
- **`rp_filter`** reads `0` in `/proc/sys/net/ipv4/conf/` for `all`, `enp1s0` and `enp2s0`, with nothing set by this repo. V: observed on a cluster, 2026-11-21
- **The Kubernetes node address** is the first NIC's, with `KubeNodeConfig`'s `nodeIP.validSubnets` naming the node network. V: observed on a cluster, 2026-11-21
- **`talosctl pcap --duration` ends the capture mid-frame** on a busy NIC: tcpdump prints every frame and then exits 1 with "truncated dump file; tried to read 4096 captured bytes, only got 0". `--bpf-filter` takes compiled BPF instructions, not a tcpdump expression ("error parsing bpf instruction"). V: talosctl v1.14.6

## API access and certificates

Checked on 2026-10-31.

- **Admin kubeconfig lifetime:** `cluster.adminKubeconfig.certLifetime` sets the lifetime of the admin kubeconfig's client certificate, which is what `talosctl kubeconfig` returns. The docs say "default is 1 year". V: https://docs.siderolabs.com/talos/v1.14/reference/configuration/v1alpha1/config
- **Only `os:admin` can fetch a kubeconfig.** machined's role map allows `/machine.MachineService/Kubeconfig` for `role.Admin` only. `os:operator` can, for example, take etcd snapshots, but can't fetch a kubeconfig. V (code): https://github.com/siderolabs/talos/blob/release-1.14/internal/app/machined/pkg/system/services/machined.go

## Config documents

Checked on 2026-10-31 with talosctl v1.14.4 (`talosctl gen config --config-patch`, then `talosctl validate --mode metal --strict`).

- **API server SANs:** `KubeAPIServerConfig` has `certExtraSANs`, which adds to the SANs Talos derives itself. It has no `certSANs`, and setting the v1alpha1 `cluster.apiServer.certSANs` fails validation: "kube-apiserver config is already set in v1alpha1 config (.cluster.apiServer)". V (code): https://github.com/siderolabs/talos/blob/release-1.14/pkg/machinery/config/types/k8s/apiserver.go
- **Still in the v1alpha1 document:** `machine.certSANs`, `cluster.etcd.advertisedSubnets` and `cluster.adminKubeconfig.certLifetime`. Talos writes `12h` back as `12h0m0s`. V: `talosctl gen config --with-docs` output
- **`KubeAuthenticationConfig`'s `configuration` has no `apiVersion` or `kind`.** The generated default is `anonymous` (enabled, for `/livez`, `/readyz` and `/healthz`) and `jwt: []`. V: `talosctl gen config`, v1.14.4 (2026-11-13)
- **`talosctl validate` doesn't compile CEL.** A `KubeAuthenticationConfig` with a syntax error in a claim rule passed `--mode metal --strict`. kube-apiserver rejects it at start. V: talosctl v1.14.4 (2026-11-13)
- **`KubeProxyConfig` is control-plane only:** on a worker, validation fails with "the following document kinds are only allowed on control plane machines: [KubeProxyConfig]". Workers' default config has none. V: talosctl v1.14.4
- **`LinkAliasConfig` sets the link's alias, its description, not a name.** `ip -d link` on a node shows `enp1s0` with `alias net0`, and no `net0` altname. Tools that match interfaces by name, such as Cilium's `devices`, see `enp1s0`. V: observed on a test cluster, Talos v1.14.6 (2026-11-17)
- **Removing Flannel:** a patch with `kind: KubeFlannelCNIConfig` and `$patch: delete` removes the document. V: talosctl v1.14.4
- **Whole-disk user volumes:** `UserVolumeConfig` accepts `volumeType: disk`, with `provisioning.diskSelector`. V: talosctl v1.14.4
- **LVM volume groups:** `LVMVolumeGroupConfig`, new in 1.14, creates the physical volumes and the volume group on the disks or partitions its `provisioning.volumeSelector.match` (CEL) picks. Talos doesn't format or mount logical volumes. V: https://docs.siderolabs.com/talos/v1.14/reference/configuration/storage/lvmvolumegroupconfig.md
- **Workload isolation:** a config generated by 1.14 includes `SecurityProfileConfig` with `workloadIsolation: true`. containerd, the kubelet and every pod then run in a PID and mount namespace of the `sandboxd` service, not `machined`'s. Upgraded clusters keep the old behaviour until the document is added. V: https://docs.siderolabs.com/talos/v1.14/reference/configuration/runtime/securityprofileconfig.md, talosctl v1.14.4 `gen config`
  - A privileged pod with `hostPID` still reaches the host's LVM with `nsenter -m -u -i -n -p -t 1`, as TopoLVM's lvmd does. V: observed on a test cluster, Talos v1.14.4, TopoLVM 0.42.0
- **Where the CAs moved:** the Kubernetes CA is in `KubeAPIServerCAConfig.issuingCA.cert` (plain PEM, not base64), and the secretbox key in `KubeEtcdEncryptionConfig`. The OS CA stays in v1alpha1 `machine.ca`. V: talosctl v1.14.4

## User namespaces

Checked 2026-12-29 with Talos v1.15.0, containerd v2.3.9 and Kubernetes v1.37.4 on the dev platform.

- **Without `user.max_user_namespaces`, a pod with `hostUsers: false` doesn't start.** The event says `failed to start noop process for unshare: fork/exec /proc/self/exe: no space left on device`. V (tried)
- **With a RuntimeClass whose handler the node lacks, the kubelet refuses the pod first** and names the handler. It asks containerd for its handlers every 5 seconds, so it sees a new one without a restart. V (code): Kubernetes `pkg/kubelet/userns/userns_manager.go` and `updateRuntimeUp` in `pkg/kubelet/kubelet.go`; tried
- **`SysctlConfig` and `CRICustomizationConfig` apply without a reboot.** A change of the second restarts containerd by itself. Running pods, and the containers of a Docker daemon inside one, go on. V (tried)
- **The default handler** is in the image at `/etc/cri/conf.d/00-base.part`. It is the same in v1.14.4 and v1.15.0. V (code): Talos `hack/cri-plugin.part`
- **containerd makes a pod's `/sys` writable when any container of the pod is privileged,** init containers included. V (code): containerd `internal/cri/server/podsandbox/sandbox_run.go`, Kubernetes `HasPrivilegedContainer`
- **`procMount: Unmasked` needs `hostUsers: false`,** and `hostPID`, `hostIPC`, `hostNetwork` and `volumeDevices` are refused with it (`hostNetwork` unless the alpha gate `UserNamespacesHostNetworkSupport` is on). V (code): Kubernetes `pkg/apis/core/validation/validation.go`
- **Changing the kubelet's `userNamespaces.idsPerPod` on a node that has pods in user namespaces stops the kubelet from starting:** it reads their saved ranges, and refuses one of another length. V (code): Kubernetes `pkg/kubelet/userns/userns_manager.go`, `record`
- **On by default from Kubernetes v1.33,** user namespaces and `procMount` both. V (code): Kubernetes `pkg/features/kube_features.go`
- **The kernel has no `binfmt_misc`.** `docker/setup-qemu-action` in a pod fails with `cannot mount binfmt_misc filesystem ... no such device`, in a user namespace or not. V (tried)

## Kubernetes on Talos in rootless podman

Seen on 2026-12-26 on `images/talos-test-node` with Talos's default network (flannel and kube-proxy), in the spike of the Kubernetes upgrade plan: its lead's summary of the worker's report, not run again.

- **A full Kubernetes runs:** three control planes and a worker, all nodes Ready and all pods Running about 70 seconds after the containers start. It passed three of three runs on a GitHub `ubuntu-24.04` runner. V (tried)
- **Ordinary pods reach Ready,** and pod to pod across nodes and service DNS from another node work. V (tried)
- **A pod can't reach a Service whose backend is on its own node:** the host has no `br_netfilter`, and a rootless container can't load it. Seen on a workstation, not on the runner. V (tried)
- **A run costs** about 4.2 GiB of volumes, a 249 MB node image and about 46 image pulls with nothing cached. The nodes must reach `registry.k8s.io` and `ghcr.io`. V (tried)
- **Cilium can't run there,** so no cluster with the platform's controllers layer becomes Ready in it: see [Cilium in a rootless container](cilium.md#in-a-rootless-container). Flux's controllers, a HelmRelease and a DaemonSet that reads the node's paths were not tried.

## A private root on a node

Checked 2026-12-17 and 2026-12-18. Tried with Talos v1.14.7 and Kubernetes v1.37.3 in Docker (`talosctl cluster create docker`), a throwaway root, and an HTTPS issuer with a certificate from it, named by the authenticator the platform's Talos patch renders, with no `certificateAuthority`. **L.** Not tried: a node in a VM; a control plane of three, one replaced at a time; whether the `talos_machine` resource's apply restarts anything.

- **The API server's pod mounts the node's `/etc/ssl/certs`,** read-only. Without the root it logged `x509: certificate signed by unknown authority` for the issuer every 10 seconds, and an image pull from the issuer's address failed the same way.
- **A trusted roots document adds to the node's roots** (118 certificates became 119). Started with the document, the first API server reached the issuer with no error and no restart.
- **`talosctl patch mc --mode no-reboot` with the document applies on a running node,** and containerd takes the root without a restart: within 30 seconds an image pull completed its TLS handshake.
- **A running API server does not read a root added to its node,** and Talos does not replace the pod when the roots change. `talosctl -n <node> restart --namespace cri kube-system/kube-apiserver-<node name>` replaces the pod; naming the container, `…:kube-apiserver:<container id>`, restarts only the container, which also reads the root. The new API server logs that it uses the host's roots and the issuer serves it the discovery document.

## Recovering etcd (dev platform, December 2026)

Observed in runs of the recovery stages ([dev-platform-tests.md](../../docs/contributing/dev-platform-tests.md)) unless a bullet says otherwise. The runs before 2026-12-25 were on Talos 1.14, the later ones on 1.15.0.

- **`talosctl bootstrap --recover-from=""` starts an empty etcd:** an empty path counts as no snapshot. V (code): https://github.com/siderolabs/talos/blob/v1.15.0/cmd/talosctl/cmd/talos/bootstrap.go
- **`--recover-from` says little about the outcome.** It prints the file's hash, revision and key count before the upload, not whose snapshot it is, and exits 0 for a file that etcd refuses. With one changed byte, only `talosctl get etcdmembershipstatus` said `expected sha256 …, got …`. V: the same code, and observed
- **A refusal stays in `etcdmembershipstatus` until etcd is started again,** so a look right after a second try can read the first one's error. V (code): https://github.com/siderolabs/talos/blob/v1.15.0/internal/app/machined/pkg/controllers/etcd/membership.go
- **A bootstrap is guarded only by the node it is sent to.** That node refuses when it is not a control plane, is not in time or has data, and asks nothing about the others. V (code): v1.15.0
- **Talos 1.14 has no `etcdmembershipstatus`,** and leaves the data of a refused file in place. V (code): https://github.com/siderolabs/talos/blob/v1.14.9/internal/app/machined/pkg/system/services/etcd.go
- **An etcd whose file is broken says `Waiting`,** with `going to restart forever`, and tries again every few seconds. No run has seen `Failed`. V: observed
- **An etcd that refused a snapshot looks like one without data:** `joining`, with the refusal under `ERROR`. Wiping etcd's data clears it, as it clears a broken file. V: observed
- **Without quorum, `service etcd` goes on saying healthy for a while.** `etcd status`, which then names no leader, is the check to trust. V: observed
- **`etcd snapshot` hangs on a member that restarted without quorum:** stopped after 70 seconds, three times. A copy of its `db` file could be recovered from with `--recover-skip-hash-check`. V: observed
- **A replaced control plane needs no step by hand while etcd has quorum:** Talos removes the old member of the same hostname, and the new one joins as a learner before it votes. V: observed
- **A worker does not register with a new, empty cluster by itself.** Restarting its kubelet does it, without a reset, because the cluster's CAs are the same. V: observed
- **With a dead host's address in the API's name,** `kubectl` waits 10 seconds for each such address on every call. `talosctl` doesn't. V: observed
- **Clusters made from one secrets bundle share a cluster ID,** so the public discovery service lists the nodes of one as members of the other. V: observed

## etcd's revision after a restore

Tried on 2026-12-30 and 2026-12-31 with Talos 1.15.0, Kubernetes 1.37.4 and etcd 3.7.5.

- **A restore puts the revision back, and Talos does not raise it.** It has no option for etcd's remedy, `--bump-revision` with `--mark-compacted`. V (code): https://github.com/siderolabs/talos/blob/v1.15.0/internal/pkg/etcd/snapshot.go
- **A client that kept running then misses events without an error,** because the API server drops every event up to the revision the client last saw. After a plain restore, with nothing restarted, Cilium had no backend for the API, a new pod on the worker stayed `Pending` once about 8,500 revisions were lost, and Flux and cert-manager were down. V: [observed](https://github.com/a-h-i/autark8s/issues/1027#issuecomment-8230775151)
- **With the revision raised by 1,000,000,000, all of them recovered by themselves.** The same raised file, restored once more, failed as a plain one does: each restore has to end above the one before. V: observed in the same runs
- **Talos takes a raised file without `--recover-skip-hash-check`** once a new SHA-256 is put at its end. V: observed
- **The time in milliseconds works as a revision.** It is about 1.8 × 10¹², below the 2⁵³ that JSON numbers hold exactly. An API server served, changed and watched objects at it, and a watch from before the raise got `410`, `too old resource version`, which makes a client read everything again. V: observed with etcd and the API server as plain processes, then on clusters with one and three control planes ([the runs](https://github.com/a-h-i/autark8s/issues/2163))
