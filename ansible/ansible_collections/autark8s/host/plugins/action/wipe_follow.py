# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Action plugin: follows a wipe over ssh from the workstation and prints how far each drive is."""

import time

from ansible.errors import AnsibleActionFail
from ansible.plugins.action import ActionBase
from ansible.utils.display import Display

from ansible_collections.autark8s.host.plugins.action.install_jump import _run
from ansible_collections.autark8s.host.plugins.plugin_utils.wipe_follow import ARGUMENTS, check_arguments, follow


class ActionModule(ActionBase):
    """Reads the task's arguments and hands the follow real ssh, a real clock and the run's output."""

    _VALID_ARGS = frozenset(ARGUMENTS)

    def run(self, tmp=None, task_vars=None):
        super().run(tmp, task_vars)
        try:
            arguments = check_arguments(self._task.args)
        except ValueError as error:
            raise AnsibleActionFail(f"wipe_follow: {error}") from error
        if self._play_context.check_mode:
            return {"skipped": True, "changed": False, "msg": "check mode: there is no wipe to follow"}
        host = (task_vars or {}).get("inventory_hostname", "")

        def show(text):
            Display().display(f"{host}: {text}")

        return {"changed": True, **follow(*arguments, _run, time.monotonic, time.sleep, show)}
