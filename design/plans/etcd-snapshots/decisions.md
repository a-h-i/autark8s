# Decisions

## The order

### The plan waits for the CLI's facade

- **Decided (maintainer, 2026-12-30):** the general plan is written now, and nothing is specified or built until [#1834](https://github.com/a-h-i/autark8s/issues/1834) is complete.
- **Why:** the facade changes how every command reads, checks and writes a project's files. Commands built before it would be rewritten.

### A walk of the runbooks closes the work

- **Decided (maintainer, 2026-12-30):** the last iteration walks the runbooks, checks that they are consistent, and reworks or adds commands where that makes them more convenient for an adopter.

## The commands

### `take` and `decrypt` are in the first version

- **Decided (maintainer, 2026-12-30):** both are built, and first.
- **Why:** they are thin calls to tools we already ship, and turn a procedure of four steps into one command. The schedule does not wait long for them.
- **Rejected:** leaving them out, because a job made from the CronJob can take a snapshot by hand and `age` with `zstd` can open one.

### The tests cover how we call the tools

- **Decided (maintainer, 2026-12-30):** tests check our arguments, exit codes and cleanup, and one live round trip shows the whole. None checks that age or zstd works.

## The file

### `take` writes a temporary file, and does not stream

- **Decided (maintainer, 2026-12-30):** `talosctl` writes the snapshot to a temporary file and checks it; then it is compressed and encrypted.
- **Why:** `talosctl` can't write to stdout ([findings](findings.md#talosctl-etcd-snapshot)), and a stream would upload a snapshot before anything had checked it.

### The temporary file is not handled as a decrypted secret

- **Decided (maintainer, 2026-12-30):** it is an ordinary file that only its owner can read, not one kept in memory.
- **Why:** Secrets are ciphertext in etcd, and so in a snapshot ([findings](findings.md#what-a-snapshot-holds)).
- **Still encrypted with age when it is kept or uploaded:** the other objects are readable, and `talos-backup` encrypts by default.

### One format for both ways of taking a snapshot

- **Decided (maintainer, 2026-12-30):** `<cluster>-<time>.snap.zst.age`, as `talos-backup` names it.
- **Why:** `decrypt` and the restore runbook then work however the snapshot was taken.
