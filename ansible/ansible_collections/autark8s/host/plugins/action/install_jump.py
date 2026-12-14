# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Action plugin: fires the install's jump on the workstation and returns the verdict reached from which system answers."""

import subprocess
import time

from ansible.errors import AnsibleActionFail
from ansible.plugins.action import ActionBase

from ansible_collections.autark8s.host.plugins.module_utils.install_jump import SSH_ENDED, jump

RUN_TIMEOUT = 120


def _run(argv):
    """Runs one ssh command and returns (exit code, stdout, stderr); a command that hangs ends as ssh's 255."""
    try:
        done = subprocess.run(
            argv, capture_output=True, text=True, stdin=subprocess.DEVNULL, timeout=RUN_TIMEOUT, check=False
        )
    except subprocess.TimeoutExpired:
        return SSH_ENDED, "", f"ssh did not finish in {RUN_TIMEOUT} seconds"
    return done.returncode, done.stdout, done.stderr


class ActionModule(ActionBase):
    """Reads the task's arguments and hands the decision real ssh and a real clock."""

    def run(self, tmp=None, task_vars=None):
        super().run(tmp, task_vars)
        args = self._task.args
        try:
            ssh = [str(a) for a in args["ssh"]]
            old_hosts, installer_hosts = str(args["old_known_hosts"]), str(args["installer_known_hosts"])
            wait, tries, poll = int(args["wait"]), int(args["tries"]), float(args.get("poll", 5))
        except (KeyError, TypeError, ValueError) as error:
            raise AnsibleActionFail(
                f"install_jump needs ssh, old_known_hosts, installer_known_hosts, wait and tries: {error!r}"
            )
        if len(ssh) < 2 or tries < 1 or wait < 0 or poll <= 0:
            raise AnsibleActionFail(
                "install_jump needs an ssh command with a host, tries of 1 or more, a wait of 0 or more and a poll above 0"
            )
        if self._play_context.check_mode:
            return {"skipped": True, "changed": False, "msg": "check mode: no jump is fired"}
        return jump(ssh, old_hosts, installer_hosts, wait, tries, poll, _run, time.monotonic, time.sleep)
