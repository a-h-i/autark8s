#!/usr/bin/python
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Documentation of the install_prepare action plugin, which does the work on the workstation."""

DOCUMENTATION = r"""
---
module: install_prepare
short_description: Prepare the install's jump on the server with one ssh call
description:
  - 'Runs on the workstation (C(delegate_to: localhost)) and runs ssh from the given command.'
  - Renders the kickstart, makes the installer's SSH host key and a cpio archive of the kickstart, with the private key in place of the line C(@INSTALLER_HOST_KEY@), in memory.
  - The archive also holds a hook that removes the installer's rules for a drive labelled C(OEMDRV), so the installer reads no driver disk by that label.
  - Sends the archive on the standard input of one ssh call, which runs the given script on the server in a folder in its memory.
  - Never returns, logs or writes the private key, the kickstart or the archive.
  - Skipped in check mode.
version_added: "1.0.0"
options:
  ssh:
    description: The ssh command and its options up to and including the host.
    type: list
    elements: str
    required: true
  template:
    description:
      - The role's template of the kickstart, rendered on the workstation with the task's variables and C(install_ks_passphrase) set from C(luks_passphrase).
      - It holds the line C(@INSTALLER_HOST_KEY@) once.
    type: str
    default: kickstart.cfg.j2
  script:
    description: The text of the script the server runs in the folder, with the archive there as C(ks.cpio).
    type: str
    required: true
  tree:
    description: The URL of the installer's tree, the script's first argument.
    type: str
    required: true
  checksums:
    description: The sha256 of the installer's kernel (C(vmlinuz)) and initrd (C(initrd)), the script's next two arguments.
    type: dict
    required: true
  cmdline:
    description: The installer's kernel arguments, the script's last argument.
    type: str
    required: true
author:
  - The autark8s authors (@a-h-i)
"""

EXAMPLES = r"""
- name: Prepare the jump
  autark8s.host.install_prepare:
    ssh: "{{ install_ssh }}"
    script: "{{ lookup('ansible.builtin.file', 'prepare-jump.sh') }}"
    tree: "{{ install_tree }}"
    checksums: "{{ install_checksums }}"
    cmdline: "{{ install_installer_cmdline }}"
  delegate_to: localhost
  register: install_prepared
"""

RETURN = r"""
key:
  description: The installer's public host key, as C(ssh-ed25519 <key>).
  type: str
  returned: success
"""
