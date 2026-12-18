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

### The site presents flows as feature scenarios, in the spirit of Gherkin

- **Decided (Ahmed, 2026-12-18):** the website shows each flow as a scenario, Given, When, Then, played one step at a time; a new feature adds a scenario.
- **Why:** a scenario reads as the story of a feature, and stepping through it shows one thing at a time instead of everything at once.
- **Not:** a test format. The scenarios describe what the page shows; the staleness check of the generated output is what CI runs.

### The scenarios live in autark8s

- **Decided (Ahmed, 2026-12-18):** each feature's scenario is a file in autark8s, beside the generator, and a feature's pull request adds or changes it.
- **Why:** the words and the commands they run change with the code, are reviewed with it, and are tagged with the release.
- **Rejected:** the scenarios in autark8s.org: a scenario and its output could drift apart across releases, and a feature's pull request wouldn't show what the page says about it.

### The site builds its own UI from the scenarios

- **Decided (Ahmed, 2026-12-18):** option B of the mockups: features as tabs, a rail of steps, and the selected step's sentence and output. The Given, When and Then keywords are not shown.
- **Why:** the scenario format suits the story, but its keywords read as a test report to anyone who doesn't know BDD.
- **Rejected:** option A, the scenario's text shown as written.

### No figures or production details from one adopter

- **Decided (Ahmed, 2026-12-18):** the cost section explains the cost model, not numbers, and no adopter's setup is used as the page's evidence. An adopter is named only once they agree to be featured.
- **Why:** the landing page shouldn't be tied to one case.

## Release

### Nothing before its release

- **Decided (Ahmed, 2026-12-18):** no flow shows a feature before the release that ships it. The site's pull request stays a draft until v0.2 ships with full ADI.
- **Why:** the site builds each version from its tag; a flow from `main` would describe a release that doesn't exist.
