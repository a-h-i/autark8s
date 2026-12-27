# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The config ISO: volume label `metal-iso`, holding config.yaml. Talos reads it
# on first boot only; later config changes go through talos_machine.

locals {
  # The libvirt_uri that ssh can follow: %, $, + and quotes mean something else to the provider than to ssh.
  uri_user = "[A-Za-z0-9_][A-Za-z0-9._-]*"
  uri_host = "[A-Za-z0-9][A-Za-z0-9._-]*|\\[[0-9A-Fa-f:.]+\\]"
  uri_path = "(?:~/|[^~\\s%$+&#;\"'\\\\])[^\\s%$+&#;\"'\\\\]*"
  uri_options = join("|", [
    "keyfile=${local.uri_path}(?:&knownhosts=${local.uri_path})?",
    "knownhosts=${local.uri_path}(?:&keyfile=${local.uri_path})?",
  ])
  uri_forms = "^(?:qemu:///system|qemu\\+ssh://(?:${local.uri_user}@)?(?:${local.uri_host})(?::[0-9]{1,5})?/system(?:\\?(?:${local.uri_options}))?)$"

  # How to reach the host with ssh; an empty host is this machine.
  ssh = {
    host        = trim(try(regex("^qemu\\+ssh://(?:[^@/]+@)?(${local.uri_host})", var.libvirt_uri)[0], ""), "[]")
    user        = try(regex("^qemu\\+ssh://([^@/]+)@", var.libvirt_uri)[0], "")
    port        = try(regex("^qemu\\+ssh://[^/]+:([0-9]+)/", var.libvirt_uri)[0], "")
    key_file    = try(regex("^[^?]*\\?(?:[^&]*&)?keyfile=([^&]+)", var.libvirt_uri)[0], "")
    known_hosts = try(regex("^[^?]*\\?(?:[^&]*&)?knownhosts=([^&]+)", var.libvirt_uri)[0], "")
  }

  # The disk that a destroy step overwrites, by the sha256 of its key; none when ssh can't follow the libvirt_uri, so its deletion fails.
  overwritten_volumes = can(regex(local.uri_forms, var.libvirt_uri)) ? [for v in libvirt_volume.system : sha256(v.key)] : []
}

# Follows the VM's system disk, whichever of the two resources holds it: its id is known only once it is created.
resource "terraform_data" "system_disk" {
  input = one(concat(libvirt_volume.system[*].id, libvirt_volume.system_controlplane[*].id))
}

# It is destroyed before the VM's system disk, and keeps how to reach the disk's host for the disk's own destroy step.
resource "terraform_data" "config_iso" {
  input            = { vm = var.vm.name, ssh = local.ssh, volumes = local.overwritten_volumes }
  triggers_replace = sha256(var.machine_config)

  provisioner "local-exec" {
    command = "${path.module}/build-iso.sh ${var.build_dir}/${var.vm.name}"
    environment = {
      TALOS_CONFIG = var.machine_config
    }
  }

  provisioner "local-exec" {
    when    = destroy
    command = "\"$OVERWRITE_VOLUME\" keep-host"
    environment = {
      OVERWRITE_VOLUME = "${path.module}/overwrite-volume.sh"
      HOSTS_DIR        = "${path.root}/.terraform/volume-hosts"
      # The state of an earlier release has no input.
      VM              = try(self.input.vm, "")
      VOLUMES         = try(join(" ", self.input.volumes), "")
      SSH_HOST        = try(self.input.ssh.host, "")
      SSH_USER        = try(self.input.ssh.user, "")
      SSH_PORT        = try(self.input.ssh.port, "")
      SSH_KEY_FILE    = try(self.input.ssh.key_file, "")
      SSH_KNOWN_HOSTS = try(self.input.ssh.known_hosts, "")
    }
  }

  lifecycle {
    # First boot only: a config change must not rebuild the ISO.
    ignore_changes = [triggers_replace]
    # A VM whose system disk is created again boots for the first time again, and needs its ISO's file.
    replace_triggered_by = [terraform_data.system_disk]
  }
}

resource "libvirt_volume" "config_iso" {
  name = "${var.vm.name}-config.iso"
  pool = var.vm.iso_pool

  # libvirt detects an ISO file's format as `iso`; anything else makes the
  # provider report an inconsistent result after apply.
  target = {
    format = { type = "iso" }
  }

  # Uploaded once. The build folder is on tmpfs, so a wiped folder must cause no diff.
  create = {
    content = { url = "${var.build_dir}/${var.vm.name}/config.iso" }
  }

  lifecycle {
    ignore_changes = [create]
  }

  depends_on = [terraform_data.config_iso]
}
