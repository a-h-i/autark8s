# Decisions

The journey's own are in [update-journey.md](../../../docs/contributing/update-journey.md#5-why-it-is-built-this-way), and who owns a version in [the-project-model.md](../../the-project-model.md).

## The release

### The steps are registered under v0.2.1, on `main`

- **Decided (maintainer, 2026-12-23):** the next release is a patch of v0.2. `main` is merged into `release/v0.2` when it is tagged, so nothing is backported.
- **Watch:** v0.2.1's steps are on `release/v0.2` before the tag, or projects on v0.2.1 never get them. `update` runs them on the way to any later version, so no later snapshot repeats them.
