# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The acceptance tests of the Talos API's side of scenarios 8 and 10 of
# design/plans/etcd-snapshots/iterations/3-schedule-scenarios.md: from a cluster's topology file, through the topology
# module's outputs as the cluster module passes them on, to the machine configs.
# Whoever builds the iteration does not change this file.

variables {
  installer_image   = "factory.talos.dev/metal-installer/0000000000000000000000000000000000000000000000000000000000000000:v1.15.0"
  extra_patches_dir = "tests/fixtures/etcd-backups/patches"
  topology_dir      = "tests/fixtures/etcd-backups/topology"
}

run "setup" {
  module {
    source = "./tests/setup"
  }
}

run "topology_with_a_schedule" {
  module {
    source = "../topology"
  }

  variables {
    cluster = "on"
  }
}

run "with_a_schedule_only_the_job_may_take_a_snapshot" {
  command = plan

  variables {
    cluster        = run.topology_with_a_schedule.cluster
    vms            = run.topology_with_a_schedule.vms
    secrets_bundle = run.setup.bundle
  }

  assert {
    condition = jsonencode({
      for name, c in nonsensitive(output.machine_configs) : name => [
        for d in [for d in split("\n---\n", c) : yamldecode(d)] :
        [d.allowedRoles, d.allowedKubernetesNamespaces] if try(d.kind, "") == "KubeTalosAPIAccessConfig"
      ]
      }) == jsonencode({
      "on-cp-1" = [[["os:etcd:backup"], ["etcd-backup"]]]
      "on-cp-2" = [[["os:etcd:backup"], ["etcd-backup"]]]
      "on-w-1"  = []
    })
    error_message = "With etcd.backups, each control plane, and no worker, has one KubeTalosAPIAccessConfig, with the role os:etcd:backup alone and the namespace etcd-backup alone."
  }

  # Talos refuses a config with the document and the deprecated fields.
  assert {
    condition = !anytrue([
      for c in values(nonsensitive(output.machine_configs)) : strcontains(c, "kubernetesTalosAPIAccess")
    ])
    error_message = "No node opens the Talos API with machine.features.kubernetesTalosAPIAccess too."
  }
}

# After the runs above: two runs of one module share a state, and only the later one's outputs are there.
run "topology_without_a_schedule" {
  module {
    source = "../topology"
  }

  variables {
    cluster = "off"
  }
}

run "without_a_schedule_nothing_in_the_cluster_reaches_the_talos_api" {
  command = plan

  variables {
    cluster        = run.topology_without_a_schedule.cluster
    vms            = run.topology_without_a_schedule.vms
    secrets_bundle = run.setup.bundle
  }

  assert {
    condition = jsonencode({
      for name, c in nonsensitive(output.machine_configs) : name => strcontains(c, "TalosAPIAccess")
    }) == jsonencode({ "off-cp-1" = false, "off-cp-2" = false, "off-w-1" = false })
    error_message = "Without etcd.backups, no node's machine config opens the Talos API to Kubernetes."
  }
}
