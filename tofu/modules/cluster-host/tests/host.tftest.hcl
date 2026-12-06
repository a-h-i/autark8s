# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Plans one cluster's resources on one host, from the example topology in topology/, with a
# mocked libvirt provider. A cluster's runs follow its topology run: the next
# topology run replaces the helper's outputs.

mock_provider "libvirt" {
  mock_resource "libvirt_domain" {
    defaults = {
      uuid = "6f1c0a8e-0000-4000-8000-000000000001"
    }
  }
}

variables {
  factory_iso_url = "https://factory.talos.dev/image/376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba/v1.14.7/metal-amd64.iso"
  build_dir       = "/nonexistent/build"
}

run "ci_topology" {
  module {
    source = "./tests/topology"
  }

  variables {
    cluster = "ci"
  }
}

run "ci_xeon_e3_1275v6" {
  command = plan

  variables {
    cluster         = run.ci_topology.cluster
    host            = run.ci_topology.hosts["xeon-e3-1275v6"]
    vms             = run.ci_topology.vms
    machine_configs = { for name in keys(run.ci_topology.vms) : name => "version: v1alpha1\n" }
  }

  assert {
    condition     = libvirt_volume.talos_iso.name == "talos-ci.iso" && libvirt_volume.talos_iso.pool == "images"
    error_message = "The factory ISO is talos-ci.iso, in xeon-e3-1275v6's images pool."
  }

  assert {
    condition     = keys(module.vm) == ["ci-cp-1", "ci-services"]
    error_message = "Only the ci VMs placed on xeon-e3-1275v6 are built there."
  }

  assert {
    condition = alltrue([
      for m in module.vm : m.interfaces[0] == { bridge = "br-vlan4000", network = null }
    ])
    error_message = "Every ci VM's node NIC is a bridge interface on br-vlan4000."
  }

  assert {
    condition     = alltrue([for m in module.vm : m.interfaces[1] == { bridge = null, network = "ci-out" }])
    error_message = "Every ci VM's second NIC is on the libvirt network ci-out."
  }

  assert {
    condition = (
      libvirt_network.out.name == "ci-out" &&
      libvirt_network.out.forward.mode == "open" &&
      libvirt_network.out.dns.enable == "no" &&
      length(libvirt_network.out.ips) == 1 && libvirt_network.out.ips[0].address == "10.33.2.1" && libvirt_network.out.ips[0].prefix == 24 &&
      libvirt_network.out.ips[0].dhcp == null &&
      libvirt_network.out.bridge.name == "br-out-2" &&
      libvirt_network.out.bridge.stp == "off" &&
      libvirt_network.out.mtu.size == 1400 &&
      libvirt_network.out.autostart == true
    )
    error_message = "ci's way-out network is open, without DNS or DHCP, with the host at 10.33.2.1/24 on br-out-2, MTU 1400, autostarted."
  }

  assert {
    condition = output.vm_ids == {
      "ci-cp-1"     = "6f1c0a8e-0000-4000-8000-000000000001"
      "ci-services" = "6f1c0a8e-0000-4000-8000-000000000001"
    }
    error_message = "vm_ids holds the domain UUID of each ci VM."
  }
}

run "observability_topology" {
  module {
    source = "./tests/topology"
  }

  variables {
    cluster = "observability"
  }
}

run "observability_xeon_w2145" {
  command = plan

  variables {
    cluster         = run.observability_topology.cluster
    host            = run.observability_topology.hosts["xeon-w2145"]
    vms             = run.observability_topology.vms
    machine_configs = { for name in keys(run.observability_topology.vms) : name => "version: v1alpha1\n" }
  }

  assert {
    condition     = libvirt_volume.talos_iso.name == "talos-observability.iso"
    error_message = "The factory ISO is talos-observability.iso."
  }

  assert {
    condition     = keys(module.vm) == ["observability-cp-1"]
    error_message = "Only the observability VMs placed on xeon-w2145 are built there."
  }

  assert {
    condition = alltrue([
      for m in module.vm : m.interfaces[0].bridge == "br-vlan4000" && m.interfaces[1].network == "observability-out"
    ])
    error_message = "Every observability VM's node NIC is on br-vlan4000, and its second NIC on the network observability-out."
  }

  assert {
    condition     = libvirt_network.out.name == "observability-out" && length(libvirt_network.out.ips) == 1 && libvirt_network.out.ips[0].address == "10.33.1.1" && libvirt_network.out.ips[0].prefix == 24 && libvirt_network.out.bridge.name == "br-out-1"
    error_message = "Each host of observability has the way-out network observability-out, with itself at 10.33.1.1 on br-out-1."
  }

  assert {
    condition     = output.vm_ids == { "observability-cp-1" = "6f1c0a8e-0000-4000-8000-000000000001" }
    error_message = "vm_ids holds the domain UUID of each VM on the host."
  }
}

run "observability_epyc_7502" {
  command = plan

  variables {
    cluster         = run.observability_topology.cluster
    host            = run.observability_topology.hosts["epyc-7502"]
    vms             = run.observability_topology.vms
    machine_configs = { for name in keys(run.observability_topology.vms) : name => "version: v1alpha1\n" }
  }

  assert {
    condition     = keys(module.vm) == ["observability-worker-2"]
    error_message = "Only observability-worker-2 is built on epyc-7502."
  }

  assert {
    condition     = module.vm["observability-worker-2"].interfaces[0].bridge == "br-vlan4000" && length(libvirt_network.out.ips) == 1 && libvirt_network.out.ips[0].address == "10.33.1.1" && libvirt_network.out.ips[0].prefix == 24
    error_message = "The VM on the other host has the same node bridge name and the same way-out address, 10.33.1.1."
  }
}

run "observability_xeon_e3_1275v6" {
  command = plan

  variables {
    cluster         = run.observability_topology.cluster
    host            = run.observability_topology.hosts["xeon-e3-1275v6"]
    vms             = run.observability_topology.vms
    machine_configs = { for name in keys(run.observability_topology.vms) : name => "version: v1alpha1\n" }
  }

  assert {
    condition     = keys(module.vm) == ["observability-worker-3"]
    error_message = "Only observability-worker-3 is built on xeon-e3-1275v6."
  }
}
