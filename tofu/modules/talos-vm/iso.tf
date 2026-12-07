# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The config ISO: volume label `metal-iso`, holding config.yaml. Talos reads it
# on first boot only; later config changes go through talos_machine.

# Follows the VM's system disk, whichever of the two resources holds it: its id is known only once it is created.
resource "terraform_data" "system_disk" {
  input = one(concat(libvirt_volume.system[*].id, libvirt_volume.system_controlplane[*].id))
}

resource "terraform_data" "config_iso" {
  triggers_replace = sha256(var.machine_config)

  provisioner "local-exec" {
    command = "${path.module}/build-iso.sh ${var.build_dir}/${var.vm.name}"
    environment = {
      TALOS_CONFIG = var.machine_config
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
