# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

"""Collects role report parts and classifies changed Ansible tasks into one JSON report per host."""

import json
import os
import tempfile
from collections.abc import Mapping, Sequence

FORMAT_VERSION = 1

# The single task-vars key the callback reads from roles.
MARKER_VAR = "autark8s_host_report"
REQUIRED_PARTS = ("storage", "network")
REPORT_LIST_KEYS = ("changes", "incomplete", "warnings", "errors")

# The only task.args keys read per module when classifying a changed task.
# Everything else (content, line, block, key, stdin, diff, stdout, stderr, msg, loop items,
# and task names on classified or no_log tasks) is never read.
ALLOWED_MODULE_ARGS = {
    "ansible.builtin.copy": frozenset({"dest"}),
    "ansible.builtin.template": frozenset({"dest"}),
    "ansible.builtin.file": frozenset({"path", "dest", "name", "state"}),
    "ansible.builtin.lineinfile": frozenset({"path", "dest", "destfile", "name", "state"}),
    "ansible.builtin.blockinfile": frozenset({"path", "dest", "destfile", "name", "state"}),
    "ansible.builtin.dnf": frozenset({"name", "state"}),
    "ansible.builtin.yum_repository": frozenset({"name", "state"}),
    "ansible.builtin.systemd_service": frozenset({"name", "state", "enabled", "daemon_reload"}),
    "ansible.posix.sysctl": frozenset({"name", "value", "state"}),
    "ansible.posix.authorized_key": frozenset({"user", "state"}),
    "ansible.posix.selinux": frozenset({"state", "policy"}),
    "community.general.seport": frozenset({"ports", "proto", "setype", "state"}),
    "community.libvirt.virt_pool": frozenset({"name", "command", "state", "autostart"}),
}

_SERVICE_STATE_ACTIONS = {
    "started": "start",
    "stopped": "stop",
    "restarted": "restart",
    "reloaded": "reload",
}


def report_field(name, was=None, is_=None):
    """Returns one field entry for a report change."""
    out = {"name": str(name)}
    if was is not None:
        out["was"] = str(was)
    if is_ is not None:
        out["is"] = str(is_)
    return out


def report_change(action, kind, name, fields=None, loses=False):
    """Returns one normalized change entry for the host report."""
    out = {"action": str(action), "kind": str(kind), "name": str(name)}
    if fields:
        out["fields"] = list(fields)
    if loses:
        out["loses"] = True
    return out


def report_part(changes=(), incomplete=(), warnings=(), errors=()):
    """Returns one role report part."""
    return {
        "changes": list(changes),
        "incomplete": list(incomplete),
        "warnings": list(warnings),
        "errors": list(errors),
    }


def _is_no_log(task_no_log, result):
    if task_no_log:
        return True
    if not isinstance(result, Mapping):
        return False
    return bool(result.get("_ansible_no_log")) or "censored" in result


def _is_check_mode_skip(result):
    if not isinstance(result, Mapping) or "skip_reason" in result:
        return False
    msg = result.get("msg")
    return isinstance(msg, str) and "check mode" in msg.lower()


def _safe_args(module, raw_args):
    allowed = ALLOWED_MODULE_ARGS.get(module)
    if allowed is None or not isinstance(raw_args, Mapping):
        return None
    return {k: raw_args[k] for k in allowed if k in raw_args and raw_args[k] is not None}


def _first_str(args, *keys):
    for key in keys:
        val = args.get(key)
        if isinstance(val, str) and val:
            return val
    return ""


def _classify_module(module, args):
    if module in ("ansible.builtin.copy", "ansible.builtin.template"):
        dest = _first_str(args, "dest")
        return [report_change("write", "file", dest)] if dest else None

    if module == "ansible.builtin.file":
        path = _first_str(args, "path", "dest", "name")
        if not path:
            return None
        state = str(args.get("state", "file"))
        if state == "absent":
            return [report_change("remove", "file", path)]
        if state == "directory":
            return [report_change("create", "directory", path)]
        return [report_change("update", "file", path)]

    if module in ("ansible.builtin.lineinfile", "ansible.builtin.blockinfile"):
        path = _first_str(args, "path", "dest", "destfile", "name")
        if not path:
            return None
        action = "remove" if str(args.get("state", "present")) == "absent" else "update"
        return [report_change(action, "file", path)]

    if module == "ansible.builtin.dnf":
        raw = args.get("name")
        names = [raw] if isinstance(raw, str) else list(raw) if isinstance(raw, Sequence) else []
        names = [str(n) for n in names if n]
        if not names:
            return None
        state = str(args.get("state", "present"))
        action = "remove" if state == "absent" else ("update" if state == "latest" else "install")
        return [report_change(action, "package", pkg) for pkg in names]

    if module == "ansible.builtin.yum_repository":
        name = _first_str(args, "name")
        if not name:
            return None
        action = "remove" if str(args.get("state", "present")) == "absent" else "write"
        return [report_change(action, "repository", name)]

    if module == "ansible.builtin.systemd_service":
        name = _first_str(args, "name")
        state = args.get("state")
        enabled = args.get("enabled")
        if not name:
            if args.get("daemon_reload"):
                return [report_change("reload", "service", "systemd")]
            return None
        fields = []
        if state is not None:
            fields.append(report_field("state", is_=state))
        if enabled is not None:
            fields.append(report_field("enabled", is_=str(enabled).lower() if isinstance(enabled, bool) else enabled))
        action = _SERVICE_STATE_ACTIONS.get(str(state)) if state is not None else None
        if not action:
            if enabled is True:
                action = "enable"
            elif enabled is False:
                action = "disable"
            else:
                action = "update"
        return [report_change(action, "service", name, fields)]

    if module == "ansible.posix.sysctl":
        name = _first_str(args, "name")
        if not name:
            return None
        state = str(args.get("state", "present"))
        action = "remove" if state == "absent" else "set"
        fields = [report_field("value", is_=args["value"])] if "value" in args else None
        return [report_change(action, "sysctl", name, fields)]

    if module == "ansible.posix.authorized_key":
        user = _first_str(args, "user")
        if not user:
            return None
        action = "remove" if str(args.get("state", "present")) == "absent" else "update"
        return [report_change(action, "authorized_key", user)]

    if module == "ansible.posix.selinux":
        fields = []
        if "state" in args:
            fields.append(report_field("state", is_=args["state"]))
        if "policy" in args:
            fields.append(report_field("policy", is_=args["policy"]))
        return [report_change("set", "selinux", "selinux", fields)] if fields else None

    if module == "community.general.seport":
        ports = args.get("ports")
        if isinstance(ports, str):
            ports_str = ports
        elif isinstance(ports, Sequence):
            ports_str = ",".join(str(p) for p in ports if p is not None)
        elif ports is not None:
            ports_str = str(ports)
        else:
            return None
        proto = _first_str(args, "proto")
        name = f"{proto}/{ports_str}" if proto else ports_str
        action = "remove" if str(args.get("state", "present")) == "absent" else "allow"
        fields = [report_field("setype", is_=args["setype"])] if "setype" in args else None
        return [report_change(action, "seport", name, fields)]

    if module == "community.libvirt.virt_pool":
        name = _first_str(args, "name")
        if not name:
            return None
        command = args.get("command")
        state = args.get("state")
        autostart = args.get("autostart")
        fields = []
        if state is not None:
            fields.append(report_field("state", is_=state))
        if autostart is not None:
            fields.append(
                report_field("autostart", is_=str(autostart).lower() if isinstance(autostart, bool) else autostart)
            )
        if command:
            action = str(command)
        elif state == "active":
            action = "start"
        elif state == "inactive":
            action = "stop"
        elif state == "absent":
            action = "remove"
        elif autostart is True:
            action = "enable"
        else:
            action = "update"
        return [report_change(action, "storage_pool", name, fields)]

    return None


def classify_changed_task(module, task_name, role, task_args, task_no_log, result):
    """Classifies one changed task or loop item into normalized changes, never leaking secrets."""
    if _is_no_log(task_no_log, result):
        return [report_change("change", "hidden", role or "hidden")]
    norm = module or ""
    safe = _safe_args(norm, task_args)
    if safe is not None:
        classified = _classify_module(norm, safe)
        if classified:
            return classified
    return [report_change("change", "task", task_name or norm or "unknown")]


def _change_key(change):
    fields = tuple((f.get("name", ""), f.get("was"), f.get("is")) for f in change.get("fields") or [])
    return (change.get("action", ""), change.get("kind", ""), change.get("name", ""), fields, bool(change.get("loses")))


def _dedupe_strings(items):
    seen = set()
    out = []
    for item in items:
        text = str(item)
        if text not in seen:
            seen.add(text)
            out.append(text)
    return out


def _dedupe_changes(changes):
    seen = set()
    out = []
    for change in changes:
        key = _change_key(change)
        if key not in seen:
            seen.add(key)
            out.append(change)
    return out


def _extract_marker(task_vars):
    if not isinstance(task_vars, Mapping):
        return None
    return task_vars.get(MARKER_VAR)


def _validate_change(raw):
    if not isinstance(raw, Mapping):
        return None
    action, kind, name = raw.get("action"), raw.get("kind"), raw.get("name")
    if not all(isinstance(v, str) and v for v in (action, kind, name)):
        return None
    fields = []
    for f in raw.get("fields") or []:
        if not isinstance(f, Mapping) or not isinstance(f.get("name"), str) or not f["name"]:
            return None
        fields.append(report_field(f["name"], f.get("was"), f.get("is")))
    loses = raw.get("loses", False)
    if not isinstance(loses, bool):
        return None
    return report_change(action, kind, name, fields, loses)


class _HostState:
    def __init__(self):
        self.changes = []
        self.incomplete = []
        self.warnings = []
        self.errors = []
        self.broken = []
        self.parts_seen = set()
        self.changed_tasks = 0
        self.ended_early = False
        self.unreachable = False
        self.loop_items_changed = {}


class HostReportBuilder:
    """Accumulates per-host report events across plays and builds the final JSON dict for each host."""

    def __init__(self, required_parts=REQUIRED_PARTS):
        self.required_parts = tuple(p for p in required_parts if p)
        self._hosts = {}
        self._global_broken = []

    @property
    def hosts(self):
        return tuple(sorted(self._hosts))

    def _host(self, name):
        return self._hosts.setdefault(name, _HostState())

    def record_error(self, host, reason):
        if host:
            self._host(host).broken.append(reason)
        else:
            self._global_broken.append(reason)

    def _handle_marker(self, state, marker, result):
        if not isinstance(marker, Mapping):
            state.broken.append(f"{MARKER_VAR} marker must be a mapping")
            return
        part = marker.get("part")
        if part is not None and (not isinstance(part, str) or not part):
            state.broken.append(f"{MARKER_VAR}.part must be a string")
            return
        if part in self.required_parts and not (isinstance(marker.get("fact"), str) and marker["fact"]):
            state.broken.append(f"required part {part} marker missing fact")
            return
        if "fact" in marker:
            fact_name = marker["fact"]
            if not isinstance(fact_name, str) or not fact_name:
                state.broken.append(f"{MARKER_VAR}.fact must be a string")
                return
            facts = result.get("ansible_facts") if isinstance(result, Mapping) else None
            fact_val = facts.get(fact_name) if isinstance(facts, Mapping) else None
            report = fact_val.get("report") if isinstance(fact_val, Mapping) else None
            if not isinstance(report, Mapping):
                state.broken.append(f"marked fact {fact_name} missing report" + (f" in {part}" if part else ""))
                return
            if any(not isinstance(report.get(key), list) for key in REPORT_LIST_KEYS):
                state.broken.append(f"marked fact {fact_name} has invalid report" + (f" in {part}" if part else ""))
                return
            invalid = False
            parsed_changes = []
            for raw_change in report["changes"]:
                change = _validate_change(raw_change)
                if change is None:
                    state.broken.append(f"invalid change entry in {fact_name}")
                    invalid = True
                else:
                    parsed_changes.append(change)
            for key in ("incomplete", "warnings", "errors"):
                if any(not isinstance(item, str) for item in report[key]):
                    state.broken.append(f"invalid {key} entry in {fact_name}")
                    invalid = True
            if invalid:
                return
            state.changes.extend(parsed_changes)
            state.incomplete.extend(report["incomplete"])
            state.warnings.extend(report["warnings"])
            state.errors.extend(report["errors"])
        if "incomplete" in marker and marker["incomplete"]:
            state.incomplete.append(str(marker["incomplete"]))
        if "ends_host" in marker:
            if not isinstance(marker["ends_host"], bool):
                state.broken.append(f"{MARKER_VAR}.ends_host must be a boolean")
                return
            if marker["ends_host"] is True:
                state.ended_early = True
        if part:
            state.parts_seen.add(part)

    def on_item_ok(self, host, task_id, module, task_name, role, task_args, task_no_log, changed, result):
        state = self._host(host)
        if not changed:
            return
        state.loop_items_changed[task_id] = state.loop_items_changed.get(task_id, 0) + 1
        state.changes.extend(classify_changed_task(module, task_name, role, task_args, task_no_log, result))

    def on_ok(self, host, task_id, module, task_name, role, task_args, task_vars, task_no_log, changed, result):
        state = self._host(host)
        marker = _extract_marker(task_vars)
        if marker is not None:
            self._handle_marker(state, marker, result)
        if not changed:
            state.loop_items_changed.pop(task_id, None)
            return
        state.changed_tasks += 1
        if isinstance(result, Mapping) and "results" in result:
            seen_items = state.loop_items_changed.pop(task_id, 0)
            if seen_items == 0:
                state.changes.extend(classify_changed_task(module, task_name, role, task_args, task_no_log, result))
            return
        state.changes.extend(classify_changed_task(module, task_name, role, task_args, task_no_log, result))

    def on_item_skipped(self, host, task_name, task_no_log, result):
        if _is_no_log(task_no_log, result) or not _is_check_mode_skip(result):
            return
        state = self._host(host)
        label = task_name or "unknown task"
        state.incomplete.append(f"skipped in check mode: {label}")

    def on_skipped(self, host, task_name, task_no_log, result):
        if isinstance(result, Mapping) and "results" in result:
            return
        self.on_item_skipped(host, task_name, task_no_log, result)

    def on_failed(self, host, task_name, role, task_no_log, result, ignore_errors=False):
        if ignore_errors:
            return
        state = self._host(host)
        if _is_no_log(task_no_log, result):
            label = f"hidden task in {role}" if role else "hidden task"
        else:
            label = task_name or "unknown task"
        state.errors.append(f"task failed: {label}")

    def on_unreachable(self, host):
        state = self._host(host)
        state.unreachable = True
        state.errors.append("host was unreachable")

    def build(self, host, stats_changed=0, stats_failures=0, stats_dark=0):
        state = self._hosts.get(host, _HostState())
        broken = list(self._global_broken) + list(state.broken)
        errors = list(state.errors)
        if stats_dark > 0 and not state.unreachable:
            errors.append("host was unreachable")
        if stats_failures > 0 and not errors:
            errors.append("host had failed tasks")
        if state.changed_tasks != stats_changed:
            broken.append(
                f"changed task count mismatch: callback saw {state.changed_tasks}, ansible stats reported {stats_changed}"
            )
        for part in self.required_parts:
            if part in state.parts_seen:
                continue
            if part != "storage" and (state.ended_early or errors):
                continue
            broken.append(f"missing required part: {part}")

        broken = _dedupe_strings(broken)
        errors = _dedupe_strings(errors)
        return {
            "format": FORMAT_VERSION,
            "host": host,
            "ok": not broken and not errors,
            "broken": broken,
            "changes": _dedupe_changes(state.changes),
            "incomplete": _dedupe_strings(state.incomplete),
            "warnings": _dedupe_strings(state.warnings),
            "errors": errors,
        }


def safe_report_path(report_dir, host):
    """Returns <report_dir>/<host>.json, rejecting any host name that could escape report_dir."""
    if (
        not isinstance(host, str)
        or not host
        or host in (".", "..")
        or "/" in host
        or "\\" in host
        or os.path.basename(host) != host
    ):
        raise ValueError(f"invalid host name for report file: {host!r}")
    return os.path.join(report_dir, f"{host}.json")


def remove_report(report_dir, host):
    """Removes any existing report file for host so a failed write never leaves a stale report behind."""
    try:
        dest = safe_report_path(report_dir, host)
        os.unlink(dest)
    except (FileNotFoundError, ValueError, OSError):
        pass


def write_report(report_dir, host, report):
    """Writes one host report atomically with mode 0600, removing any prior report if writing fails."""
    os.makedirs(report_dir, mode=0o700, exist_ok=True)
    dest = safe_report_path(report_dir, host)
    tmp = None
    try:
        payload = json.dumps(report, indent=2, sort_keys=False) + "\n"
        fd, tmp = tempfile.mkstemp(dir=report_dir, prefix=f".{host}.", suffix=".tmp")
        os.fchmod(fd, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            handle.write(payload)
        os.replace(tmp, dest)
    except Exception:
        if tmp and os.path.exists(tmp):
            os.unlink(tmp)
        remove_report(report_dir, host)
        raise
    return dest
