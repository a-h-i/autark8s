#!/usr/bin/python
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Documentation of the install_jump action plugin, which does the work on the workstation."""

DOCUMENTATION = r"""
---
module: install_jump
short_description: Fire the install's jump into the installer and tell whether it happened
description:
  - 'Runs on the workstation (C(delegate_to: localhost)) and runs ssh from the given command.'
  - Reads the old system's boot ID, runs the jump the folder holds, then polls and classifies each answer by host key and boot ID.
  - A jump that did not run is fired again; a server that stayed as it was has the folder with the kickstart removed.
  - Fails only on wrong arguments; the outcome is the C(verdict).
version_added: "1.0.0"
options:
  ssh:
    description: The ssh command and its options up to and including the host.
    type: list
    elements: str
    required: true
  old_known_hosts:
    description: Known hosts file that holds the old system's key.
    type: path
    required: true
  installer_known_hosts:
    description: Known hosts file that holds the installer's key.
    type: path
    required: true
  wait:
    description: Seconds to wait for an answer, before the jump and after it.
    type: int
    required: true
  tries:
    description: How many times the jump may be fired.
    type: int
    required: true
  poll:
    description: Seconds between rounds.
    type: float
    default: 5
author:
  - The autark8s authors (@a-h-i)
"""

EXAMPLES = r"""
- name: Jump into the installer
  autark8s.host.install_jump:
    ssh: "{{ install_ssh }}"
    old_known_hosts: "{{ install_old_known_hosts }}"
    installer_known_hosts: "{{ install_installer_known_hosts }}"
    wait: 300
    tries: 3
  delegate_to: localhost
  register: install_jump
"""

RETURN = r"""
verdict:
  description:
    - C(jumped), the installer answers with its key.
    - C(stayed), the server did not jump and the kickstart is removed.
    - C(stayed_uncleaned), the server did not jump and the cleanup did not get through.
    - C(restarted), the old key answers with another boot ID.
    - C(other_key), only a key the run does not hold answered.
    - C(silent), nothing answered.
    - C(jumped_refused), the installer answers with its key but refuses the login.
  type: str
  returned: always
detail:
  description: Kexec's error text, or ssh's last error lines; never a secret.
  type: str
  returned: always
fires:
  description: How many times the jump was fired.
  type: int
  returned: always
"""
