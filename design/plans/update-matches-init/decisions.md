# Decisions

The journey's own are in [update-journey.md](../../../docs/contributing/update-journey.md#6-why-it-is-built-this-way), and who owns a version in [the-project-model.md](../../the-project-model.md).

## The journey runs inside `check`

- **Decided (maintainer, 2026-12-24):** it is a step of `check`, with its pass replayed from mise's task cache, and no job of its own.
- **Why:** `check` already has the stored results, the nightly run and the release's run with none.
- **Cost accepted:** a download that fails fails `check`.

### `scripts/prepare-release` does not run it

- **Decided (maintainer, 2026-12-24):** a release has no run of its own.
- **Why:** `check` runs the journey on the commit before the tag, and the release's workflow runs it again at the tag, with no stored result, before anything is published.
- **Rejected:** a run in `scripts/prepare-release`. It would repeat `check`'s, on a machine that may have to download gigabytes first.

## The release

### The steps are registered under v0.2.1, on `main`

- **Decided (maintainer, 2026-12-23):** the next release is a patch of v0.2. `main` is merged into `release/v0.2` when it is tagged, so nothing is backported.
- **Watch:** v0.2.1's steps are on `release/v0.2` before the tag, or projects on v0.2.1 never get them. `update` runs them on the way to any later version, so no later snapshot repeats them.
