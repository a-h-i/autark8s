# Landing flows: outline

## Why

The landing page of autark8s.org shows what autark8s is, not what it is like to run. Its one widget puts the topology, a cluster file, the repository tree and the stack on screen at once. The hero promises "without building a platform team", and nothing after it shows how much work an app, a component or another DNS provider takes. v0.2, which ships ADI, is the release to show it with.

## What changes

A team weighing a move off managed Kubernetes sees, in about a minute, that day-2 work is one command and a push, and goes on to the quickstart. The signal is qualitative: people who walk the page cold can say what adding an app takes. The site has no analytics.

## Demo moment

On the landing page, pick "Add an app". The page shows the command, the few files it changes in the repository, the push, and what the cluster runs after. Pick "Use another DNS provider" and the same four steps play for DNS and certificates through ADI.

## First version

- **One flow frame, one flow on screen at a time:** add an app, add a component, DNS and certificates through ADI, lose a host. Each runs through the same steps: the command, the diff in the repository, the push, what the cluster runs.
- **The site presents each flow as a feature scenario, in the spirit of Gherkin,** and plays it step by step: Given a project with a cluster, When you run a command, Then these files change, And the cluster runs this. A new feature adds a scenario. The scenarios describe what the page shows; they are not tests.
- **autark8s runs each scenario's commands with the real CLI** on a copy of the reference project, and commits the output each step shows, with a check in CI that fails when it is stale.
- **The site renders the flows** from the release's tag, or from an autark8s checkout's `main` for a local demo.
- **The topology widget becomes the "lose a host" flow.** The repository tree and the cluster file become a flow's diff step.
- **Short sections the hero promises:** cost, what you get, proof, getting started.

## Not doing

- No flow for a feature before the release that ships it.
- No full topology view on the landing page; it moves to the docs if it is kept.
- No analytics.
- A failure: a page longer or denser than today's, or a flow that shows output the release's CLI doesn't print.

## Costly choices

- **Flows are generated from the real CLI, not written by hand** (Ahmed, 2026-12-18): what the page shows can't drift from the release.
- **autark8s generates and commits them, checked in CI; the site only renders them** (Ahmed, 2026-12-18): a change that breaks a flow fails in the autark8s pull request that made it, as the diagrams and the playbook pages do.
- **The site's pull request stays a draft until v0.2 ships** (Ahmed, 2026-12-18): v0.2 brings full ADI, and the flows describe a release.

## Assuming

- The reader is a team leaving managed Kubernetes; the action is the quickstart.
- The proof section names real production use only with Ahmed's agreement.
- The local demo runs with `AUTARK8S_REPO=<autark8s checkout> AUTARK8S_REFS=main`.
