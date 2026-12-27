# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# How the module reads a host file's libvirt_uri: into what ssh is given, or into no
# volume that can be overwritten. tests/scripts/overwrite-volume.bats runs ssh with these parts.

mock_provider "libvirt" {}

variables {
  vm = {
    name         = "t-w-1", role = "worker", ip = "10.99.0.21", mac = "52:54:00:99:00:21", out_mac = "52:54:00:98:00:21"
    vcpu         = 1, memory_mib = 2048, cpu_shares = 1024, preallocate_memory = false
    vcpu_pins    = ["0"], emulator_cpuset = "0"
    storage_pool = "p1", system_disk_gib = 20, data_disks = {}
    disk_format  = "qcow2", iso_pool = "p1"
  }
  talos_iso      = { pool = "p1", name = "talos-t.iso" }
  machine_config = "version: v1alpha1\n"
  build_dir      = "/nonexistent/build"
  bridge         = "br-t"
  network        = "t-out"
  mtu            = 1400
}

run "this_machine" {
  command = plan
  variables {
    libvirt_uri = "qemu:///system"
  }
  assert {
    condition     = local.ssh == { host = "", user = "", port = "", key_file = "", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu:///system was read as ${jsonencode(local.ssh)}."
  }
}

run "host_only" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://h1.example.com/system"
  }
  assert {
    condition     = local.ssh == { host = "h1.example.com", user = "", port = "", key_file = "", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://h1.example.com/system was read as ${jsonencode(local.ssh)}."
  }
}

run "user_and_port" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1:2222/system"
  }
  assert {
    condition     = local.ssh == { host = "192.0.2.1", user = "root", port = "2222", key_file = "", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@192.0.2.1:2222/system was read as ${jsonencode(local.ssh)}."
  }
}

run "ipv6" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@[2001:db8::1]:2222/system"
  }
  assert {
    condition     = local.ssh == { host = "2001:db8::1", user = "root", port = "2222", key_file = "", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@[2001:db8::1]:2222/system was read as ${jsonencode(local.ssh)}."
  }
}

run "ipv6_without_a_port" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://[2001:db8::1]/system"
  }
  assert {
    condition     = local.ssh == { host = "2001:db8::1", user = "", port = "", key_file = "", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://[2001:db8::1]/system was read as ${jsonencode(local.ssh)}."
  }
}

run "keyfile" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/id=1"
  }
  assert {
    condition     = local.ssh == { host = "192.0.2.1", user = "root", port = "", key_file = "/keys/id=1", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/id=1 was read as ${jsonencode(local.ssh)}."
  }
}

run "knownhosts" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?knownhosts=~/.ssh/hosts"
  }
  assert {
    condition     = local.ssh == { host = "192.0.2.1", user = "root", port = "", key_file = "", known_hosts = "~/.ssh/hosts" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@192.0.2.1/system?knownhosts=~/.ssh/hosts was read as ${jsonencode(local.ssh)}."
  }
}

run "keyfile_then_knownhosts" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=~/.ssh/a@b:1&knownhosts=/keys/hosts"
  }
  assert {
    condition     = local.ssh == { host = "192.0.2.1", user = "root", port = "", key_file = "~/.ssh/a@b:1", known_hosts = "/keys/hosts" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@192.0.2.1/system?keyfile=~/.ssh/a@b:1&knownhosts=/keys/hosts was read as ${jsonencode(local.ssh)}."
  }
}

run "knownhosts_then_keyfile" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?knownhosts=/keys/hosts&keyfile=/keys/id"
  }
  assert {
    condition     = local.ssh == { host = "192.0.2.1", user = "root", port = "", key_file = "/keys/id", known_hosts = "/keys/hosts" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@192.0.2.1/system?knownhosts=/keys/hosts&keyfile=/keys/id was read as ${jsonencode(local.ssh)}."
  }
}

run "a_question_mark_in_a_path_starts_no_option" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/id?knownhosts=/keys/hosts"
  }
  assert {
    condition     = local.ssh == { host = "192.0.2.1", user = "root", port = "", key_file = "/keys/id?knownhosts=/keys/hosts", known_hosts = "" } && length(local.overwritten_volumes) == 1
    error_message = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/id?knownhosts=/keys/hosts was read as ${jsonencode(local.ssh)}."
  }
}

run "refuses_a_socket" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?socket=/run/other"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_socket_beside_a_key" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/id&socket=/run/other"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_socket_on_this_machine" {
  command = plan
  variables {
    libvirt_uri = "qemu:///system?socket=/run/other"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_no_host_key_check" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?no_verify=1"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_ignored_host_keys" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?known_hosts_verify=ignore"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_an_option_twice" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/id&keyfile=/keys/other"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_an_empty_keyfile" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile="
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_password" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root:example-password@192.0.2.1/system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_percent_sign" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/%68"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_dollar_sign" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=$HOME/id"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_plus_sign" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/a+b"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_space" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=/keys/a b"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_quote" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?knownhosts=/keys/a'b"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_another_users_home" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system?keyfile=~other/id"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_no_host" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh:///system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_user_and_no_host" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@/system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_host_that_is_an_option" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://-oProxyCommand=x/system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_user_that_is_an_option" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://-l@192.0.2.1/system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_host_without_ssh" {
  command = plan
  variables {
    libvirt_uri = "qemu://192.0.2.1/system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_another_transport" {
  command = plan
  variables {
    libvirt_uri = "qemu+tcp://192.0.2.1/system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_session" {
  command = plan
  variables {
    libvirt_uri = "qemu:///session"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}

run "refuses_a_second_line" {
  command = plan
  variables {
    libvirt_uri = "qemu+ssh://root@192.0.2.1/system\nqemu:///system"
  }
  assert {
    condition     = length(local.overwritten_volumes) == 0
    error_message = "${var.libvirt_uri} must not be followed with ssh."
  }
}
