# One `autark8s` command: outline

**Goal:** an adopter acts on their project, hosts and clusters through `autark8s` alone, with commands shaped around what they do and in what order, not one command per script.

## The problem

- **Two kinds of command.** `autark8s` edits the project's files. Everything that acts on a host, a cluster or a provider is one of 23 scripts in `autark8s-tools/bin/`, each with its own usage, flags and errors. The runbooks send an adopter between the two several times in one flow: bringing up a cluster runs four `autark8s add cluster:*` commands, four `*-init` scripts, `autark8s-secret-skeleton`, two render scripts, `autark8s-tofu` three times and `autark8s-cluster-bootstrap`.
- **Three naming shapes.** `add host` (verb, noun), `host pull` (noun, verb), and colon forms on either side: `add cluster:talos`, `admin add:age`.
- **Steps that always go together are typed apart.** `add component infra:topolvm` and `autark8s-render-storage`; after a topology edit, `autark8s-render-cluster-vars` and `autark8s-ansible host --apply`; `autark8s-tofu plan`, `show` and `apply`.
- **No common rules** for prompts, dry runs and confirmation: `--apply`, `--yes` and `--confirm` each mean something in some scripts.
- **GitHub is assumed** for a project's repository: the bootstrap trusts only GitHub's SSH host keys ([#415](https://github.com/a-h-i/autark8s/issues/415)).

## The outcome

- An adopter reads one runbook and types only `autark8s …`; each command names the next step.
- **Signals:** no runbook and not the quickstart names an `autark8s-*` script; someone new brings up a first cluster from `autark8s --help` and the commands' next-step hints.
- **Demo:** `autark8s init` to a first cluster syncing from Git, with no detour to a script or a raw tool.
