# autark8s.host

The Ansible collection that installs a host and sets it up to run the VMs of autark8s clusters.

- **Run it** through `autark8s host install`, `configure`, `update` and `reboot`, which set the inventory and Ansible's settings: [docs/project/hosts.md](https://github.com/a-h-i/autark8s/blob/main/docs/project/hosts.md) describes each playbook.
- **Playbooks:** `install`, `host`, `reboot` and `update`, run as `autark8s.host.<playbook>`.
- **Inventory:** the playbooks read each host's values from the inventory that `autark8s host` builds from a project's `topology/` and `autark8s.yaml`. It gives every host `trust_roots_pem`, the certificates of the files `trust.roots` lists, or empty when it lists none; a `group_vars` file that sets `trust_roots_pem` takes its place.
- **Telemetry:** the inventory gives every host `alloy_ingest_url`, the address of `observability.ingest` in `autark8s.yaml`. When it is empty or missing, Alloy is installed and off.
- **Secrets:** the roles expect `luks_passphrase` per host, from the project's `ansible/inventory/host_vars/`, and with an `alloy_ingest_url` also `alloy_ingest_password` for all hosts, from its `group_vars/`.

## Dry-run report

When `ANSIBLE_CALLBACKS_ENABLED=autark8s.host.report` and `AUTARK8S_HOST_REPORT_DIR=<dir>` are set on a `--check` run of `autark8s.host.host`, the `autark8s.host.report` notification callback writes one `<dir>/<host>.json` file (mode `0600`, written to a temporary file and renamed) per host without changing stdout.

- **Caller contract:**
  - Pass a fresh, empty directory for each run. If writing fails, the callback removes any older report for that host.
  - Only `changes` say that a host has something to do.
  - `remove` with kind `storage_pool` stays as it is, and its `name` is libvirt's name of the pool: the sync refuses to remove a pool a VM still uses, and finds it by this pair. Other kinds and actions are for showing and may grow.
  - `incomplete` is shown to the operator as not checked. It never starts a step by itself. Its texts are for people and may be reworded, so a caller must not match on them.
  - When `ok` is `false` (`errors` or `broken`), or `<host>.json` is missing (including against an older collection without this callback), nobody knows what would happen to the host, so the caller does not run its step.
  - `format` stays `1` when kinds or fields are added. It gets a new number when something changes its meaning or goes away, and when a reader that doesn't know a new field would miss a danger.
- **Required parts:** `storage` and `network`. Missing `storage` always marks the report broken; missing `network` marks it broken unless the host ended early (for example when `autark8s-host` is not installed yet) or already failed.
- **Format (`format: 1`):**

```json
{
  "format": 1,
  "host": "host-1",
  "ok": true,
  "broken": [],
  "changes": [
    {
      "action": "wipe",
      "kind": "drive",
      "name": "ata-EXAMPLE",
      "fields": [{ "name": "holds", "was": "ext4" }],
      "loses": true
    }
  ],
  "incomplete": [],
  "warnings": [],
  "errors": []
}
```

- **`ok`:** `true` only when both `broken` and `errors` are empty. Any entry in `errors` or `broken` fails the preview.
- **`broken`:** reasons the report itself cannot be trusted (callback exception, changed-task count differing from Ansible's stats, missing expected role fact, or missing required part).
- **`changes`:** deduplicated list of `{action, kind, name, fields?, loses?}` entries. `fields` entries carry `name` and optional `was` and `is` strings. `loses` is `true` (omitted when false) on every change that erases or removes data. Classified tasks and `no_log` tasks read only allowlisted identifier fields and never record file contents, diffs, loop items or secrets; unclassified tasks fall back to `kind: "task"` under their task name; `no_log` tasks emit `kind: "hidden"` under their role name.
- **`incomplete`:** plain-English reasons the preview may be missing non-destructive changes (missing `autark8s-host` packages, roles ended early before a unit or repository exists, commands skipped by check mode, or boot wiring not previewed). `incomplete` never hides data loss: closed LUKS volumes and unassembled arrays land in `errors`.
- **Role marker:** roles attach `vars: { autark8s_host_report: { part, fact?, incomplete?, ends_host? } }` to existing `set_fact` or dry-run `debug` tasks. Required parts (`storage`, `network`) must carry a `fact` whose `report` dict holds all four lists (`changes`, `incomplete`, `warnings` and `errors`). Because Ansible censors skipped `no_log` results, a `no_log` command skipped by check mode uses a dry-run marker task if it needs an `incomplete` entry.
