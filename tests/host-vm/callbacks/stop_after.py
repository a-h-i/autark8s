# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
"""Ends ansible-playbook, as a kill does, once a task whose name starts with the text in the file stop-after beside ansible.cfg changed something, and removes that file."""

import os
import sys
from pathlib import Path

from ansible.plugins.callback import CallbackBase


class CallbackModule(CallbackBase):
    CALLBACK_VERSION = 2.0
    CALLBACK_TYPE = "aggregate"
    CALLBACK_NAME = "stop_after"

    def __init__(self):
        super().__init__()
        self.file = Path(os.environ["ANSIBLE_CONFIG"]).with_name("stop-after")
        self.stop_after = self.file.read_text().strip()

    def v2_runner_on_ok(self, result):
        if result.is_changed() and result.task.get_name().split(" : ")[-1].startswith(self.stop_after):
            self.file.unlink()
            sys.stdout.flush()
            os._exit(99)
