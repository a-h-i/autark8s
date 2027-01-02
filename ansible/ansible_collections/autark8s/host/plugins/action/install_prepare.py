# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Action plugin: prepares the install's jump on the workstation and sends it to the server in one ssh call."""

import subprocess

from ansible.errors import AnsibleActionFail
from ansible.plugins.action import ActionBase
from ansible.template import trust_as_template
from ansible_collections.autark8s.host.plugins.plugin_utils.install_jump import SSH_ENDED
from ansible_collections.autark8s.host.plugins.plugin_utils.install_prepare import ARGUMENTS, check_arguments, prepare
from ansible_collections.autark8s.host.plugins.plugin_utils.ssh import run as run_ssh

RUN_TIMEOUT = 1800


def _run(argv, stdin):
    """Runs one ssh command with `stdin` on its standard input and returns (exit code, stdout, stderr)."""
    try:
        done = run_ssh(argv, stdin=stdin, timeout=RUN_TIMEOUT)
    except subprocess.TimeoutExpired:
        return SSH_ENDED, "", f"ssh did not finish in {RUN_TIMEOUT} seconds"
    return done.returncode, done.stdout.decode(errors="replace"), done.stderr.decode(errors="replace")


class ActionModule(ActionBase):
    """Reads the task's arguments, renders the kickstart in memory and hands the preparation real ssh."""

    _VALID_ARGS = frozenset(ARGUMENTS)

    def run(self, tmp=None, task_vars=None):
        super().run(tmp, task_vars)
        try:
            arguments = check_arguments(self._task.args)
        except ValueError as error:
            raise AnsibleActionFail("install_prepare") from error
        if self._play_context.check_mode:
            return {"skipped": True, "changed": False, "msg": "check mode: nothing is prepared"}
        ssh, template, script, tree, checksums, cmdline = arguments
        try:
            kickstart = self._render(template, task_vars or {})
            return prepare(ssh, kickstart, script, tree, checksums, cmdline, _run)
        except (ValueError, RuntimeError) as error:
            raise AnsibleActionFail("install_prepare") from error

    def _render(self, name, task_vars):
        """Returns the role's template `name` rendered with the task's variables and install_ks_passphrase from luks_passphrase."""
        source = self._find_needle("templates", name)
        text = trust_as_template(self._loader.get_text_file_contents(source))
        passphrase = self._templar.template(task_vars.get("luks_passphrase", ""))
        variables = {**task_vars, "install_ks_passphrase": passphrase}
        templar = self._templar.copy_with_new_env(
            searchpath=task_vars.get("ansible_search_path", []), available_variables=variables
        )
        return templar.template(text, escape_backslashes=False)
