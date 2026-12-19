# Decisions

## Candidate proof timing

### Run candidate-only proofs from the v0.2 checklist

- **Decided (Ahmed, 2026-12-19):** Defer the real v0.1.1-to-v0.2.0 candidate update, GitHub and Pure Git Grafana round trips, and maintainer-sync proof to issue [#789](https://github.com/a-h-i/autark8s/issues/789), before tagging v0.2.0.
- **Why:** The v0.2.0 candidate and configured Git Sync hosts do not exist before this iteration merges; waiting for a candidate would make the release depend on a PR that cannot merge until the release exists.
- **Rejected:** Requiring these candidate-only checks before merging this implementation PR.
