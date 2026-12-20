# Landing flows: outline

## Why

The landing page of autark8s.org leads with what autark8s is made of instead of why it exists and what it feels like to run. Its one widget puts the topology, a cluster file, the repository tree and the stack on screen at once, while the hero terminal is a hand-written v0.1 transcript that already drifts from v0.2. Positioning should lead with sovereignty and the problem solved ("Your servers. Your cloud. Your rules. An open-source platform for running production Kubernetes infrastructure on hardware you control, without assembling an entire platform from scratch."), with the technologies framed as _how_ we do it. v0.2, which ships ADI, is the release to show it with.

## What changes

A team weighing a move off managed Kubernetes—or keeping workloads on hardware they control—immediately understands _why_ autark8s exists, sees in about a minute that day-2 work is one command and a push, and has a clear next step: try a minimal real cluster locally in VMs (`/try/`), or start on a real server via the quickstart. The signal is qualitative: people who walk the page cold can say what problem autark8s solves and what adding an app takes. The site has no analytics.

## Demo moment

On the landing page, pick "Add an app". The page shows the command, the few files it changes in the repository, the push, and what the cluster runs after. Pick "Use another DNS provider" and the same four steps play for DNS and certificates through ADI.

## First version

- **Manifesto opener straight into proof (Prototype B):** a centered sovereignty/why hero ("Your servers. Your cloud. Your rules.") with no stale CLI wall, flowing directly into the interactive flows frame above the fold.
- **One flow frame, one flow on screen at a time:** add an app, add a component, DNS and certificates through ADI, lose a host. Each runs through the same steps: your project, one command, your repo, push, the cluster.
- **The site presents each flow as a feature scenario, in the spirit of Gherkin,** and plays it step by step: Given a project with a cluster, When you run a command, Then these files change, And the cluster runs this. A new feature adds a scenario. The scenarios describe what the page shows; they are not tests.
- **autark8s runs each scenario's commands with the real CLI** on a copy of the reference project, and commits the output each step shows, with a check in CI that fails when it is stale.
- **The site renders the flows** from the release's tag, or from an autark8s checkout's `main` for a local demo.
- **The topology widget becomes the "lose a host" flow.** The repository tree and the cluster file become a flow's diff step.
- **The flows' UI is built from the scenarios,** not a display of their text: features as tabs, a rail of steps (your project, one command, your repo, push, the cluster), and the selected step's sentence and output.
- **Short sections below the flows:** why autark8s (including the managed-cloud vs DIY bare-metal vs autark8s trade-off contrast), what you get (outcomes first, technologies framed as _how_), what it costs as a model (servers you pay for, no per-cluster or control-plane fee; no figures from any one adopter), and getting started.
- **Try locally page (`/try/`):** a guided walkthrough to deploy a minimal, functional cluster on a Linux + KVM workstation with `autark8s-dev`, linked from the nav and landing CTAs once live-proven.
- **Adopters only with their consent:** a section that lists adopters appears once one agrees to be named, and is empty and hidden until then.

## Not doing

- No flow for a feature before the release that ships it.
- No full topology view on the landing page; it moves to the docs if it is kept.
- No analytics.
- No cost figures or production details from a specific adopter's setup.
- A failure: a page longer or denser than today's, or a flow that shows output the release's CLI doesn't print.

## Costly choices

- **Flows are generated from the real CLI, not written by hand** (Ahmed, 2026-12-18): what the page shows can't drift from the release.
- **autark8s generates and commits them, checked in CI; the site only renders them** (Ahmed, 2026-12-18): a change that breaks a flow fails in the autark8s pull request that made it, as the diagrams and the playbook pages do.
- **The site's pull request stays a draft until v0.2 ships** (Ahmed, 2026-12-18): v0.2 brings full ADI, and the flows describe a release.

## Assuming

- The reader is a team leaving managed Kubernetes; the action is the quickstart.
- Apadua may be asked to be featured; until an adopter agrees, no adopter is named.
- The local demo runs with `AUTARK8S_REPO=<autark8s checkout> AUTARK8S_REFS=main`.
