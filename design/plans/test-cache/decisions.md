# Decisions

### The sources of a test are traced with strace

- **Decided (Ahmed, 2026-12-23):** `strace` finds what a test reads; a read outside the list fails the run.
- **Why:** a list kept by hand goes stale without a sign, and a stale list is a false pass. The CLI's build reads `adi/`, which no hand-made list had.
- **Rejected:** mise's `cache.audit`. It only warns, and lists every folder a tool looked for.
- **Rejected:** lists by hand with every run on `main` uncached. It finds a false pass only after the merge, and most runs on `main` are cancelled by the next merge.

### `main` uses the cache, and a run each night does not

- **Decided (Ahmed, 2026-12-23).**
- **Why:** the trace covers files. The night's run covers the rest.
- **Added (lead, 2026-12-23):** the release workflow runs the tests uncached, since its gate accepts `main`'s `check`, which may now hold replayed passes.

### The cache alone selects tests, not `mise run --affected`

- **Decided (lead, 2026-12-23):** for the script tests, in CI and in the pre-push hook.
- **Why:** both read the same `sources`; the cache also knows a content that passed before.

### `actions/cache` carries the results

- **Decided (lead, 2026-12-23).**
- **Rejected:** mise's remote cache. Its server has no release, and it would be a service to run.
