# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The topology files in topology/ parse and pass every rule.

run "ci" {
  command = plan

  variables {
    topology_dir = "../../../fixture-projects/forgejo/topology"
    cluster      = "ci"
  }

  assert {
    condition     = output.cluster.api_endpoint == "https://k8s.ci.infra.example.com:6443"
    error_message = "The ci API endpoint is its api_hostname."
  }

  assert {
    condition     = keys(output.hosts) == ["xeon-e3-1275v6", "xeon-w2145"]
    error_message = "The ci VMs are on its two hosts."
  }

  assert {
    condition     = output.cluster.network.bridge == "br-vlan4000" && output.cluster.network.vlan == 4000
    error_message = "ci is on the vSwitch with VLAN 4000, so its bridge is br-vlan4000."
  }

  assert {
    condition     = output.cluster.network.out_bridge == "br-out-2" && output.cluster.network.out_gateway == "10.33.2.1"
    error_message = "ci's way-out network is on br-out-2, with the host at 10.33.2.1."
  }

  assert {
    condition     = output.vms["ci-cp-1"].vcpu_pins == ["0", "4"]
    error_message = "ci-cp-1 is pinned to xeon-e3-1275v6's first two exclusive cores."
  }

  assert {
    condition     = output.vms["ci-runners"].labels["autark8s.org/pool"] == "runners" && output.vms["ci-runners"].labels["topology.kubernetes.io/zone"] == "xeon-w2145"
    error_message = "ci-runners carries its pool and its host as labels."
  }
}

run "observability" {
  command = plan

  variables {
    topology_dir = "../../../fixture-projects/forgejo/topology"
    cluster      = "observability"
  }

  assert {
    condition     = output.cluster.api_endpoint == "https://k8s.observability.infra.example.com:6443"
    error_message = "The observability API endpoint is its api_hostname."
  }

  assert {
    condition     = keys(output.hosts) == ["epyc-7502", "ryzen-8700", "xeon-e3-1275v6", "xeon-w2145"]
    error_message = "The observability VMs use all four hosts."
  }

  assert {
    condition     = output.cluster.network.bridge == "br-vlan4000" && output.cluster.network.vlan == 4000
    error_message = "observability is on the vSwitch with VLAN 4000, so its bridge is br-vlan4000."
  }

  assert {
    condition     = output.cluster.network.out_name == "observability-out" && output.cluster.network.out_gateway == "10.33.1.1"
    error_message = "observability's way-out network is observability-out on br-out-1, with every host at 10.33.1.1."
  }

  assert {
    condition     = output.cluster.first_controlplane_ip == "10.32.1.10"
    error_message = "observability-cp-1 is at 10.32.1.10."
  }
}

run "production" {
  command = plan

  variables {
    topology_dir = "../../../fixture-projects/forgejo/topology"
    cluster      = "production"
  }

  assert {
    condition = { for name, vm in output.vms : name => vm.ip } == {
      production-cp-1     = "10.32.3.10"
      production-cp-2     = "10.32.3.11"
      production-cp-3     = "10.32.3.12"
      production-worker-1 = "10.32.3.21"
      production-worker-2 = "10.32.3.22"
      production-worker-3 = "10.32.3.23"
    }
    error_message = "Every VM of production, control plane or worker, is at 10.32.<id>.<ip_last_octet>."
  }
}

run "observability_public_routes" {
  command = plan

  variables {
    topology_dir = "../../../fixture-projects/forgejo/topology"
    cluster      = "observability"
  }

  assert {
    condition = (
      length(output.cluster.network.public_routes) == 1 &&
      output.cluster.network.public_routes[0].subnet == "192.0.2.0/29" &&
      output.cluster.network.public_routes[0].gateway == "192.0.2.1"
    )
    error_message = "observability's public route is the subnet 192.0.2.0/29 via 192.0.2.1."
  }
}
