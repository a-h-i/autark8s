# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Action plugin: fires the install's jump on the workstation and returns the verdict reached from which system answers."""

import io
import subprocess
import time

from ansible.errors import AnsibleActionFail
from ansible.plugins.action import ActionBase
from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import (
    ARGUMENTS,
    SSH_ENDED,
    check_arguments,
    jump,
)
from ansible_collections.autark8s.host.plugins.plugin_utils.ssh import run as run_ssh

RUN_TIMEOUT = 120


def _run(argv):
    """Runs one ssh command and returns (exit code, stdout, stderr); a command that hangs ends as ssh's 255."""
    try:
        done = run_ssh(argv, stdin=subprocess.DEVNULL, timeout=RUN_TIMEOUT)
    except subprocess.TimeoutExpired:
        return SSH_ENDED, "", f"ssh did not finish in {RUN_TIMEOUT} seconds"
    return done.returncode, _text(done.stdout), _text(done.stderr)


def _text(raw):
    with io.TextIOWrapper(io.BytesIO(raw), errors="replace") as stream:
        return stream.read()


class ActionModule(ActionBase):
    """Reads the task's arguments and hands the decision real ssh and a real clock."""

    _VALID_ARGS = frozenset(ARGUMENTS)

    def run(self, tmp=None, task_vars=None):
        super().run(tmp, task_vars)
        try:
            arguments = check_arguments(self._task.args)
        except ValueError as error:
            raise AnsibleActionFail(f"install_jump: {error}") from error
        if self._play_context.check_mode:
            return {"skipped": True, "changed": False, "msg": "check mode: no jump is fired"}
        return jump(*arguments, _run, time.monotonic, time.sleep)
