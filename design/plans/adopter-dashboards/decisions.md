# Decisions

## Dashboard source and release lifecycle

### The adopter's repository owns the synced files

- **Decided (Ahmed and lead, 2026-12-19):** Deliver the dashboards for the project's pinned platform release into the adopter's repository and sync Grafana from that repository.
- **Why:** The dashboards must match the release's metrics, edits belong to the adopter, and Grafana must not need to reach the platform repository. The adopter can host its own repository inside an air-gapped environment.
- **Rejected:** Syncing directly from the platform repository's `main` or tag; it couples dashboard sync to platform hosting and can run ahead of the project's release.

## Git host and documentation

### Keep GitHub as the default and let adopters choose another host

- **Decided (Ahmed and lead, 2026-12-19):** Keep the base Grafana GitHub egress and Git Sync setting; document GitHub as the default and the Grafana and network-policy changes needed for another supported Git host.
- **Why:** Existing installations keep working, while adopters can use a host available inside their environment.
- **Rejected:** Requiring every adopter to use GitHub or changing the base default for all adopters.

### Put adopter guidance under Project

- **Decided (Ahmed and lead, 2026-12-19):** Put dashboard ownership, release updates and Grafana sync guidance in a Project page, absorb the current connection instructions there, and preserve the current route.
- **Why:** It explains files an adopter owns and updates. Architecture documents how the platform works; the runbook format is a poor home for the project's ongoing file lifecycle.
- **Rejected:** Keeping the primary guide as a runbook or putting adopter setup under Architecture → Observability.

### Pure Git changes are reviewed by the adopter's host

- **Decided (Ahmed and lead, 2026-12-19):** For a non-GitHub host using Pure Git, Grafana pushes a branch and the adopter opens the PR or MR through that host. GitHub keeps its provider-integrated PR flow.
- **Why:** This lets Grafana OSS sync with a compatible internal Git host without promising provider-specific automation it does not provide.
- **Rejected:** Requiring automated PR creation for every Git host; Pure Git has no provider API integration for that workflow.

## Release asset source

### Root dashboards stay canonical

- **Decided (lead, 2026-12-19):** Keep `dashboards/` at the repository root as the canonical content and generate current init/update assets from it; retain historical release snapshots only as merge bases.
- **Why:** The root tree is already what maintainers sync and review. A checked generation path prevents the adopter starter and platform dashboards from drifting.
- **Rejected:** Moving the canonical dashboard tree into CLI internals; that would make maintainer Git Sync depend on generated copies.

### Preserve platform dashboard paths and reserve a project folder

- **Decided (Ahmed, 2026-12-19):** Keep the existing platform paths such as `dashboards/ci/` and reserve `dashboards/project/` for adopter-created dashboards.
- **Why:** Grafana keeps the current visible platform folder hierarchy, and existing platform file paths do not need a project migration.
- **Rejected:** Move platform dashboards under `dashboards/autark8s/` and adopter dashboards under `dashboards/project/`; it makes both ownership roots explicit but changes every visible platform folder and requires moving each shipped file in existing projects.

### Follow the v0.2 initializer's release

- **Decided (Ahmed and CLI lead, 2026-12-19):** Release builds embed dashboard assets for their release; development builds embed assets from the checkout they were built from. Until #791 removes the adopter-facing `--tools` override, `init` refuses a release pin that differs from the running CLI.
- **Why:** The upcoming CLI change removes `--tools` from adopter-facing commands (#791), so dashboards follow the same release selection as the rest of the initialized project. Embedding the assets keeps init independent from runtime GitHub access.
- **Rejected:** A dashboard-specific release flag, a runtime fetch from the platform repository, or embedding alternate dashboard sets for `--tools` overrides. The CLI lead recommends refusing mismatched pins until #791 makes them impossible.
