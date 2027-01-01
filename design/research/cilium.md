# Cilium

What Cilium does on Talos, with L2 announcements and two NICs, direct server return, WireGuard encryption, network policy and Cluster Mesh. Checked on 2026-11-04. **V** is read in the cited source, **I** is inference.

## Cilium on Talos

From Sidero's guide, whose examples pin Cilium 1.18.0. V: https://docs.siderolabs.com/kubernetes-guides/cni/deploying-cilium

- **No CNI from Talos (1.14):** delete `KubeFlannelCNIConfig` with `$patch: delete`, and set `KubeProxyConfig` to `enabled: false`. Nodes aren't marked ready until a CNI runs. V: same page
- **Values:**
  - `ipam.mode: kubernetes`;
  - `cgroup.autoMount.enabled: false` and `cgroup.hostRoot: /sys/fs/cgroup`, because Talos already mounts cgroupv2 and bpffs;
  - kube-proxy-free: `kubeProxyReplacement: true`, `k8sServiceHost: localhost` and `k8sServicePort: 7445` (KubePrism);
  - `securityContext.capabilities.ciliumAgent`: `CHOWN, KILL, NET_ADMIN, NET_RAW, IPC_LOCK, SYS_ADMIN, SYS_RESOURCE, DAC_OVERRIDE, FOWNER, SETGID, SETUID`. It's the default set without `SYS_MODULE`, because Talos doesn't let workloads load kernel modules;
  - `securityContext.capabilities.cleanCiliumState`: `NET_ADMIN, SYS_ADMIN, SYS_RESOURCE`.
  - V: same page
- **`devices`:** a comma-separated list; `+` is a prefix wildcard and `!` excludes, e.g. `net0,eth+,!eth0`. Empty means auto-detection. V (code): https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/values.yaml#L933-L937
  - Auto-detection takes devices "which have the default route on the host or have Kubernetes InternalIP or ExternalIP assigned". V: https://docs.cilium.io/en/v1.20/network/kubernetes/kubeproxy-free/
  - L2 announcements use only interfaces in `devices`. V: https://docs.cilium.io/en/v1.20/network/l2-announcements/
- **CoreDNS:** Talos's `forwardKubeDNSToHost=true` (the default) together with Cilium's `bpf.masquerade=true` can break CoreDNS. Setting `forwardKubeDNSToHost=false` fixes it. V: same page as the Talos guide

## L2 announcements and LB-IPAM (Cilium 1.20.4, checked 2026-11-20)

- **L2 announcements** answer ARP for a Service's addresses from one node per Service (a lease), on the interfaces in `devices`. They are off by default and turn on with `l2announcements.enabled`; each lease renewal is an API call, so the docs advise raising `k8sClientRateLimit`. V: https://docs.cilium.io/en/v1.20/network/l2-announcements/
- **A pool's `serviceSelector`** limits the Services a `CiliumLoadBalancerIPPool` serves. A Service no pool selects stays pending. V: https://docs.cilium.io/en/v1.20/network/lb-ipam/
- **A /32 block is valid,** and a pool's first and last addresses are assignable. V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/k8s/apis/cilium.io/v2/lbipam_types.go#L73-L78
- **Replies of an LB Service** are reverse-NATed in eBPF, then leave by `fib_redirect` with only `SKIP_NEIGH`. A reply from a remote backend is looked up with the service address as source, so a rule on the public subnet applies. V (code): https://github.com/cilium/cilium/blob/v1.20.4/bpf/lib/nodeport.h#L2167-L2317 and https://github.com/cilium/cilium/blob/v1.20.4/bpf/lib/fib.h#L84-L184
- **Cilium's routing tables and rules:** table 200 (IPsec) and 202 (VTEP), and priorities 9, 10, 20, 100 and 110 to 112. The tables 210 to 252 are free. V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/datapath/linux/linux_defaults/linux_defaults.go#L12-L118
- **`enable-remote-node-masquerade`** is set through `extraConfig`, and `enable-bpf-masquerade` must be on. The chart renders it. L (`helm template` 1.20.4).

## Two NICs: replies, devices and L2 announcements (Cilium 1.20.4, checked 2026-11-21)

Read from the code first, then observed live: "Two NICs, observed" below.

- **A reply from a local backend** is routed first in `bpf_lxc` with the pod's address as source, so a rule on the public subnet doesn't match. V (code): https://github.com/cilium/cilium/blob/v1.20.4/bpf/bpf_lxc.c#L1337-L1344 and https://github.com/cilium/cilium/blob/v1.20.4/bpf/lib/fib.h#L324-L351
- **The second lookup** happens at the device's egress, after the reverse DNAT is known, with the public address as source, so the rule does apply. It acts only when it picks another device: `nodeport_fib_lookup_and_redirect` returns early when the route's device is the current one. With one NIC the reply keeps the first lookup's next hop. Upstream issue, open, no fix: https://github.com/cilium/cilium/issues/50064. V (code): https://github.com/cilium/cilium/blob/v1.20.4/bpf/lib/nodeport.h#L238-L260 and https://github.com/cilium/cilium/blob/v1.20.4/bpf/lib/nodeport_egress.h#L511-L523
- **After the redirect** the first pass returns before the source is rewritten; the packet goes through the other device's egress, where the source is restored and the SNAT is skipped. V (code): https://github.com/cilium/cilium/blob/v1.20.4/bpf/lib/nodeport_egress.h#L551-L576. I: that the second pass runs the other device's egress program; Cilium relies on it for egress gateway ("Send packet to the correct egress interface, and SNAT it there", same file L405-L409).
- **Masquerade** runs on every device in the list, with the device's own address. V: https://docs.cilium.io/en/v1.20/network/concepts/masquerading/ and V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/datapath/loader/netdev.go#L29-L49
- **With several devices,** Cilium's direct routing device is one with the Kubernetes node address. V: https://docs.cilium.io/en/v1.20/network/kubernetes/kubeproxy-free/ (NodePort devices, port and bind settings)
- **A `Local` Service on L2 announcements:** the code announces it only from nodes with an alive local backend, and releases the lease when a node stops being a candidate. The docs at the same tag still say the feature is incompatible with `Local`; they are stale. V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/l2announcer/l2announcer.go#L412-L414, https://github.com/cilium/cilium/blob/v1.20.4/pkg/l2announcer/l2announcer.go#L141-L151 and https://github.com/cilium/cilium/blob/v1.20.4/pkg/l2announcer/l2announcer.go#L1237
- **L2 announcements without `interfaces`** use every device in `devices`. V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/l2announcer/l2announcer.go#L582-L611
- **`fib-table-id` annotation:** a hidden agent flag, `--fib-table-id-annotation`, and the pod annotation `network.cilium.io/fib-table-id` make a pod's replies use one routing table, bypassing the ip rules. It applies to all of that pod's egress. V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/endpoint/endpoint.go#L1916-L1919 and https://github.com/cilium/cilium/blob/v1.20.4/bpf/bpf_lxc.c#L1337-L1346

### Two NICs, observed (Cilium 1.20.4, Talos 1.14.6, 2026-11-21)

Each node has `enp1s0` (the node address, the public addresses, table 210) and `enp2s0` (the default route). `devices` is `enp+`; the direct routing device is not set.

- **Both NICs are Cilium's devices,** with `enp1s0`, which has the node address, as the direct routing device: `cilium-dbg status --verbose` prints `enp1s0 <node address> (Direct Routing), enp2s0 <way-out address>`, and `Masquerading: BPF [enp1s0, enp2s0]`. V: observed on a cluster, 2026-11-21
- **A reply from a local backend leaves by the node NIC.** With Envoy on the node that holds the lease, every frame from the public address left `enp1s0` for the MAC the SYN came from (the vSwitch gateway), and `enp2s0` carried none. The same held under `Local` and under `Cluster`. V: observed on a cluster, 2026-11-21 (`autark8s-prove-public-reply`, `talosctl pcap` on both NICs)
- **`Cluster` with Envoy on another node** answers too: the announcing node forwards to Envoy's node, and Envoy logs the announcing node's address as the client. Under `Local` it logs the client's own address. V: observed on a cluster, 2026-11-21
- **The lease follows the backend under `Local`:** with Envoy on `worker-1` and the lease on `worker-2`, switching the Service from `Cluster` to `Local` moved the lease to `worker-1` within seconds. V: observed on a cluster, 2026-11-21
- **The load balancer mode is `SNAT`,** the default; DSR is not set. V: observed on a cluster, 2026-11-21

## Direct server return (Cilium 1.20, checked 2026-11-21, run on a cluster 2026-11-23)

Read for the option in [direct-server-return.md](../networking/direct-server-return.md): Geneve dispatch and path MTU discovery. The other clusters run the default `SNAT` mode.

- **DSR sends the reply from the backend's node,** with the service's address as source, so the backend sees the client's address under `externalTrafficPolicy: Cluster`. V: https://docs.cilium.io/en/v1.20/network/kubernetes/kubeproxy-free/
- **The reply leaves Envoy's node by its node NIC.** With the lease on `worker-2` and Envoy on `worker-1`, every frame from the public address left `worker-1`'s `enp1s0` for the vSwitch gateway's MAC, and its `enp2s0` carried none. V: observed on a cluster, 2026-11-23 (Cilium 1.20.4, `talosctl pcap` on both NICs)
- **Envoy logs the client's own address** under `Cluster`, where `SNAT` mode logs the announcing node's. V: observed on a cluster, 2026-11-23
- **Dispatch:** `opt` (the default) and `ipip` don't work with WireGuard encryption. `geneve` does with native routing; it needs `tunnelProtocol: geneve` and travels between node addresses. V: https://docs.cilium.io/en/v1.20/network/kubernetes/kubeproxy-free/ and https://docs.cilium.io/en/v1.20/security/network/encryption-wireguard/
- **Open issues at 1.20.4:**
  - With Geneve DSR, packets after the first can exceed the MTU by 12 bytes unless `pmtuDiscovery.enabled` is on. V: https://github.com/cilium/cilium/issues/49673
  - No conntrack bypass for Geneve DSR in native routing. V: https://github.com/cilium/cilium/issues/49922
  - DSR's reverse NAT can use a closed conntrack entry when a direct connection reuses the tuple; impact not assessed. V: https://github.com/cilium/cilium/issues/50114
- **L2 announcements and LB-IPAM with DSR:** nothing documents them as incompatible, or as tested. I. They work together on a cluster: an address announced by one node answers from an Envoy on another. V: observed on a cluster, 2026-11-23
- **Geneve dispatch needs UDP 6081 open in Talos's firewall** on every node, from the node network. The Geneve packet is addressed to the backend node's own address, so after WireGuard decrypts it, it goes up the host stack, where Talos's input chain drops it. The packet shows on `cilium_wg0` and never on `cilium_geneve`, and neither Hubble nor `cilium-dbg monitor --type drop` shows the drop. A connection then answers only when Envoy runs on the announcing node. V: observed on a cluster, 2026-11-23; fixed by a `NetworkRuleConfig` for UDP 6081, applied without a reboot
- **Under DSR the reply leaves Envoy's node, not the announcing one:** the SYN arrives on the lease holder's `enp1s0`, and the SYN-ACK leaves Envoy's node's `enp1s0` for the same gateway MAC. `autark8s-prove-public-reply` captures both nodes for this. V: observed on a cluster, 2026-11-23 and 2026-11-30

## In a rootless container

Tried on 2026-12-26 with Cilium 1.20.6 on Talos nodes in rootless podman 6.2.1, on Fedora 45 with kernel 7.3.10.

- **The kernel refuses every eBPF map and program in a rootless container,** with every capability given: `mount bpffs` is denied, a map gives `map create failed: Operation not permitted`, and a program load ends in `-EPERM`. V (tried)
- **The agent stops in `mount-bpf-fs`,** and with every optional eBPF feature off it still exits. No Helm value changes it. V (tried)
- **Not tried:** rootful podman, a BPF token, a cluster on flannel without Cilium.

## WireGuard encryption

- **Port:** UDP 51871 on every node; "all Cilium cluster nodes" must reach each other on it. V: https://docs.cilium.io/en/v1.20/security/network/encryption-wireguard/
- **Values:** `encryption.enabled=true` and `encryption.type=wireguard` encrypt pod-to-pod traffic. `encryption.nodeEncryption=true`, marked beta, also encrypts node-to-node traffic. V: same page
- **Control planes opt out of node encryption** by default, through the label `node-role.kubernetes.io/control-plane`, so workers can always reach the API to update their keys. Pod traffic to and from them is still encrypted. V: same page
- **Kernel:** in-kernel WireGuard, Linux 5.6 or newer. V: same page
- **Known issue:** packets can drop while the WireGuard device is reconfigured, when endpoints or nodes change (cilium/cilium#33159). V: same page
- **Egress to endpoints Cilium hasn't learned yet leaves unencrypted.** Encryption uses the same lookup as policy to decide whether a destination is a Cilium endpoint on another node. Until a new pod's or node's address reaches this node, packets to it go out in plain text, as if leaving the cluster. Workarounds: egress policy that denies or narrows `world`, or strict egress. V: https://docs.cilium.io/en/v1.20/security/network/encryption/ (Known Issues)
- **Strict egress:** `encryption.strictMode.egress.enabled` with `encryption.strictMode.egress.cidr` set to the pod range "enforces that traffic exiting a node to the set CIDR is always encrypted". Traffic to a new pod waits until its address reaches the node. V: same page
  - IPv4 only: "IPv6 traffic is not protected by the strict mode and can be leaked". V: same page
  - With direct routing and node and pod ranges that don't overlap, it needs no dynamic lookups. Otherwise `allowRemoteNodeIdentities: true`, which allows unencrypted traffic to and from node addresses. V: same page
- **Strict ingress:** `encryption.strictMode.ingress.enabled` drops "any cluster-internal ingress traffic that did not arrive on the node through the WireGuard tunnel". It works with native routing, needs WireGuard, and doesn't work with CNI chaining. V: same page
  - It doesn't cover node-to-node traffic, only pod traffic to local endpoints. V: same page
  - It relies on Cilium's BPF programs on "all pod-routable network interfaces": an interface Cilium doesn't manage lets unencrypted pod traffic in. V: same page
- **Both are off by default.** V (code): https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/values.yaml#L1159-L1173
- **Without them, unencrypted traffic from the node segment reaches pods.** V: observed in a lab, 2026-11-17 (strict modes and host firewall off): a host on the node bridge with no WireGuard key routed a pod IP via its node, and a pod with no network policy answered over plain HTTP; a pod behind a NetworkPolicy timed out. Talos's firewall doesn't see this traffic ([talos.md](talos.md)).
- **A forged pod source got `world` in a lab, with strict ingress on or off, which contradicts the source.** V: observed in a lab, 2026-11-17 (world deny on): a host on the node bridge sent plain text from a real pod's address to a pod on another node. Hubble showed the source as `world` and the deny dropped it, the same with strict ingress off on that node. To a pod the deny exempts, the same packet was forwarded as `world` with strict ingress on. Strict ingress showed no effect in this setup.
  - By the source, a known pod's address gives that pod's identity, and strict ingress drops its unencrypted traffic to a pod on the node. V (code), the same at 1.20.4 and 1.20.6: https://github.com/cilium/cilium/blob/v1.20.6/bpf/bpf_host.c#L580-L608 and #L646-L652
  - Why the lab saw otherwise isn't known. The design doesn't rest on this observation.
- **A config change doesn't restart the agents or the operator.** `rollOutCiliumPods` and `operator.rollOutPods` default to `false`. Set to `true`, the chart puts a checksum of `cilium-config` on their pod templates, so a change rolls them. V (code): https://github.com/cilium/cilium/blob/v1.20.4/install/kubernetes/cilium/values.yaml#L226 and #L3239; rendered.

## Network policy

- **Default deny, per direction:** an endpoint that any rule with an ingress section selects allows only what's explicitly allowed on ingress; the same for egress. `enableDefaultDeny: {ingress: false}` makes a rule not count for this. It doesn't apply to L7 rules. V: https://docs.cilium.io/en/v1.20/security/policy/intro/
- **Deny beats allow:** deny policies "take precedence over allow policies", whether they're Cilium, cluster-wide Cilium or Kubernetes policies. So an allow can't make an exception to a deny; the deny's selector has to. V: https://docs.cilium.io/en/v1.20/security/policy/deny/
- **The `world` entity** is every endpoint outside the cluster, the same as `0.0.0.0/0`. V: https://docs.cilium.io/en/v1.20/security/policy/layer3/
- **Service traffic from outside, under native routing:** it has the `world` identity when the LB picked an endpoint on the node it arrived at, and `remote-node` when it's forwarded to another node, which matches `fromEntities: cluster`. V: https://docs.cilium.io/en/v1.20/security/policy/caveats/

### Enforcement, entities, names and ports (checked 2026-11-19)

- **Enforcement modes:** `default` puts an endpoint in deny only once a rule selects it; `always` means "policy enforcement is enabled on all endpoints even if no rules select specific endpoints"; `never` turns it off. V: https://docs.cilium.io/en/v1.20/security/policy/intro/
- **Audit mode** (`policyAuditMode`) "configures Cilium to allow all traffic while logging all connections that would otherwise be dropped". L3 and L4 only. V: https://docs.cilium.io/en/v1.20/security/policy-creation/
- **The local host reaches its own endpoints:** "Kubernetes will automatically allow all communication from the local host of all local endpoints". `--allow-localhost=policy` turns that off. V: https://docs.cilium.io/en/v1.20/security/policy/layer3/#access-to-from-local-host
  - The flag's default is `auto`, which "defaults to policy except when running in Kubernetes where it then defaults to 'always'". V (code): https://github.com/cilium/cilium/blob/v1.20.4/pkg/option/config.go
  - The docs don't say how it interacts with the host firewall.
- **Entities:** V: https://docs.cilium.io/en/v1.20/security/policy/layer3/#entities-based
  - `host` is the local host, including host-network containers on it.
  - `remote-node` is "Any node in any of the connected clusters other than the local host".
  - `cluster` covers `host`, `remote-node`, `init`, `ingress`, `health` and `kube-apiserver`, plus the cluster's endpoints.
  - `world` is the same as `0.0.0.0/0`.
- **`toServices`** on a Service with a selector "uses the discovered services' label selector as an endpoint selector". For the API server, the `kube-apiserver` entity is the way. V: https://docs.cilium.io/en/v1.20/security/policy/layer3/#services-based
- **DNS names (`toFQDNs`):** in `matchPattern`, `*` matches within one DNS label, and `**.` matches one or more labels but not the bare domain. V: https://docs.cilium.io/en/v1.20/security/policy/layer3/#dns-based
  - It needs "an L7 policy allowing DNS requests (`rules.dns` YAML block)", and the L7 proxy. V: same page
  - "`toFQDNs` rules do nothing if there is no L7 DNS rule covering the endpoint." V: https://docs.cilium.io/en/v1.20/security/policy/troubleshooting/#troubleshooting-tofqdns-rules
- **Ports are checked after Service translation:** "Layer 4 policies apply to ports after service port mapping has been applied". V: https://docs.cilium.io/en/v1.20/security/policy/layer4/#limit-ingress-egress-ports
- **Port ranges:** in a Cilium policy, `endPort` is ignored with a named port. V: https://docs.cilium.io/en/v1.20/security/policy/layer4/#example-port-ranges
- **Named egress ports resolve across all pods.** cilium/cilium#30003, "NetworkPolicy with named port is not working when there are more than one port with the same name": egress looks a name up globally, so a name two pods use for different ports breaks the rule; ingress names the selected pod's own port. Closed on 2026-03-12 by PR #44429; whether v1.20.4 carries the fix wasn't checked. #24779 reported the same and was closed as stale. V: https://github.com/cilium/cilium/issues/30003 and https://github.com/cilium/cilium/issues/24779
  - No Cilium doc page says this.

### Network policy, observed (lab, Cilium 1.20.4, 2026-11-19)

- **A control-plane node's traffic has the `kube-apiserver` identity, and `remote-node` rules match it.** A host-network pod on a control-plane node reaching a pod on a worker was admitted by `fromEntities: remote-node`. The docs don't say so. V: observed in a lab, 2026-11-19
- **The local-host default holds under `always`:** a host-network pod reaching a pod on its own node shows `policy-verdict:L3-Only INGRESS ALLOWED` with no policy for it, and also when Flux's NetworkPolicies select the pod. From another node, the same traffic shows `AUDITED`. V: observed in a lab, 2026-11-19
- **Kubernetes NetworkPolicy `endPort` is enforced:** a range including the port forwarded; a range without it was audited. V: observed in a lab, 2026-11-19
- **`**.objects.example.com`** admitted `bucket.region.objects.example.com` and `region.objects.example.com`, and not the bare `objects.example.com`. V: observed in a lab, 2026-11-19
- **Audit mode shows in Hubble** as `policy-verdict:none … AUDITED`; the filter is `--verdict AUDIT`. V: observed in a lab, 2026-11-19

## Cluster Mesh

Checked on 2026-11-11, against Cilium 1.20.4's docs.

- **Prerequisites:**
  - All clusters' Cilium versions differ by no more than one minor release.
  - "PodCIDR ranges in all clusters and all nodes must be non-conflicting and unique IP addresses."
  - "Nodes in all clusters must have IP connectivity between each other using the configured InternalIP for each node", typically through peering or VPN tunnels.
  - The network between clusters allows the inter-cluster ports.
  - V: https://docs.cilium.io/en/v1.20/network/clustermesh/setup/
- **Native routing:** each cluster's native routing CIDR must cover all the pod ranges of all connected clusters, such as `ipv4NativeRoutingCIDR: 10.0.0.0/8`. Pods in all clusters must reach each other directly. V: same page
- **Name and ID:** each cluster has a unique name (at most 32 characters, lower-case alphanumerics and dashes) and a unique numeric ID from 1 to 255, best set at install as the Helm values `cluster.name` and `cluster.id`. V: same page
- **Changing the ID or name** in a cluster with running workloads means restarting all workloads: "The cluster ID is used to generate the security identity". V: same page
- **Service ranges** aren't among the prerequisites. I: from the list above.
