# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Plans the example ci and observability clusters from topology/, and a cluster
# with three control planes from tests/fixtures/, with mocked providers. The
# secrets bundle is a placeholder in the bundle's shape: the talos provider is
# mocked, so no value is ever used.

mock_provider "talos" {
  mock_data "talos_image_factory_urls" {
    defaults = {
      urls = {
        iso       = "https://factory.talos.dev/image/376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba/v1.14.7/metal-amd64.iso"
        installer = "factory.talos.dev/metal-installer/376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba:v1.14.7"
      }
    }
  }
}

mock_provider "sops" {}

override_data {
  target = data.sops_file.talos_secrets
  values = {
    raw = <<-EOT
      cluster: { id: placeholder, secret: placeholder }
      secrets: { bootstraptoken: placeholder, secretboxencryptionsecret: placeholder }
      trustdinfo: { token: placeholder }
      certs:
        etcd: { crt: placeholder, key: placeholder }
        k8s: { crt: placeholder, key: placeholder }
        k8saggregator: { crt: placeholder, key: placeholder }
        k8sserviceaccount: { key: placeholder }
        os: { crt: placeholder, key: placeholder }
    EOT
  }
}

variables {
  project_dir = "../../../fixture-projects/forgejo"
  talos_client = {
    ca_certificate     = "placeholder"
    client_certificate = "placeholder"
    client_key         = "placeholder"
  }
  vm_ids = {}
}

run "ci" {
  command = plan

  variables {
    cluster = "ci"
  }

  assert {
    condition     = endswith(data.sops_file.talos_secrets.source_file, "/talos/ci/secrets.sops.yaml")
    error_message = "The secrets come from talos/ci/secrets.sops.yaml, not ${data.sops_file.talos_secrets.source_file}."
  }

  assert {
    condition     = keys(output.hosts) == ["xeon-e3-1275v6", "xeon-w2145"]
    error_message = "ci's VMs use both of its hosts."
  }

  assert {
    condition     = keys(nonsensitive(output.machine_configs)) == ["ci-cp-1", "ci-runners", "ci-services"]
    error_message = "Every ci VM gets a machine config."
  }

  # The record points at the host that runs the control plane, where its API proxy listens.
  assert {
    condition = output.dns_records == [{
      name  = "k8s.ci.infra.example.com"
      type  = "A"
      value = "198.51.100.12"
      ttl   = 300
    }]
    error_message = "ci's only DNS record is the A record k8s.ci.infra.example.com, 198.51.100.12 (xeon-e3-1275v6, which runs ci-cp-1), ttl 300; got ${jsonencode(output.dns_records)}."
  }

  assert {
    condition     = output.dns_records[0].name == yamldecode(file("../../../fixture-projects/forgejo/topology/clusters/ci.yaml")).api_hostname && output.dns_records[0].value == yamldecode(file("../../../fixture-projects/forgejo/topology/hosts/xeon-e3-1275v6.yaml")).address
    error_message = "The record's name and value come from ci's api_hostname and xeon-e3-1275v6's address in topology/."
  }
}

run "observability" {
  command = plan

  variables {
    cluster = "observability"
  }

  assert {
    condition     = endswith(data.sops_file.talos_secrets.source_file, "/talos/observability/secrets.sops.yaml")
    error_message = "The secrets come from talos/observability/secrets.sops.yaml, not ${data.sops_file.talos_secrets.source_file}."
  }

  assert {
    condition     = keys(output.hosts) == ["epyc-7502", "ryzen-8700", "xeon-e3-1275v6", "xeon-w2145"]
    error_message = "observability's VMs use all four of its hosts."
  }

  assert {
    condition     = keys(nonsensitive(output.machine_configs)) == ["observability-cp-1", "observability-worker-1", "observability-worker-2", "observability-worker-3"]
    error_message = "Every observability VM gets a machine config."
  }

  assert {
    condition = output.dns_records == [{
      name  = "k8s.observability.infra.example.com"
      type  = "A"
      value = "198.51.100.10"
      ttl   = 300
    }]
    error_message = "observability's only DNS record is the A record k8s.observability.infra.example.com, 198.51.100.10 (xeon-w2145, which runs observability-cp-1), ttl 300; got ${jsonencode(output.dns_records)}."
  }

  assert {
    condition     = output.dns_records[0].name == yamldecode(file("../../../fixture-projects/forgejo/topology/clusters/observability.yaml")).api_hostname && output.dns_records[0].value == yamldecode(file("../../../fixture-projects/forgejo/topology/hosts/xeon-w2145.yaml")).address
    error_message = "The record's name and value come from observability's api_hostname and xeon-w2145's address in topology/."
  }
}

run "three_controlplanes" {
  command = plan

  variables {
    project_dir = "tests/fixtures/three-controlplanes"
    cluster     = "t"
  }

  assert {
    condition = output.dns_records == [
      { name = "k8s.t.infra.example.com", type = "A", value = "192.0.2.11", ttl = 300 },
      { name = "k8s.t.infra.example.com", type = "A", value = "192.0.2.12", ttl = 300 },
    ]
    error_message = "t has one A record on its API name per host that runs a control plane, h1 and h2 (two control planes, one record), and none for h3, which runs only a worker; got ${jsonencode(output.dns_records)}."
  }
}
