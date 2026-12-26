# Usage: see spike.sh render.
# Spike, not to ship: small's machine configs as the platform's modules render them, and the module's bare patches with docker's addresses.
variable "secrets" {
  type      = string
  sensitive = true
}

locals {
  repo    = "${path.module}/../../.."
  project = "${local.repo}/fixture-projects/small"
  patches = "${local.repo}/tofu/modules/talos-config/patches"
  # `talosctl cluster create docker` hands out .2 to the control plane and .3 to the worker.
  docker_ip = { controlplane = "10.32.1.2", worker = "10.32.1.3" }
}

module "topology" {
  source       = "../../../tofu/modules/topology"
  topology_dir = "${local.project}/topology"
  cluster      = "small"
}

module "talos_config" {
  source            = "../../../tofu/modules/talos-config"
  cluster           = module.topology.cluster
  vms               = module.topology.vms
  secrets_bundle    = var.secrets
  installer_image   = "factory.talos.dev/metal-installer/0000000000000000000000000000000000000000000000000000000000000000:v1.15.0"
  extra_patches_dir = "${local.project}/talos/small/patches"
  oidc              = yamldecode(file("${local.project}/talos/oidc.yaml"))
}

output "machine_configs" {
  value     = module.talos_config.machine_configs
  sensitive = true
}

# As the talos-config module's configs.tf fills them in.
output "patches" {
  value = {
    for name, vm in module.topology.vms : vm.role => {
      common = templatefile("${local.patches}/common.yaml.tftpl", {
        vm               = merge(vm, { ip = local.docker_ip[vm.role] })
        network          = module.topology.cluster.network
        installer_image  = "factory.talos.dev/metal-installer/0000000000000000000000000000000000000000000000000000000000000000:v1.15.0"
        address          = "${local.docker_ip[vm.role]}/24"
        out_address      = "${vm.out_ip}/24"
        api_host         = module.topology.cluster.api_host
        controlplane_ips = [local.docker_ip.controlplane]
        pod_cidr         = module.topology.cluster.pod_cidr
        trust_roots      = ""
      })
      role = templatefile("${local.patches}/${vm.role}.yaml.tftpl", {
        network   = module.topology.cluster.network
        cert_sans = [module.topology.cluster.api_host]
        oidc = merge({ required_claims = {} }, yamldecode(file("${local.project}/talos/oidc.yaml")))
        pod_cidr = module.topology.cluster.pod_cidr
      })
    }
  }
}
