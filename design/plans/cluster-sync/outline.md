# Outline

Status: approved 2026-12-31

- **Why:** a Kubernetes upgrade is bolted on beside sync's plan, with its own question, messages and way on. Talos upgrades would be a second one. A difference that no part of the plan holds is not shown: a file behind its nodes went through without a word ([#2185](https://github.com/a-h-i/autark8s/pull/2185)).
- **What changes:** an operator sees one plan of all that sync will do, in what order, and what happens when a step fails. A contributor adds a kind of change as a strategy, and tests it without running the command.
- **How we'll know:** the Talos upgrade is added as a strategy, without a change to how sync gathers, builds or runs a plan beyond a new source of facts.
- **Demo moment:** a dry run of a cluster with a version bump, a DNS record and a new worker shows three changes and what waits for what.
- **First version:** the new core, with today's behaviour and output.
- **Not doing:**
  - A state of sync's own. Each run reads the project, the cluster and the providers again.
  - Replacing OpenTofu. It becomes one step, which could be replaced later.
- **Costly choices:** the dependency graph from the start, the branches a plan declares only with the Talos upgrade (the maintainer, 2027-01-02), and the core before the Talos command, so v0.3 waits for it. The reasons are in [decisions.md](decisions.md).
