# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Notification callback plugin that writes one structured JSON dry-run report per host."""

from __future__ import annotations

DOCUMENTATION = r"""
name: report
type: notification
short_description: Write a structured dry-run report per host
description:
  - Collects structured role reports and classifies changed tasks into one JSON file per host.
  - Produces no screen output so human playbook runs stay unchanged.
author:
  - The autark8s authors (@a-h-i)
options:
  report_dir:
    description:
      - Directory on the controller where one <host>.json report is written per host.
      - The caller must give a fresh, empty directory for each run; if writing fails, any older file for that host is removed.
    type: str
    default: ""
    env:
      - name: AUTARK8S_HOST_REPORT_DIR
    vars:
      - name: host_report_dir
  required_parts:
    description: Comma-separated role report parts required for a complete host report.
    type: str
    default: storage,network
    env:
      - name: AUTARK8S_HOST_REPORT_REQUIRED_PARTS
"""

from ansible.plugins.callback import CallbackBase  # noqa: E402
from ansible_collections.autark8s.host.plugins.plugin_utils.host_report import (  # noqa: E402
    HostReportBuilder,
    remove_report,
    write_report,
)


def _role_name(task):
    role = getattr(task, "_role", None)
    return role.get_name() if role is not None else ""


def _host_name(result):
    try:
        host = getattr(result, "host", None)
        return host.get_name() if host is not None else ""
    except Exception:
        return ""


class CallbackModule(CallbackBase):
    """Thin Ansible callback adapter around HostReportBuilder."""

    CALLBACK_VERSION = 2.0
    CALLBACK_TYPE = "notification"
    CALLBACK_NAME = "autark8s.host.report"
    CALLBACK_NEEDS_ENABLED = True

    def __init__(self):
        super().__init__()
        self._report_dir = ""
        self._builder = None

    def set_options(self, task_keys=None, var_options=None, direct=None):
        super().set_options(task_keys=task_keys, var_options=var_options, direct=direct)
        self._report_dir = (self.get_option("report_dir") or "").strip()
        raw_parts = self.get_option("required_parts") or ""
        parts = tuple(p.strip() for p in raw_parts.split(",") if p.strip())
        self._builder = HostReportBuilder(required_parts=parts)

    def _active(self):
        return bool(self._report_dir and self._builder is not None)

    def _safe_run(self, hook, result, fn):
        if not self._active():
            return
        host = _host_name(result)
        try:
            fn(host)
        except Exception as exc:
            self._builder.record_error(host, f"callback error in {hook}: {type(exc).__name__}")

    def v2_runner_item_on_ok(self, result):
        self._safe_run(
            "v2_runner_item_on_ok",
            result,
            lambda host: self._builder.on_item_ok(
                host=host,
                task_id=getattr(result.task, "_uuid", id(result.task)),
                module=result.task.action,
                task_name=result.task.get_name(),
                role=_role_name(result.task),
                task_args=result.task.args,
                task_no_log=bool(result.task.no_log),
                changed=result.is_changed(),
                result=result.result,
            ),
        )

    def v2_runner_on_ok(self, result):
        self._safe_run(
            "v2_runner_on_ok",
            result,
            lambda host: self._builder.on_ok(
                host=host,
                task_id=getattr(result.task, "_uuid", id(result.task)),
                module=result.task.action,
                task_name=result.task.get_name(),
                role=_role_name(result.task),
                task_args=result.task.args,
                task_vars=result.task.vars,
                task_no_log=bool(result.task.no_log),
                changed=result.is_changed(),
                result=result.result,
            ),
        )

    def v2_runner_item_on_skipped(self, result):
        self._safe_run(
            "v2_runner_item_on_skipped",
            result,
            lambda host: self._builder.on_item_skipped(
                host=host,
                task_name=result.task.get_name(),
                role=_role_name(result.task),
                task_no_log=bool(result.task.no_log),
                result=result.result,
            ),
        )

    def v2_runner_on_skipped(self, result):
        self._safe_run(
            "v2_runner_on_skipped",
            result,
            lambda host: self._builder.on_skipped(
                host=host,
                task_name=result.task.get_name(),
                role=_role_name(result.task),
                task_no_log=bool(result.task.no_log),
                result=result.result,
            ),
        )

    def v2_runner_on_failed(self, result, ignore_errors=False):
        self._safe_run(
            "v2_runner_on_failed",
            result,
            lambda host: self._builder.on_failed(
                host=host,
                task_name=result.task.get_name(),
                role=_role_name(result.task),
                task_no_log=bool(result.task.no_log),
                result=result.result,
                ignore_errors=ignore_errors,
            ),
        )

    def v2_runner_on_unreachable(self, result):
        self._safe_run(
            "v2_runner_on_unreachable",
            result,
            lambda host: self._builder.on_unreachable(host=host),
        )

    def v2_playbook_on_stats(self, stats):
        if not self._active():
            return
        hosts = sorted(set(getattr(stats, "processed", {}).keys()) | set(self._builder.hosts))
        for host in hosts:
            try:
                report = self._builder.build(
                    host=host,
                    stats_changed=int(stats.changed.get(host, 0)),
                    stats_failures=int(stats.failures.get(host, 0)),
                    stats_dark=int(stats.dark.get(host, 0)),
                )
                write_report(self._report_dir, host, report)
            except Exception as exc:
                remove_report(self._report_dir, host)
                self._display.warning(f"autark8s.host.report: failed to write report for {host}: {type(exc).__name__}")
