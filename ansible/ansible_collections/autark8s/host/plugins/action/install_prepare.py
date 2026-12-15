# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Action plugin: prepares the install's jump on the workstation and sends it to the server in one ssh call."""

import subprocess

from ansible.errors import AnsibleActionFail
from ansible.plugins.action import ActionBase

from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import SSH_ENDED
from ansible_collections.autark8s.host.plugins.plugin_utils.install_prepare import ARGUMENTS, check_arguments, prepare

RUN_TIMEOUT = 600


def _run(argv, stdin):
    """Runs one ssh command with `stdin` on its standard input and returns (exit code, stdout, stderr)."""
    try:
        done = subprocess.run(
            argv, input=stdin, capture_output=True, errors="replace", timeout=RUN_TIMEOUT, check=False
        )
    except subprocess.TimeoutExpired:
        return SSH_ENDED, "", f"ssh did not finish in {RUN_TIMEOUT} seconds"
    return done.returncode, done.stdout.decode(errors="replace"), done.stderr.decode(errors="replace")


class ActionModule(ActionBase):
    """Reads the task's arguments and hands the preparation real ssh."""

    _VALID_ARGS = frozenset(ARGUMENTS)

    def run(self, tmp=None, task_vars=None):
        super().run(tmp, task_vars)
        try:
            arguments = check_arguments(self._task.args)
        except ValueError as error:
            raise AnsibleActionFail(f"install_prepare: {error}") from error
        if self._play_context.check_mode:
            return {"skipped": True, "changed": False, "msg": "check mode: nothing is prepared"}
        try:
            return prepare(*arguments, _run)
        except (ValueError, RuntimeError) as error:
            raise AnsibleActionFail(f"install_prepare: {error}") from error
