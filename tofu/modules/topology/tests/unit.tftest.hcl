# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Unit tests for the topology module, against the fixtures in tests/fixtures/.
# `valid` checks the normalised outputs; every other case breaks one rule and
# must fail a precondition: on output.hosts for the host-list rules, on
# output.vms for the rest.

run "valid" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    cluster      = "t"
  }

  assert {
    condition     = output.vms["t-cp-1"].vcpu_pins == ["2", "3"]
    error_message = "An exclusive VM takes the host's exclusive cores, one per vCPU."
  }
  assert {
    condition     = output.vms["t-cp-1"].emulator_cpuset == "4,5,6,7"
    error_message = "The emulator threads run on the host's shared cores."
  }
  assert {
    condition     = output.vms["t-w-1"].vcpu_pins == ["4,5,6,7", "4,5,6,7"]
    error_message = "A shared VM floats every vCPU over the shared cores."
  }
  assert {
    condition     = output.cluster.id == 7 && output.cluster.pod_cidr == "10.135.0.0/16"
    error_message = "A cluster's pod range is 10.(128+id).0.0/16."
  }
  assert {
    condition = (
      output.cluster.network.bridge == "br-vlan4000" &&
      output.cluster.network.cidr == "10.32.7.0/24" &&
      output.cluster.network.prefix_len == 24 &&
      output.cluster.network.mtu == 1400 &&
      output.cluster.network.vlan == 4000
    )
    error_message = "A cluster on the vSwitch with VLAN 4000 has the node network 10.32.<id>.0/24 on the bridge br-vlan4000, MTU 1400, VLAN 4000."
  }
  assert {
    condition     = output.cluster.network.nameservers == ["9.9.9.9", "149.112.112.112"]
    error_message = "With no project file and no dns in the cluster file, every node uses Quad9's resolvers."
  }
  assert {
    condition = (
      output.cluster.network.out_name == "t-out" &&
      output.cluster.network.out_bridge == "br-out-7" &&
      output.cluster.network.out_cidr == "10.33.7.0/24" &&
      output.cluster.network.out_gateway == "10.33.7.1"
    )
    error_message = "The way-out network of a cluster with id 7 is t-out on br-out-7, 10.33.7.0/24, with the host at 10.33.7.1."
  }
  assert {
    condition     = output.vms["t-w-1"].out_ip == "10.33.7.21" && output.vms["t-w-1"].out_mac == "52:54:00:21:07:15" && output.vms["t-cp-1"].out_ip == "10.33.7.10"
    error_message = "A VM's way-out address is 10.33.<id>.<ip_last_octet>, and its MAC is 52:54:00:21 plus the id and the octet."
  }
  assert {
    condition     = output.vms["t-w-1"].ip == "10.32.7.21" && output.vms["t-w-1"].mac == "52:54:00:20:07:15"
    error_message = "A VM's address is 10.32.<id>.<ip_last_octet>, and its MAC is 52:54:00 plus the address's last three octets."
  }
  assert {
    condition     = output.cluster.api_endpoint == "https://k8s.t.infra.example.com:6443" && output.cluster.api_host == "k8s.t.infra.example.com"
    error_message = "The API endpoint is the cluster's api_hostname."
  }
  assert {
    condition     = keys(output.hosts) == ["h1", "h2"]
    error_message = "Only the listed hosts that have VMs are in output.hosts: h3 has none."
  }
  assert {
    condition = (
      output.vms["t-cp-1"].labels["topology.kubernetes.io/zone"] == "h1" &&
      output.vms["t-cp-1"].labels["topology.kubernetes.io/region"] == "az1.local"
    )
    error_message = "A node's zone and region labels are its host's name and region."
  }
  assert {
    condition = (
      output.vms["t-w-1"].labels["topology.kubernetes.io/zone"] == "h2" &&
      output.vms["t-w-1"].labels["topology.kubernetes.io/region"] == "az2.local"
    )
    error_message = "Each node takes the labels of its own host."
  }
  assert {
    condition = (
      output.vms["t-cp-1"].pool == "controlplane" &&
      output.vms["t-cp-1"].labels["autark8s.org/pool"] == "controlplane" &&
      output.vms["t-w-1"].labels["autark8s.org/pool"] == "worker" &&
      output.vms["t-w-1"].labels["tier"] == "back"
    )
    error_message = "A node gets its pool's labels plus autark8s.org/pool with the pool's name."
  }
  assert {
    condition     = output.vms["t-w-1"].taints == [{ key = "dedicated", value = "workers", effect = "NoSchedule" }] && output.vms["t-cp-1"].taints == []
    error_message = "A node gets its pool's taints, and none when the pool has none."
  }
  assert {
    condition     = output.vms["t-cp-1"].max_pods == 150 && output.vms["t-w-1"].max_pods == 200
    error_message = "A pool's max_pods overrides the cluster's."
  }
  assert {
    condition     = output.vms["t-w-1"].user_namespaces && !output.vms["t-cp-1"].user_namespaces
    error_message = "A node gets its pool's user_namespaces, and false when the pool has none."
  }
  assert {
    condition     = output.hosts["h1"].address == "192.0.2.11" && output.hosts["h1"].iso_pool == "images"
    error_message = "A host carries its address, and its first dir pool holds the ISOs."
  }
  assert {
    condition     = output.vms["t-cp-1"].disk_format == "raw" && output.vms["t-w-1"].data_disks["data"].format == "raw" && output.vms["t-cp-1"].iso_pool == "images"
    error_message = "Disks in a logical pool are raw volumes."
  }
}

run "memory_overcommit" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/memory_overcommit"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "exclusive_overclaim" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/exclusive_overclaim"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "exclusive_shared_overlap" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/exclusive_shared_overlap"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "duplicate_ip" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/duplicate_ip"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "unknown_storage_pool" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/unknown_storage_pool"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "unknown_host" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/unknown_host"
    cluster      = "t"
  }

  expect_failures = [output.hosts]
}

run "undeclared_host" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/undeclared_host"
    cluster      = "t"
  }

  expect_failures = [output.hosts]
}

run "no_controlplane" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/no_controlplane"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "bad_disk_name" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/bad_disk_name"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "bad_disk_name_system" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/bad_disk_name_system"
    cluster      = "t"
  }

  expect_failures = [output.vms]
}

run "qcow2_dir_pool" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/qcow2_dir_pool"
    cluster      = "t"
  }

  assert {
    condition     = output.vms["t-cp-1"].disk_format == "qcow2" && output.hosts["h1"].iso_pool == "images"
    error_message = "A disk in a dir pool is qcow2, and the images pool also holds the ISOs."
  }
  assert {
    condition     = output.cluster.network.bridge == "br-local-7" && output.cluster.network.vlan == null && output.cluster.network.out_bridge == "br-out-7" && output.cluster.network.out_gateway == "10.33.7.1"
    error_message = "A cluster in no vSwitch, on one host, uses the bridge br-local-<id>, no VLAN, and the same way-out network."
  }
}

run "duplicate_cluster_id" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/duplicate_cluster_id"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "two_clusters_one_controlplane_host" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/two_clusters_one_controlplane_host"
    cluster      = "t"
  }

  assert {
    condition     = output.vms["t-cp-1"].host == "h1" && output.cluster.first_controlplane_ip == "10.32.7.10"
    error_message = "Two clusters' control planes may share a host: t-cp-1 runs on h1, as does u's."
  }
}

run "vswitch" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/vswitch"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.bridge == "br-vlan4000"
    error_message = "A cluster on a vSwitch uses the bridge br-vlan<vlan>."
  }
  assert {
    condition     = output.cluster.network.out_bridge == "br-out-7" && output.cluster.network.out_gateway == "10.33.7.1" && output.vms["t-w-1"].out_ip == "10.33.7.21"
    error_message = "A cluster on a vSwitch has the same way-out network: every host has it at .1, whatever its position in hosts."
  }
  assert {
    condition     = output.cluster.network.nameservers == ["9.9.9.9", "149.112.112.112"]
    error_message = "A cluster on a vSwitch gets its resolvers the same way."
  }
}

run "dns_project_file_beside_topology" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/dns_beside/topology"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.nameservers == ["1.1.1.1", "1.0.0.1"]
    error_message = "By default the project file is autark8s.yaml beside the topology folder, and its dns.default.cluster sets the resolvers."
  }
}

run "dns_project_file_cluster_default" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/cluster.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.nameservers == ["8.8.8.8", "8.8.4.4"]
    error_message = "dns.default.cluster of the project file sets the resolvers."
  }
}

run "dns_project_file_missing" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/absent.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.nameservers == ["9.9.9.9", "149.112.112.112"]
    error_message = "A project file that does not exist means Quad9's resolvers."
  }
}

run "dns_cluster_file_wins" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/dns_cluster"
    project_file = "tests/fixtures/projects/cluster.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.nameservers == ["4.4.4.4", "4.4.8.8"]
    error_message = "The cluster file's dns wins over the project file's."
  }
}

run "dns_project_file_host_default_only" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/host_only.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.nameservers == ["9.9.9.9", "149.112.112.112"]
    error_message = "dns.default.host does not reach a cluster: its nodes stay on Quad9."
  }
}

run "dns_host_file_leaves_cluster" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/dns_host"
    project_file = "tests/fixtures/projects/absent.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.nameservers == ["9.9.9.9", "149.112.112.112"]
    error_message = "A host file's dns does not reach the cluster's nodes."
  }
}

run "dns_cluster_primary_only" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/dns_partial"
    project_file = "tests/fixtures/projects/absent.yaml"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "dns_cluster_old_keys" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/dns_old_keys"
    project_file = "tests/fixtures/projects/absent.yaml"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "dns_project_file_primary_only" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/cluster_primary_only.yaml"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "trust_roots_two_files" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_two.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.trust_roots == file("tests/fixtures/projects/trust/expected.pem")
    error_message = "trust_roots holds the blocks of every listed file, in the order listed, without the text around them or Windows line ends."
  }
  assert {
    condition     = length(regexall("-----BEGIN CERTIFICATE-----", output.trust_roots)) == 2 && !strcontains(output.trust_roots, "\r") && !strcontains(output.trust_roots, "subject=")
    error_message = "trust_roots holds the two certificates and nothing else."
  }
}

run "trust_roots_none" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/cluster.yaml"
    cluster      = "t"
  }

  assert {
    condition     = output.trust_roots == ""
    error_message = "A project without trust.roots gives no trusted roots."
  }
}

run "trust_roots_missing_file" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_missing.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

run "trust_roots_file_with_key" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_key.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# Trust.roots that is not a list.
run "trust_roots_not_list" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_not_list.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A path with a .. part.
run "trust_roots_outside" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_outside.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A DER certificate, which is not UTF-8 text.
run "trust_roots_der" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_der.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A file with no PEM block.
run "trust_roots_no_block" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_no_block.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A CERTIFICATE block with no END line.
run "trust_roots_not_whole" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_not_whole.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A CERTIFICATE block whose body is not base64.
run "trust_roots_not_base64" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_not_base64.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A key block whose BEGIN line is indented.
run "trust_roots_indented_key" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_indented_key.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

# A folder in place of a file.
run "trust_roots_directory" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    project_file = "tests/fixtures/projects/roots_directory.yaml"
    cluster      = "t"
  }

  expect_failures = [output.trust_roots]
}

run "two_vswitches" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/two_vswitches"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "vswitch_no_vlan" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/vswitch_no_vlan"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "duplicate_vlan" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/duplicate_vlan"
    cluster      = "t"
  }

  expect_failures = [output.cluster]
}

run "ten_hosts" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/ten_hosts"
    cluster      = "t"
  }

  assert {
    condition     = keys(output.hosts) == ["h1", "h2"] && output.cluster.network.out_gateway == "10.33.7.1"
    error_message = "A cluster may list ten hosts: none needs its own address in the node network."
  }
}

run "duplicate_listed_host" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/duplicate_listed_host"
    cluster      = "t"
  }

  expect_failures = [output.hosts]
}

run "multi_host_no_vswitch" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/multi_host_no_vswitch"
    cluster      = "t"
  }

  expect_failures = [output.hosts]
}

# Address blocks (rules A1 to A8): each fixture breaks one rule and must fail
# output.cluster with exactly that rule's message.

run "address_not_ipv4" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_not_ipv4"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.300/32 is not a valid IPv4 block (A1)"])
    error_message = "address_not_ipv4 must report only: t: 198.51.100.300/32 is not a valid IPv4 block (A1)"
  }

  expect_failures = [output.cluster]
}

run "address_unaligned" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_unaligned"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.3/31 is not aligned to its prefix (A2)"])
    error_message = "address_unaligned must report only: t: 198.51.100.3/31 is not aligned to its prefix (A2)"
  }

  expect_failures = [output.cluster]
}

run "address_outside_subnet" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_outside_subnet"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 203.0.113.2/32 is inside none of the vSwitch's IPv4 subnets (A3)"])
    error_message = "address_outside_subnet must report only: t: 203.0.113.2/32 is inside none of the vSwitch's IPv4 subnets (A3)"
  }

  expect_failures = [output.cluster]
}

run "address_network" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_network"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.0/32 holds the network address 198.51.100.0 of subnet 198.51.100.0/29 (A4)"])
    error_message = "address_network must report only: t: 198.51.100.0/32 holds the network address 198.51.100.0 of subnet 198.51.100.0/29 (A4)"
  }

  expect_failures = [output.cluster]
}

run "address_gateway" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_gateway"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.1/32 holds the gateway address 198.51.100.1 of subnet 198.51.100.0/29 (A4)"])
    error_message = "address_gateway must report only: t: 198.51.100.1/32 holds the gateway address 198.51.100.1 of subnet 198.51.100.0/29 (A4)"
  }

  expect_failures = [output.cluster]
}

run "address_broadcast" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_broadcast"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.7/32 holds the broadcast address 198.51.100.7 of subnet 198.51.100.0/29 (A4)"])
    error_message = "address_broadcast must report only: t: 198.51.100.7/32 holds the broadcast address 198.51.100.7 of subnet 198.51.100.0/29 (A4)"
  }

  expect_failures = [output.cluster]
}

run "address_overlap_clusters" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_overlap_clusters"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.2/32 overlaps u: 198.51.100.2/32 (A5)"])
    error_message = "address_overlap_clusters must report only: t: 198.51.100.2/32 overlaps u: 198.51.100.2/32 (A5)"
  }

  expect_failures = [output.cluster]
}

run "address_overlap_inside" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_overlap_inside"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.4/30 overlaps t: 198.51.100.6/31 (A5)"])
    error_message = "address_overlap_inside must report only: t: 198.51.100.4/30 overlaps t: 198.51.100.6/31 (A5)"
  }

  expect_failures = [output.cluster]
}

run "address_too_many" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_too_many"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: its blocks hold 32 addresses, at most 31 (A6)"])
    error_message = "address_too_many must report only: t: its blocks hold 32 addresses, at most 31 (A6)"
  }

  expect_failures = [output.cluster]
}

run "subnet_gateway_outside" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnet_gateway_outside"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["subnet 198.51.100.0/29: the gateway 203.0.113.1 is outside it (A7)"])
    error_message = "subnet_gateway_outside must report only: subnet 198.51.100.0/29: the gateway 203.0.113.1 is outside it (A7)"
  }

  expect_failures = [output.cluster]
}

run "subnet_mask_outside_range" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnet_mask_outside_range"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["subnet 198.51.100.0/31: the mask must be 24 to 30 (A7)", "subnet 198.51.100.0/31: the gateway 198.51.100.1 is the subnet's network or broadcast address (A7)"])
    error_message = "subnet_mask_outside_range must report only: subnet 198.51.100.0/31: the mask must be 24 to 30 (A7), and the gateway 198.51.100.1 is the subnet's network or broadcast address (A7)"
  }

  expect_failures = [output.cluster]
}

run "subnet_mask_30" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnet_mask_30"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist([])
    error_message = "A /30 leaves one address for a cluster beside its gateway."
  }
}

run "subnets_too_many" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnets_too_many"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["the vSwitch has 44 IPv4 subnets, at most 43 (A8)"])
    error_message = "subnets_too_many must report only: the vSwitch has 44 IPv4 subnets, at most 43 (A8)"
  }

  expect_failures = [output.cluster]
}

run "address_beside_ipv6_subnet" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_beside_ipv6_subnet"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist([])
    error_message = "An IPv6 subnet in the file is skipped by the IPv4 rules, not an error."
  }
}

run "valid_blocks" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/vswitch"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist([])
    error_message = "Two aligned blocks inside the subnet, clear of its network, gateway and broadcast, are valid."
  }
  assert {
    condition = (
      length(output.cluster.network.public_routes) == 1 &&
      output.cluster.network.public_routes[0].subnet == "198.51.100.0/29" &&
      output.cluster.network.public_routes[0].gateway == "198.51.100.1" &&
      output.cluster.network.public_routes[0].table == 210 &&
      output.cluster.network.public_routes[0].priority == 2100
    )
    error_message = "A cluster with blocks in one subnet gets one public route: the subnet, its gateway, table 210, priority 2100."
  }
}

run "no_blocks_no_public_routes" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/valid"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.public_routes == [] && output.address_problems == tolist([])
    error_message = "A cluster with no address block has no public routes."
  }
}

run "public_routes_two_subnets" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/public_routes_two"
    cluster      = "t"
  }

  assert {
    condition = (
      length(output.cluster.network.public_routes) == 2 &&
      output.cluster.network.public_routes[0].table == 210 && output.cluster.network.public_routes[0].priority == 2100 &&
      output.cluster.network.public_routes[1].table == 211 && output.cluster.network.public_routes[1].priority == 2101 &&
      output.cluster.network.public_routes[1].subnet == "203.0.113.0/29"
    )
    error_message = "A second subnet with a block gets table 211 and priority 2101."
  }
}

run "public_routes_follow_the_subnet" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/public_routes_second_subnet"
    cluster      = "t"
  }

  assert {
    condition = (
      length(output.cluster.network.public_routes) == 1 &&
      output.cluster.network.public_routes[0].table == 211 &&
      output.cluster.network.public_routes[0].priority == 2101
    )
    error_message = "The table and priority follow the subnet's index in the file, not its place among the cluster's routes."
  }
}

run "subnet_unaligned" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnet_unaligned"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["subnet 198.51.100.4/28: 198.51.100.4 is not the network address for its mask (A7)"])
    error_message = "subnet_unaligned must report only: subnet 198.51.100.4/28: 198.51.100.4 is not the network address for its mask (A7)"
  }

  expect_failures = [output.cluster]
}

run "subnet_mask_23" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnet_mask_23"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["subnet 198.51.100.0/23: the mask must be 24 to 30 (A7)"])
    error_message = "subnet_mask_23 must report only: subnet 198.51.100.0/23: the mask must be 24 to 30 (A7)"
  }

  expect_failures = [output.cluster]
}

run "subnet_gateway_network" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnet_gateway_network"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["subnet 198.51.100.0/29: the gateway 198.51.100.0 is the subnet's network or broadcast address (A7)"])
    error_message = "subnet_gateway_network must report only: subnet 198.51.100.0/29: the gateway 198.51.100.0 is the subnet's network or broadcast address (A7)"
  }

  expect_failures = [output.cluster]
}

run "address_leading_zero" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/address_leading_zero"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist(["t: 198.51.100.02/32 is not a valid IPv4 block (A1)"])
    error_message = "address_leading_zero must report only: t: 198.51.100.02/32 is not a valid IPv4 block (A1)"
  }

  expect_failures = [output.cluster]
}

run "addresses_31_accepted" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/addresses_31"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist([])
    error_message = "Blocks holding 31 addresses in a /24 subnet are valid."
  }
}

run "subnets_43_accepted" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/subnets_43"
    cluster      = "t"
  }

  assert {
    condition     = output.address_problems == tolist([])
    error_message = "A vSwitch with 43 IPv4 subnets is valid."
  }
  assert {
    condition     = output.cluster.network.public_routes[0].table == 252 && output.cluster.network.public_routes[0].priority == 2142
    error_message = "The 43rd subnet gets table 252 and priority 2142."
  }
}

run "blocks_of_another_cluster_give_no_routes" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/blocks_of_other_cluster"
    cluster      = "t"
  }

  assert {
    condition     = output.cluster.network.public_routes == [] && output.address_problems == tolist([])
    error_message = "A cluster with no block of its own gets no public routes, even when another cluster has one in the same subnet."
  }
}

# Hetzner's per-port limit (rule A9): 32 MACs per host port.

run "port_macs_33" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/port_macs_33"
    cluster      = "t"
  }

  assert {
    condition     = output.port_problems == tolist(["h1: its port on the vSwitch carries 33 MACs (the uplink, the bridge and 31 VMs), at most 32 (A9)"])
    error_message = "port_macs_33 must report only: h1: its port on the vSwitch carries 33 MACs (the uplink, the bridge and 31 VMs), at most 32 (A9)"
  }

  expect_failures = [output.cluster]
}

run "port_macs_32_accepted" {
  command = plan

  variables {
    topology_dir = "tests/fixtures/port_macs_32"
    cluster      = "t"
  }

  assert {
    condition     = output.port_problems == tolist([])
    error_message = "A host port with 32 MACs is valid."
  }
}
