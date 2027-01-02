# Decisions

## Commands that declare

### They write only what is stated

- **Decided (the maintainer, 2027-01-01):** such a command changes the topology or `autark8s.yaml` alone. It shows that change, asks, and names the sync to run next. Only a sync writes the generated files.
- **It still refuses a change that can't work,** such as an issuer that nobody declared, before it writes.
- **Why:** there is then one way to get a generated file. `autark8s check` already fails on a stale one, so a sync that was forgotten is found.
- **Rejected:** that it writes the generated files too, through the shared strategy. It saves a command, and leaves two ways to the same files.
- **Rejected (the maintainer, 2027-01-01):** that it previews what a sync would do. Gathering the facts can be slow, and the sync shows the same and asks before it changes anything.

### The observability commands declare only, all six

- **Decided (the maintainer, 2027-01-01):** `set` and `unset`, `retention set` and `unset`, and `slack add` and `remove` change only what the project states. This replaces that `retention set` and `unset` write the files in the same run.
- **To solve with it:** `slack remove` writes the tenant's config in the same run [for a reason](../../observability/observability.md). A push before the next sync would leave a config that reads a webhook that is gone, and the tenant without an Alertmanager.

### `cluster add` also makes what can be made only once

- **Decided (the maintainer, 2027-01-01):** it states the cluster, and makes its keys, its Talos secrets and its state passphrase, which no sync can work out again. What follows from the topology comes from the sync. Starter files that the adopter edits count as stated.

### What a command makes is a plan as well

- **Decided (the maintainer, 2027-01-01):** `cluster add`, `cluster component add` and `autark8s update` make files too. Those are strategies, as in a sync. So they have the same view and messages, and `--verbose` and `--trace` where the command runs tools.
- **A command that declares is one step,** with a line for each kind of thing it makes: the starter files, the keys, the change of the topology. A failed `cluster add` leaves nothing behind, so what it makes is made or not made as a whole. As steps of their own, a later failure would take back steps that the plan calls done.
- **`cluster add` has no `--verbose` and no `--trace`.** It names every file it writes, and no tool it runs prints something to show. A trace of it would lack `cosign`, which verifies the release outside the watched tools. `cluster add` prints what a tool said when one fails.
- **Two kinds of file stay apart.** What is made once, such as a key or a starter file, comes from a strategy that refuses to make it again. What follows from the topology comes from the files strategy of the sync, which writes it on every run.
- **Rejected:** code of its own for what each command makes, which is how the commands came to differ.

### A secret that a person gives is stated too

- **Decided (the maintainer, 2027-01-01):** the topology entails everything but a few secrets. A command can ask for one, or take it from a file or from stdin, and a sync finds one that is missing, a key in an encrypted file too.

## Commands that carry out

### `autark8s update` carries out

- **Decided (the maintainer, 2027-01-01):** it writes the generated files through the same strategy as a sync, so a project is never stale after an update.

### `host install` is a strategy

- **Decided (the maintainer, 2027-01-01):** its inventory, trust roots and telemetry follow from the topology, as a sync's files do. Installing a host again is ordinary work, so it gets no extra hurdle.
- **Proposed (the line lead, 2027-01-01):** only a person asks to install a host again. A sync never chooses it for a host that is installed, since it erases the drives.

### No arguments passed to the tool behind a command

- **Decided (the maintainer, 2027-01-01):** the arguments after `--` go, such as those of `host install` to Ansible. The command has settings and switches of its own for what they were needed for.
- **Why:** an argument to `ansible-playbook` can override any variable, past what the plan showed. It also ties an adopter to the tool we use today.
- **The host commands do so already** ([the project model](../../the-project-model.md)).
- **Proposed (the line lead, 2027-01-01):** `cluster tofu` and `tofu` stay. They are the way to repair a state by hand, and for roots of an adopter's own.

### A strategy may be made of others

- **Decided (the maintainer, 2027-01-01):** a strategy can chain smaller ones and order them, and a planner picks its fact gatherers by the strategies it is given. A command then only chooses a strategy.
