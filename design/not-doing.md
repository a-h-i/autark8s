# What the platform does not do

Ideas that were proposed and left out, each with why and what would change that.

- **Splitting up the CLI's `project` package** (2026-12-18): it holds many subjects, but no fault is traced to the mix, and a split moves code without making any of it simpler. Reopen when a part of it gains callers of its own or a fault is traced to the mix.
- **Reworking `StateBackend`** (2026-12-18): S3 is the one state backend, and the type's generality costs little while there is one. Reopen when a second state backend is added.
- **`autark8s secret sync --rotate`** (2026-12-18): outside the catch-up for secrets whose key was taken off with `sops updatekeys` alone it only wraps `sops rotate -i`, and the CLI rotates on every admin's removal already. Reopen when adopters need scheduled rotation for a policy.
- **`autark8s generate` and a `restore` command** (2026-12-18): one to write a starter file again, the other to heal starter files, a starter app's or cluster's files, or `autark8s.yaml`. A starter file belongs to the adopter once written, and `update` merges the release's changes into it; git brings back one that was lost or broken; and `autark8s.yaml` is the project's own data, which no template can write again. Reopen when an adopter hits a broken or lost file that git and `update` can't put right.
