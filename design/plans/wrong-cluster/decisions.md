# Decisions

## The folder

### The project's folder tells two projects apart

- **Decided (maintainer, 2026-12-23):** the project's folder, not its repository's address.
- **Why:** two checkouts of one repository, such as a worktree, must not share the files either.

How the folder's path becomes a name was decided the same day, as `systemd-escape --path` writes it, and opened again by the maintainer once the limit of 255 bytes was known: [question 1](questions.md).

## The pages

### No workaround before the fix ships

- **Decided (maintainer, 2026-12-23):** no runbook or guide gets one for #1065. The `export KUBECONFIG=/dev/null` lines for #1061 stay until its fix.

## Scope

### #1065 and #1061 are separate iterations

- **Decided (maintainer, 2026-12-23):** #1065 first, then #1061, after the primary work of `design/plans/control-plane-move`. This plan does not design #1061.
