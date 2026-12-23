# Decisions

## The folder's name

### The project's folder tells two projects apart

- **Decided (maintainer, 2026-12-23):** the project's folder, not its repository's address.
- **Why:** two checkouts of one repository, such as a worktree, must not share the files either.
- **What follows:** a snapshot taken in one checkout is not in the folder of another. A project removed and another made at the same path have the same name.

### The path is escaped as systemd does

- **Decided (maintainer, 2026-12-23):** as `systemd-escape --path`, `-` escaped too.
- **Why:** the name stays readable and leads back to its project, and two paths never share a name.
- **Rejected:** a hash, which nobody can read; `/` to `-` alone, which gives `/a/b-c` and `/a/b/c` one name.

## The pages

### No workaround before the fix ships

- **Decided (maintainer, 2026-12-23):** no runbook or guide gets one for #1065. The `export KUBECONFIG=/dev/null` lines for #1061 stay until its fix.

## Scope

### #1061 and #1065 are built together

- **Decided (maintainer, 2026-12-23):** after the primary work of `design/plans/control-plane-move`.
