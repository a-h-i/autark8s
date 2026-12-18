# What the platform does not do

Ideas that were proposed and left out, each with why and what would change that.

- **Splitting up the CLI's `project` package** (2026-12-18): it holds many subjects, but no fault is traced to the mix, and a split moves code without making any of it simpler. Reopen when a part of it gains callers of its own or a fault is traced to the mix.
- **Reworking `StateBackend`** (2026-12-18): S3 is the one state backend, and the type's generality costs little while there is one. Reopen when a second state backend is added.
- **`autark8s sops render --rotate`** (2026-12-18): outside the catch-up for secrets whose key was taken off with `sops updatekeys` alone it only wraps `sops rotate -i`, and the CLI rotates on every admin's removal already. Reopen when adopters need scheduled rotation for a policy.
