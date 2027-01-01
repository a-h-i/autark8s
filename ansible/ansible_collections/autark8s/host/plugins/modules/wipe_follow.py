#!/usr/bin/python
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Documentation of the wipe_follow action plugin, which does the work on the workstation."""

DOCUMENTATION = r"""
---
module: wipe_follow
short_description: Follow the wipe of a server's drives and tell how it ended
description:
  - 'Runs on the workstation (C(delegate_to: localhost)) and runs ssh from the given command.'
  - Reads the status the wipe writes in the installer, and prints each drive's state when one changes and every ten minutes.
  - Fails only on wrong arguments; a drive that was not erased, or not reported, is in C(problems).
version_added: "1.0.0"
options:
  ssh:
    description: The ssh command and its options up to and including the host.
    type: list
    elements: str
    required: true
  drives:
    description: The by-id name of every drive the host file names.
    type: list
    elements: str
    required: true
  disks:
    description:
      - Every disk the server showed before the wipe, as C(wipe_guard) returns it in C(disks); one the installer lacks is a problem.
      - A disk is the same one when it shares a by-id name; one that had none, when it has the same size in bytes.
    type: list
    elements: dict
    required: true
  wait:
    description: Seconds without any change after which the wipe is given up on.
    type: float
    required: true
  poll:
    description: Seconds between two reads.
    type: float
    required: true
author:
  - The autark8s authors (@a-h-i)
"""

EXAMPLES = r"""
- name: Follow the wipe
  autark8s.host.wipe_follow:
    ssh: "{{ install_ssh }}"
    drives: "{{ hardware_drives }}"
    disks: "{{ verdict.disks }}"
    wait: 1800
    poll: 5
  delegate_to: localhost
  register: wipe_end
"""

RETURN = r"""
erased:
  description: The disks that were overwritten from start to end.
  type: list
  elements: str
  returned: always
problems:
  description: What keeps the wipe from being complete, one text each; empty when every disk of the server was erased.
  type: list
  elements: str
  returned: always
unseen:
  description: The disks the server showed before the wipe and the installer doesn't; each is in C(problems) too.
  type: list
  elements: str
  returned: always
absent:
  description: The drives the host file names that neither the server nor the installer showed; not a problem.
  type: list
  elements: str
  returned: always
"""
