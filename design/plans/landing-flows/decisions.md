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

### Manifesto opener into interactive flows (Prototype B), with the trade-off contrast below

- **Decided (Ahmed, 2026-12-19):** lead with sovereignty and the problem solved ("Your servers. Your cloud. Your rules. An open-source platform for running production Kubernetes infrastructure on hardware you control, without assembling an entire platform from scratch."), centered above the fold so the interactive flows frame starts on the first screen. Place the managed-cloud vs DIY bare-metal vs autark8s trade-off contrast in the "Why" band below the flows, and frame technologies as _how_ under outcome-led cards. Drop the static hero terminal (`src/data/terminal.ts`).
- **Why:** stronger positioning aligned with the vision page's sovereignty direction; puts live day-2 proof on the first screen; removes a hand-written CLI transcript that already drifted between v0.1 and v0.2.
- **Rejected:** Prototype A's two-column hero with the trade-off card beside the headline (pushes the flows widget further down the page), and keeping a separate static hero terminal.

### Try locally page (`/try/`) as a guided minimal cluster walkthrough

- **Decided (Ahmed, 2026-12-19):** the website includes a `/try/` page guiding visitors through deploying a minimal, functional cluster locally with `autark8s-dev` on Linux + KVM, shipped once the walkthrough is live-proven.
- **Why:** visitors evaluating autark8s from outreach need a zero-server path to prove the platform on their own machine before renting hardware.

### Real derived cluster outcomes, never fabricated live cluster stdout

- **Decided (plan, 2026-12-19):** the "The cluster" step lists what Flux actually applies from the mutated kustomization / `web-docs/components.yaml` (and for "Lose a host", the deterministic topology blast radius + CLI-validated recovery commands), never invented `kubectl get pods` lines with fake pod hashes or ages.
- **Why:** keeps the generator 100% deterministic offline in CI and obeys the rule that no flow shows output the release's CLI didn't print.

## Release

### Nothing before its release

- **Decided (Ahmed, 2026-12-18):** no flow shows a feature before the release that ships it. The site's pull request stays a draft until v0.2 ships with full ADI.
- **Why:** the site builds each version from its tag; a flow from `main` would describe a release that doesn't exist.
