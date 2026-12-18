# The CLI's architecture: plan

A plan, not a description of the repo. Where each part stands: [iterations.md](iterations.md).

**Goal:** the faults and repeated patterns the reviews in [#374](https://github.com/a-h-i/autark8s/issues/374) found, and that still hold at `3c4af71c`, are fixed before [#441](https://github.com/a-h-i/autark8s/issues/441) adds commands that would copy them.

**Tracked by:** [#374](https://github.com/a-h-i/autark8s/issues/374), which holds each finding in full.

## The rules the CLI should follow

- **Decide from the files, not from what a run just changed.** A command that was interrupted then finishes when it runs again.
- **All or nothing.** A command that fails leaves nothing behind, or leaves what it needs to go on.
- **One owner for each format:** the project's paths, the host files, the module sources.
- **One rule for asking.** `interact` owns `--apply`, the terminal check and the answer.
- **The project's pinned tools, or an error.** Never whatever is on `PATH` in their place.

## Decisions

### Secrets

- **Decided (Ahmed, 2026-12-17):** `autark8s admin remove <name>`, for an admin who is gone from `autark8s.yaml` already, finishes the re-encryption itself. It fails with "has no admin" only when nothing is left to do.
- **Decided (2026-12-17):** `autark8s.yaml` is edited before the secrets.
  - **Rejected:** re-encrypting first. One secret the admin can't decrypt would keep the removed admin's SSH key in the project.
- **Decided (2026-12-17):** what is left to do is read from each file's own recipients, and `sops rotate --rm-age` drops a key and renews the data key in one write.
  - **Rejected:** a record of rotations still owed, which the files make unnecessary. The exception is an admin removed with v0.1.1 or older, which ran only `sops updatekeys`: the release note gives the command that rotates every file once.
- **Decided (2026-12-17):** a secret whose path no rule matches fails `autark8s sops render` and its `--check`: nobody controls who can read it.

### Tools

- **Decided (2026-12-17):** a project whose `mise.toml` mise refuses, such as an untrusted one, stops the command with mise's error.
- **Decided (2026-12-18):** cancelling a command sends SIGTERM to a tool whose output is read. Streaming runs (tofu plan, apply and init, ansible-playbook) are left to end by themselves: a second interrupt would make tofu quit without saving its state.

### Not done

- **Splitting up `project`** (design 8 of #374) and **reworking `StateBackend`:** neither has a fault behind it.
- **`autark8s sops render --rotate`** (Ahmed, 2026-12-18): outside the catch-up after v0.1.1 it only wraps `sops rotate -i`, and the CLI rotates on every removal already. Reopen when adopters need scheduled rotation for a policy.
