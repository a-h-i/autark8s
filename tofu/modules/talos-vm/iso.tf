# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The config ISO: volume label `metal-iso`, holding config.yaml. A node reads it
# each time it installs, so it always holds the current config.

locals {
  # QEMU holds the volume's file open, so a new config is written into it and it is never replaced.
  config_iso_bytes = 512 * 1024

  # What a libvirt_uri may hold: %, $, + and quotes mean something else to the provider than to ssh.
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
}

resource "libvirt_volume" "config_iso" {
  name     = "${var.vm.name}-config.iso"
  pool     = var.vm.iso_pool
  capacity = local.config_iso_bytes

  # libvirt detects an ISO file's format as `iso`; anything else makes the
  # provider report an inconsistent result after apply.
  target = {
    format = { type = "iso" }
  }

  lifecycle {
    # A volume of an earlier release was made from a file, at that file's size.
    ignore_changes = [create, capacity]
  }
}

# It is destroyed before the VM's volumes, and keeps how to reach their host for their own destroy step.
resource "terraform_data" "config_iso" {
  input            = { vm = var.vm.name, ssh = local.ssh, volumes = local.volume_ids }
  triggers_replace = [sha256(var.machine_config), libvirt_volume.config_iso.id, local.volume_ids]

  provisioner "local-exec" {
    command = "\"$WRITE_ISO\""
    environment = {
      WRITE_ISO       = "${path.module}/write-iso.sh"
      TALOS_CONFIG    = var.machine_config
      BUILD_DIR       = var.build_dir
      VM              = var.vm.name
      POOL            = libvirt_volume.config_iso.pool
      VOLUME          = libvirt_volume.config_iso.name
      MAX_BYTES       = local.config_iso_bytes
      SSH_HOST        = local.ssh.host
      SSH_USER        = local.ssh.user
      SSH_PORT        = local.ssh.port
      SSH_KEY_FILE    = local.ssh.key_file
      SSH_KNOWN_HOSTS = local.ssh.known_hosts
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
}
