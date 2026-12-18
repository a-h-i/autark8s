# Landing flows: decisions

## Content

### Flows are generated from the real CLI

- **Decided (Ahmed, 2026-12-18):** each flow's command, diff and result come from running the release's CLI on a copy of the reference project.
- **Why:** what the page shows can't drift from the release it describes.
- **Rejected:** flows written by hand in a data file of the site, like `src/data/repo-tree.ts`: every CLI change could quietly make one wrong.

### autark8s generates the flows; the site renders them

- **Decided (Ahmed, 2026-12-18):** autark8s runs the scenarios, commits their output, and a check in CI fails when it is stale. The site reads it from the tag, or from `main` for a local demo.
- **Why:** a change that breaks a flow fails in the pull request that made it. The diagrams (`scripts/diagrams`) and the playbook pages (`scripts/playbook-docs`) work this way.
- **Rejected:** the site's build running the CLI: Go, mise and the project's tools in the site's CI on every build of every version, and a broken flow found only after the autark8s change merged.

### Flows are scenarios, in the spirit of Gherkin

- **Decided (Ahmed, 2026-12-18):** a flow is written as Given, When, Then, and a new feature adds a scenario.
- **Why:** a scenario reads as the story the page tells, and the same file says what to run.

## Release

### Nothing before its release

- **Decided (Ahmed, 2026-12-18):** no flow shows a feature before the release that ships it. The site's pull request stays a draft until v0.2 ships with full ADI.
- **Why:** the site builds each version from its tag; a flow from `main` would describe a release that doesn't exist.
