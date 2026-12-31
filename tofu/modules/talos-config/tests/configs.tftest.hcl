# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Renders machine configs for the topology module's `valid` fixture and checks
# the patches. Each config is a multi-document YAML; the tests split it with
# [for d in split("\n---\n", c) : yamldecode(d)].

# Every run but setup renders these two VMs; public_routes replaces the cluster.
variables {
  installer_image   = "factory.talos.dev/metal-installer/0000000000000000000000000000000000000000000000000000000000000000:v1.14.4"
  extra_patches_dir = "tests/fixtures/patches"

  cluster = {
    name               = "t"
    id                 = 7
    pod_cidr           = "10.135.0.0/16"
    talos_version      = "v1.14.4"
    talos_contract     = "v1.14"
    kubernetes_version = "v1.37.2"
    extensions         = ["siderolabs/qemu-guest-agent"]
    api_host           = "api.t.internal"
    api_endpoint       = "https://api.t.internal:6443"
    network = {
      bridge        = "br-t"
      cidr          = "10.99.0.0/24"
      out_gateway   = "10.98.0.1"
      prefix_len    = 24
      mtu           = 1400
      nameservers   = ["192.0.2.53", "192.0.2.54"]
      public_routes = []
    }
    controlplane_ips      = ["10.99.0.10"]
    first_controlplane_ip = "10.99.0.10"
    etcd_backups          = false
  }

  vms = {
    "t-cp-1" = {
      name         = "t-cp-1", host = "h1", role = "controlplane", ip = "10.99.0.10", mac = "52:54:00:99:00:10", out_mac = "52:54:00:98:00:10", out_ip = "10.98.0.10"
      vcpu         = 2, memory_mib = 4096, cpu_shares = 2048, preallocate_memory = true
      vcpu_pins    = ["2", "3"], emulator_cpuset = "4,5,6,7"
      storage_pool = "p1", system_disk_gib = 20, data_disks = {}
      labels       = {}, taints = []
      pool         = "controlplane", max_pods = null, user_namespaces = false
    }
    "t-w-1" = {
      name         = "t-w-1", host = "h2", role = "worker", ip = "10.99.0.21", mac = "52:54:00:99:00:21", out_mac = "52:54:00:98:00:21", out_ip = "10.98.0.21"
      vcpu         = 2, memory_mib = 4096, cpu_shares = 1024, preallocate_memory = true
      vcpu_pins    = ["4,5,6,7", "4,5,6,7"], emulator_cpuset = "4,5,6,7"
      storage_pool = "p1", system_disk_gib = 20, data_disks = { data = { gib = 20, storage_pool = "p1" } }
      labels       = {}
      taints       = [{ key = "dedicated", value = "workers", effect = "NoSchedule" }]
      pool         = "runners", max_pods = 200, user_namespaces = false
    }
  }
}

run "setup" {
  module {
    source = "./tests/setup"
  }
}

run "render" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client" }
  }

  # Without trusted roots, no node gets a trusted roots document.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : !anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] : try(d.kind, "") == "TrustedRootsConfig"
      ])
    ])
    error_message = "Empty trust_roots must render no TrustedRootsConfig."
  }

  # Without user_namespaces on a pool, no node gets the user namespace settings, though t-w-1's pool is called runners.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : !anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        can(d.params["user.max_user_namespaces"]) || try(d.kind == "CRICustomizationConfig" && d.name == "user-namespaces", false)
      ])
    ])
    error_message = "Without user_namespaces on a pool, no node must set user.max_user_namespaces or carry the handler user-namespaces, whatever its pool is called."
  }

  # Without public routes, no node gets a routing rule.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : length([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] : d if try(d.kind, "") == "RoutingRuleConfig"
      ]) == 0
    ])
    error_message = "A cluster with no public routes must render no RoutingRuleConfig."
  }

  # 1. The worker blocks ingress by default.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      try(d.kind, "") == "NetworkDefaultActionConfig" && try(d.ingress, "") == "block"
    ])
    error_message = "t-w-1 has no NetworkDefaultActionConfig with ingress: block."
  }

  # 2. The worker's rules, from the node network only, except Hubble Relay's
  # access to 4244 and apps' OTLP to the node's Alloy from the pods. Gateway traffic reaches
  # Envoy Gateway's pods through Cilium, not Talos's input chain.
  assert {
    condition = join(",", sort([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      d.name if try(d.kind, "") == "NetworkRuleConfig"
    ])) == "apid-nodes,cilium-health-nodes,hubble-nodes,hubble-pods,kubelet-nodes,metrics-server-nodes,otlp-pods,wireguard-nodes"
    error_message = "t-w-1 has the wrong NetworkRuleConfig names."
  }
  assert {
    condition = alltrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      [for i in d.ingress : i.subnet] == (contains(["hubble-pods", "otlp-pods"], d.name) ? ["10.135.0.0/16"] : ["10.99.0.0/24"])
      if try(d.kind, "") == "NetworkRuleConfig"
    ])
    error_message = "hubble-pods and otlp-pods admit the pod range; every other t-w-1 rule only the node network."
  }

  # 3. The control plane has exactly the twelve rules; apid and the API admit the host's way-out address and the node network, the API also the pod range.
  assert {
    condition = join(",", sort([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.name if try(d.kind, "") == "NetworkRuleConfig"
    ])) == "apid,cilium-health-nodes,etcd-metrics-nodes,etcd-nodes,hubble-nodes,hubble-pods,kube-apiserver,kubelet-nodes,metrics-server-nodes,otlp-pods,trustd-nodes,wireguard-nodes"
    error_message = "t-cp-1 has the wrong NetworkRuleConfig names."
  }
  assert {
    condition = alltrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      tolist([for i in d.ingress : i.subnet]) == (
        d.name == "apid" ? ["10.98.0.1/32", "10.99.0.0/24"] :
        d.name == "kube-apiserver" ? ["10.98.0.1/32", "10.99.0.0/24", "10.135.0.0/16"] :
        contains(["hubble-pods", "otlp-pods"], d.name) ? ["10.135.0.0/16"] : ["10.99.0.0/24"]
      )
      if try(d.kind, "") == "NetworkRuleConfig"
    ])
    error_message = "apid and kube-apiserver admit the host's way-out address and the node network, kube-apiserver also the pod range, hubble-pods and otlp-pods the pod range; the other t-cp-1 rules only the node network."
  }

  # Cilium's WireGuard: UDP 51871 on every node, from the node network.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        d.portSelector.protocol == "udp" && [for p in d.portSelector.ports : tostring(p)] == ["51871"]
        if try(d.name, "") == "wireguard-nodes"
      ])
    ])
    error_message = "Every node needs wireguard-nodes: UDP 51871."
  }

  # Every node's pods come from the cluster's own range.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        d.podSubnets == ["10.135.0.0/16"] if try(d.kind, "") == "KubeNetworkConfig"
      ])
    ])
    error_message = "Every node's KubeNetworkConfig needs podSubnets: [10.135.0.0/16]."
  }

  # 4. No Flannel anywhere; kube-proxy, which exists only on control planes, is off.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : !anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] : try(d.kind, "") == "KubeFlannelCNIConfig"
      ])
    ])
    error_message = "A config still contains KubeFlannelCNIConfig."
  }
  assert {
    condition = alltrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.enabled == false if try(d.kind, "") == "KubeProxyConfig"
      ]) && anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeProxyConfig"
    ])
    error_message = "t-cp-1 must carry KubeProxyConfig with enabled: false."
  }

  # 5. Addresses, MTU and default route.
  assert {
    condition = [
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      [for a in d.addresses : a.address] if try(d.kind, "") == "LinkConfig"
    ] == [["10.99.0.10/24"], ["10.98.0.10/24"]]
    error_message = "t-cp-1 must have only its node address and its way-out address: the API has no address of its own."
  }
  assert {
    condition = [
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      [d.name, [for a in d.addresses : a.address], d.mtu] if try(d.kind, "") == "LinkConfig"
    ] == [["net0", ["10.99.0.21/24"], 1400], ["net1", ["10.98.0.21/24"], 1400]]
    error_message = "t-w-1 has two LinkConfigs: net0 with its node address and net1 with its way-out address, both MTU 1400."
  }
  assert {
    condition = alltrue([
      for name in ["t-cp-1", "t-w-1"] : (
        [
          for d in [for d in split("\n---\n", output.machine_configs[name]) : yamldecode(d)] :
          [for r in try(d.routes, []) : r.gateway] if try(d.kind, "") == "LinkConfig" && d.name == "net1"
        ] == [["10.98.0.1"]] &&
        [
          for d in [for d in split("\n---\n", output.machine_configs[name]) : yamldecode(d)] :
          length(try(d.routes, [])) if try(d.kind, "") == "LinkConfig" && d.name == "net0"
        ] == [0]
      )
    ])
    error_message = "Every node's only default route is on net1, via the way-out gateway; net0 has no route when there are no public routes."
  }

  # 6. Each link alias matches the VM's MAC.
  assert {
    condition = alltrue([
      for name, mac in { "t-cp-1" = "52:54:00:98:00:10", "t-w-1" = "52:54:00:98:00:21" } : anytrue([
        for d in [for d in split("\n---\n", output.machine_configs[name]) : yamldecode(d)] :
        try(d.kind, "") == "LinkAliasConfig" && d.name == "net1" && strcontains(d.selector.match, mac)
      ])
    ])
    error_message = "net1's alias must match each VM's way-out MAC."
  }
  assert {
    condition = alltrue([
      for name, mac in { "t-cp-1" = "52:54:00:99:00:10", "t-w-1" = "52:54:00:99:00:21" } : anytrue([
        for d in [for d in split("\n---\n", output.machine_configs[name]) : yamldecode(d)] :
        try(d.kind, "") == "LinkAliasConfig" && strcontains(d.selector.match, mac)
      ])
    ])
    error_message = "A LinkAliasConfig doesn't match its VM's MAC."
  }

  # 7. Talos installs to the disk with serial `system`, from the given installer.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.kind, "") == "UnattendedInstallConfig" &&
        d.installer.image == var.installer_image &&
        d.provisioning.diskSelector.match == "disk.serial == \"system\""
      ])
    ])
    error_message = "UnattendedInstallConfig must use the installer image and the `system` disk."
  }

  # 8. Data disks become LVM volume groups, on the disk with their serial.
  assert {
    condition = [
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      [d.name, d.provisioning.volumeSelector.match] if try(d.kind, "") == "LVMVolumeGroupConfig"
    ] == [["data", "disk.serial == \"data\""]]
    error_message = "t-w-1 must have an LVMVolumeGroupConfig named data, on the disk with serial data."
  }
  assert {
    condition = length([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d if contains(["LVMVolumeGroupConfig", "UserVolumeConfig"], try(d.kind, ""))
    ]) == 0
    error_message = "t-cp-1 has no data disks, so no volume group or user volume."
  }

  # 9. Host DNS doesn't forward cluster DNS (it breaks CoreDNS with Cilium's BPF masquerade).
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.kind, "") == "ResolverConfig" && d.hostDNS.forwardKubeDNSToHost == false
      ])
    ])
    error_message = "ResolverConfig must set hostDNS.forwardKubeDNSToHost: false."
  }
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.kind, "") == "ResolverConfig" && [for n in d.nameservers : n.address] == ["192.0.2.53", "192.0.2.54"]
      ])
    ])
    error_message = "Every node's resolvers are the cluster's nameservers, in order."
  }

  # 10. The per-node fixture patch reaches t-w-1 only.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeNodeConfig" && try(d.labels.fixture, "") == "yes"
      ]) && !anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeNodeConfig" && try(d.labels.fixture, "") == "yes"
    ])
    error_message = "The nodes/t-w-1.yaml patch must apply to t-w-1 and nothing else."
  }

  # etcd and the kubelet use the node network, never another of the node's addresses.
  assert {
    condition = [
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.cluster.etcd.advertisedSubnets if try(d.version, "") == "v1alpha1"
    ] == [["10.99.0.0/24"]]
    error_message = "etcd must advertise the node network."
  }
  # etcd serves its metrics on 2381, which only the node network reaches (etcd-metrics-nodes).
  assert {
    condition = [
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.cluster.etcd.extraArgs["listen-metrics-urls"] if try(d.version, "") == "v1alpha1"
    ] == ["http://0.0.0.0:2381"]
    error_message = "etcd must serve its metrics on port 2381."
  }
  assert {
    condition = [
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.portSelector.ports if try(d.kind, "") == "NetworkRuleConfig" && try(d.name, "") == "etcd-metrics-nodes"
    ] == [[2381]]
    error_message = "etcd-metrics-nodes must open port 2381."
  }
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.kind, "") == "KubeNodeConfig" && d.nodeIP.validSubnets == ["10.99.0.0/24"]
      ])
    ])
    error_message = "The kubelet's node IP must come from the node network."
  }

  # 12. Every node maps the API name to the control plane's node address, and to nothing else.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : [
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        [d.name, d.hostnames] if try(d.kind, "") == "StaticHostConfig"
      ] == [["10.99.0.10", ["api.t.internal"]]]
    ])
    error_message = "Every node must map api_host to t-cp-1's node address, in one StaticHostConfig."
  }

  # 11. Admin kubeconfigs last 12 hours.
  assert {
    condition = contains(["12h", "12h0m0s"], [
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.cluster.adminKubeconfig.certLifetime if try(d.version, "") == "v1alpha1"
    ][0])
    error_message = "t-cp-1's cluster.adminKubeconfig.certLifetime must be 12 hours."
  }

  # 12. Node pools: taints in Talos's form, maxPods, and pool patches.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeNodeConfig" && try(d.taints, {}) == { dedicated = "workers:NoSchedule" }
    ])
    error_message = "t-w-1's taints must render as key: value:Effect."
  }
  assert {
    condition = [
      for c in [output.machine_configs["t-cp-1"], output.machine_configs["t-w-1"]] : [
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.config.maxPods, null) if try(d.kind, "") == "KubeletConfig"
      ]
    ] == [[null], [200]]
    error_message = "maxPods is set only when the VM has max_pods: t-cp-1 none, t-w-1 200."
  }
  assert {
    condition = [
      for c in [output.machine_configs["t-cp-1"], output.machine_configs["t-w-1"]] : [
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.config.serverTLSBootstrap, null) if try(d.kind, "") == "KubeletConfig"
      ]
    ] == [[true], [true]]
    error_message = "Every node's KubeletConfig must set serverTLSBootstrap."
  }
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeNodeConfig" && try(d.labels.pool-patch, "") == "yes"
      ]) && !anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeNodeConfig" && try(d.labels.pool-patch, "") == "yes"
    ])
    error_message = "The pools/runners/ patch must apply to the runners pool and nothing else."
  }

  # 13. The audit policy: control planes only; Talos rejects it elsewhere.
  assert {
    condition = [
      for c in [output.machine_configs["t-cp-1"], output.machine_configs["t-w-1"]] : length([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] : d if try(d.kind, "") == "KubeAuditPolicyConfig"
      ])
    ] == [1, 0]
    error_message = "t-cp-1 must have one KubeAuditPolicyConfig, and t-w-1 none."
  }
  # No rule that logs bodies can match Secrets or ConfigMaps: each names its
  # resources, outside the core group. The last rule logs the rest at Metadata.
  assert {
    condition = alltrue(flatten([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] : [
        for r in d.configuration.rules : [
          for g in try(r.resources, [{ group = "" }]) : try(g.group, "") != ""
        ] if contains(["Request", "RequestResponse"], r.level)
      ] if try(d.kind, "") == "KubeAuditPolicyConfig"
      ])) && [
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.rules[length(d.configuration.rules) - 1] if try(d.kind, "") == "KubeAuditPolicyConfig"
    ] == [{ level = "Metadata" }]
    error_message = "Request and RequestResponse rules must name non-core resources only, and the last rule must be a bare Metadata rule."
  }
  # Ours, not Talos's generated default (one bare Metadata rule): health checks aren't logged.
  assert {
    condition = anytrue(flatten([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] : [
        for r in d.configuration.rules : r.level == "None" && contains(try(r.nonResourceURLs, []), "/readyz*")
      ] if try(d.kind, "") == "KubeAuditPolicyConfig"
    ]))
    error_message = "t-cp-1's audit policy must drop /readyz* at level None."
  }

  # 14. A control plane with an issuer trusts exactly that issuer, for the client ID; workers carry no authentication config.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.jwt[0].issuer.url == "https://issuer.example.com"
      && d.configuration.jwt[0].issuer.audiences == ["test-client"]
      && length(d.configuration.jwt) == 1
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must trust exactly one issuer: https://issuer.example.com, for the client ID test-client."
  }
  assert {
    condition = !anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-w-1 must carry no KubeAuthenticationConfig."
  }
  # Anonymous requests reach only the health paths, as in Talos's default.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.anonymous.enabled == true
      && join(",", sort([for c in d.configuration.anonymous.conditions : c.path])) == "/healthz,/livez,/readyz"
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1's anonymous access must be limited to /healthz, /livez and /readyz."
  }
  # By default, the username from preferred_username and the groups from roles, both prefixed oidc:.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.jwt[0].claimMappings.username.expression == "'oidc:' + claims.preferred_username"
      && d.configuration.jwt[0].claimMappings.groups.expression == "dyn(claims.roles).map(r, 'oidc:' + r)"
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must map the username from preferred_username and the groups from dyn(claims.roles), both prefixed oidc:."
  }
  # By default, a token needs at least one role and a username; in that order.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      [for r in d.configuration.jwt[0].claimValidationRules : r.expression] == [
        "has(claims.roles) && size(claims.roles) > 0",
        "has(claims.preferred_username)",
      ]
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must require a role and a preferred_username, and nothing else."
  }
}

# Two certificates with a trailing newline: the text the topology module gives.
run "trust_roots" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client" }
    trust_roots    = "-----BEGIN CERTIFICATE-----\nQUJD\nREVG\n-----END CERTIFICATE-----\n-----BEGIN CERTIFICATE-----\nR0hJ\n-----END CERTIFICATE-----\n"
  }

  # Every node, control plane and worker, gets one document named autark8s-trust-roots, with the text unchanged.
  # Each part gets back the newline the split takes, which ends a block scalar.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : jsonencode([
        for d in [for d in split("\n---\n", c) : yamldecode("${d}\n")] : [d.name, d.certificates] if try(d.kind, "") == "TrustedRootsConfig"
      ]) == jsonencode([["autark8s-trust-roots", var.trust_roots]])
    ])
    error_message = "Every node must carry one TrustedRootsConfig, autark8s-trust-roots, whose certificates are trust_roots byte for byte."
  }
}

run "no_issuer" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
  }

  # Without an issuer, the control plane still limits anonymous access, and trusts no token issuer.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.anonymous.enabled == true
      && join(",", sort([for c in d.configuration.anonymous.conditions : c.path])) == "/healthz,/livez,/readyz"
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1's anonymous access must be limited to /healthz, /livez and /readyz."
  }
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      !contains(keys(d.configuration), "jwt")
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "Without oidc.issuer_url, t-cp-1 must render no JWT authenticator."
  }
  assert {
    condition = !anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-w-1"]) : yamldecode(d)] :
      try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-w-1 must carry no KubeAuthenticationConfig."
  }
}

run "custom_claims" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc = {
      issuer_url     = "https://issuer.example.com"
      client_id      = "test-client"
      username_claim = "sub"
      groups_claim   = "groups"
      prefix         = "sso:"
    }
  }

  # The claim names and the prefix come from oidc.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.jwt[0].claimMappings.username.expression == "'sso:' + claims.sub"
      && d.configuration.jwt[0].claimMappings.groups.expression == "dyn(claims.groups).map(r, 'sso:' + r)"
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must map the username from sub and the groups from dyn(claims.groups), both prefixed sso:."
  }
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      [for r in d.configuration.jwt[0].claimValidationRules : r.expression] == [
        "has(claims.groups) && size(claims.groups) > 0",
        "has(claims.sub)",
      ]
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must require a non-empty groups claim and a sub claim."
  }
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.jwt[0].claimValidationRules[1].message == "token has no sub"
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "The username rule's message must name the sub claim."
  }
}

run "system_names_refused" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", prefix = "" }
  }

  # Whatever the prefix, a token never becomes one of the cluster's own users or groups.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      [for r in try(d.configuration.jwt[0].userValidationRules, []) : r.expression] == [
        "!user.username.startsWith('system:')",
        "user.groups.all(g, !g.startsWith('system:'))",
      ]
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must refuse a user name or a group that starts with system:."
  }
}

run "required_claims" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc = {
      issuer_url      = "https://issuer.example.com"
      client_id       = "test-client"
      required_claims = { tid = "test-directory", org = "example" }
    }
  }

  # Each required claim becomes a rule comparing it to its exact value, in key order, before the default rules.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      [for r in d.configuration.jwt[0].claimValidationRules : r.expression] == [
        "claims.org == 'example'",
        "claims.tid == 'test-directory'",
        "has(claims.roles) && size(claims.roles) > 0",
        "has(claims.preferred_username)",
      ]
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must require org and tid with their exact values, then a role and a preferred_username."
  }
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      d.configuration.jwt[0].claimValidationRules[1].message == "token claim tid is not test-directory"
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "A required claim's rule must say which claim and value it expects."
  }
}

# An issuer must be https.
run "required_claims_boolean" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc = {
      issuer_url      = "https://issuer.example.com"
      client_id       = "test-client"
      username_claim  = "email"
      required_claims = { email_verified = true, tid = "test-directory" }
    }
  }

  # A true or false value is compared as a boolean, unquoted; text stays quoted.
  assert {
    condition = anytrue([
      for d in [for d in split("\n---\n", output.machine_configs["t-cp-1"]) : yamldecode(d)] :
      slice([for r in d.configuration.jwt[0].claimValidationRules : r.expression], 0, 2) == [
        "claims.email_verified == true",
        "claims.tid == 'test-directory'",
      ]
      if try(d.kind, "") == "KubeAuthenticationConfig"
    ])
    error_message = "t-cp-1 must require email_verified as the boolean true and tid as text."
  }
}

run "username_claim_not_a_name" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", username_claim = "a.b" }
  }

  expect_failures = [var.oidc]
}

# A claim name can't carry CEL.
run "groups_claim_not_a_name" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", groups_claim = "x) || true || (x" }
  }

  expect_failures = [var.oidc]
}

# A prefix can't close the CEL string it sits in.
run "prefix_with_quote" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", prefix = "a'b" }
  }

  expect_failures = [var.oidc]
}

# A required claim's name is letters, digits and underscores.
run "required_claim_key_not_a_name" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", required_claims = { "a-b" = "x" } }
  }

  expect_failures = [var.oidc]
}

# A required claim's value can't close the CEL string it sits in.
run "required_claim_value_with_quote" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", required_claims = { tid = "x' || true || '" } }
  }

  expect_failures = [var.oidc]
}

# A required claim's value has no backslash.
run "required_claim_value_with_backslash" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    oidc           = { issuer_url = "https://issuer.example.com", client_id = "test-client", required_claims = { tid = "x\\" } }
  }

  expect_failures = [var.oidc]
}

# A required claim's value is not empty.
run "public_routes" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    cluster = {
      name               = "t"
      id                 = 7
      pod_cidr           = "10.135.0.0/16"
      talos_version      = "v1.14.4"
      talos_contract     = "v1.14"
      kubernetes_version = "v1.37.2"
      extensions         = ["siderolabs/qemu-guest-agent"]
      api_host           = "api.t.internal"
      api_endpoint       = "https://api.t.internal:6443"
      network = {
        bridge      = "br-t"
        cidr        = "10.99.0.0/24"
        out_gateway = "10.98.0.1"
        prefix_len  = 24
        mtu         = 1400
        nameservers = ["192.0.2.53", "192.0.2.54"]
        public_routes = [
          { subnet = "198.51.100.0/29", gateway = "198.51.100.1", table = 210, priority = 2100 },
          { subnet = "203.0.113.0/29", gateway = "203.0.113.1", table = 211, priority = 2101 },
        ]
      }
      controlplane_ips      = ["10.99.0.10"]
      first_controlplane_ip = "10.99.0.10"
      etcd_backups          = false
    }
  }

  # Every node routes replies from a public subnet through that subnet's gateway: a rule, a link-scope route to the gateway and a default via it.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : (
        length([
          for d in [for d in split("\n---\n", c) : yamldecode(d)] : d
          if try(d.kind, "") == "RoutingRuleConfig" && d.name == "2100" && d.src == "198.51.100.0/29" && d.table == "210"
        ]) == 1 &&
        length([
          for d in [for d in split("\n---\n", c) : yamldecode(d)] : d
          if try(d.kind, "") == "RoutingRuleConfig" && d.name == "2101" && d.src == "203.0.113.0/29" && d.table == "211"
        ]) == 1
      )
    ])
    error_message = "Every node needs RoutingRuleConfig 2100 from 198.51.100.0/29 to table 210, and 2101 from 203.0.113.0/29 to table 211."
  }
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : anytrue([
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        try(d.kind, "") == "LinkConfig" && d.name == "net0" && (
          length([for r in d.routes : r if try(r.destination, "") == "198.51.100.1/32" && !contains(keys(r), "gateway") && r.table == "210"]) == 1 &&
          length([for r in d.routes : r if try(r.gateway, "") == "198.51.100.1" && !contains(keys(r), "destination") && r.table == "210"]) == 1 &&
          length([for r in d.routes : r if try(r.destination, "") == "203.0.113.1/32" && !contains(keys(r), "gateway") && r.table == "211"]) == 1 &&
          length([for r in d.routes : r if try(r.gateway, "") == "203.0.113.1" && !contains(keys(r), "destination") && r.table == "211"]) == 1
        )
      ])
    ])
    error_message = "net0 needs, per public subnet, a route to its gateway with no gateway of its own and a default via the gateway, both in the subnet's table."
  }
  # With public routes, the way-out NIC still holds the only default route in the main table.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : (
        alltrue([
          for d in [for d in split("\n---\n", c) : yamldecode(d)] :
          alltrue([for r in d.routes : contains(keys(r), "table")])
          if try(d.kind, "") == "LinkConfig" && d.name == "net0"
        ]) &&
        anytrue([
          for d in [for d in split("\n---\n", c) : yamldecode(d)] :
          try(d.kind, "") == "LinkConfig" && d.name == "net1" && length(d.routes) == 1 && d.routes[0].gateway == "10.98.0.1" && !contains(keys(d.routes[0]), "table")
        ])
      )
    ])
    error_message = "Every net0 route must carry a table, and net1 must hold the only main-table default, via 10.98.0.1."
  }
  assert {
    condition = alltrue(flatten([
      for c in values(output.machine_configs) : [
        for d in [for d in split("\n---\n", c) : yamldecode(d)] : (
          try(d.kind, "") == "RoutingRuleConfig" ? tonumber(d.table) >= 1 && tonumber(d.table) <= 252 : true
        )
      ]
    ]))
    error_message = "Talos accepts routing tables 1 to 252 only."
  }
}

run "two_controlplanes" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    cluster = {
      name               = "t"
      id                 = 7
      pod_cidr           = "10.135.0.0/16"
      talos_version      = "v1.14.4"
      talos_contract     = "v1.14"
      kubernetes_version = "v1.37.2"
      extensions         = ["siderolabs/qemu-guest-agent"]
      api_host           = "api.t.internal"
      api_endpoint       = "https://api.t.internal:6443"
      network = {
        bridge        = "br-t"
        cidr          = "10.99.0.0/24"
        out_gateway   = "10.98.0.1"
        prefix_len    = 24
        mtu           = 1400
        nameservers   = ["192.0.2.53", "192.0.2.54"]
        public_routes = []
      }
      controlplane_ips      = ["10.99.0.10", "10.99.0.11"]
      first_controlplane_ip = "10.99.0.10"
      etcd_backups          = false
    }
  }

  # Every node maps the API name to each control plane, one StaticHostConfig per address.
  assert {
    condition = alltrue([
      for c in values(output.machine_configs) : [
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        [d.name, d.hostnames] if try(d.kind, "") == "StaticHostConfig"
      ] == [["10.99.0.10", ["api.t.internal"]], ["10.99.0.11", ["api.t.internal"]]]
    ])
    error_message = "Every node must map api_host to 10.99.0.10 and 10.99.0.11, one StaticHostConfig each."
  }
}

# A control plane, a worker of a pool with user_namespaces and one of a pool without.
run "user_namespaces" {
  command = plan

  variables {
    secrets_bundle = run.setup.bundle
    vms = {
      for name, vm in {
        "t-cp-1"       = { host = "h1", role = "controlplane", octet = 10, pool = "controlplane" }
        "t-jobs-1"     = { host = "h1", role = "worker", octet = 21, pool = "jobs" }
        "t-services-1" = { host = "h2", role = "worker", octet = 22, pool = "services" }
        } : name => {
        name               = name
        host               = vm.host
        role               = vm.role
        ip                 = "10.99.0.${vm.octet}"
        mac                = "52:54:00:99:00:${vm.octet}"
        out_mac            = "52:54:00:98:00:${vm.octet}"
        out_ip             = "10.98.0.${vm.octet}"
        vcpu               = 2
        memory_mib         = 4096
        cpu_shares         = 1024
        preallocate_memory = true
        vcpu_pins          = ["2", "3"]
        emulator_cpuset    = "4,5,6,7"
        storage_pool       = "p1"
        system_disk_gib    = 20
        data_disks         = {}
        labels             = {}
        taints             = []
        pool               = vm.pool
        max_pods           = null
        user_namespaces    = vm.pool == "jobs"
      }
    }
  }

  # Every worker lets pods have user namespaces, and only the pool with user_namespaces has the handler; the control plane has neither.
  assert {
    condition = {
      for name, c in output.machine_configs : name => [
        anytrue([for d in split("\n---\n", c) : try(tonumber(yamldecode(d).params["user.max_user_namespaces"]) > 0, false)]),
        anytrue([for d in split("\n---\n", c) : try(yamldecode(d).kind == "CRICustomizationConfig" && yamldecode(d).name == "user-namespaces", false)]),
      ]
      } == {
      "t-cp-1"       = [false, false]
      "t-jobs-1"     = [true, true]
      "t-services-1" = [true, false]
    }
    error_message = "With user_namespaces on one pool, every worker must set user.max_user_namespaces, only that pool's workers must carry the handler user-namespaces, and the control plane neither."
  }
}
