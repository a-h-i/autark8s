# Decisions

## The order

### v0.3 waits for the snapshots

- **Decided (maintainer, 2026-12-31):** v0.3 is tagged with automated backups in it, and once the new day-2 commands ran live on a dev build and on a candidate ([v0.3 checklist](https://github.com/a-h-i/autark8s/issues/1707)).

### A walk of the runbooks closes the work

- **Decided (maintainer, 2026-12-30):** the last iteration walks the runbooks, checks that they are consistent, and reworks or adds commands where that makes them more convenient for an adopter.

## The commands

### The pages keep both restarts until the command exists

- **Decided (maintainer, 2026-12-31):** the restarts of the kubelet and Cilium leave the pages with the command, and only once the maintainer approves it.
- **Why:** several control planes have not been run.

### The tests cover how we call the tools

- **Decided (maintainer, 2026-12-30):** tests check our arguments, exit codes and cleanup, and one live round trip shows the whole. None checks that age or zstd works.

## The file

### One format for both ways of taking a snapshot

- **Decided (maintainer, 2026-12-30):** `<cluster>-<time>.snap.zst.age`, as `talos-backup` names it.
- **Why:** `decrypt` and the restore runbook then work however the snapshot was taken.
