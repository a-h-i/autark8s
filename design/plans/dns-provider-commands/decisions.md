# DNS by command: decisions

## The maintainer's

### The commands follow zones, in the tree of the journeys

- **Decided (the maintainer, 2026-12-31):** the command tree of [journeys.md](journeys.md#command-tree): "Yes, plan the iterations from it".
- **Why:** an adopter knows which zone a cluster needs. Three commands shaped after three files left the zones, the app zones and the writers to be edited by hand.
- **Rejected:** the earlier three commands, `dns provider add`, `dns infra set` and `cluster dns-writer add`, as the whole design; one command for both credentials files; only better prompts in `secret new`.

### `cluster dns add` does not create a provider

- **Decided (the maintainer, 2026-12-31):** it refuses a provider the project lacks, and names the `dns provider add` command.
- **Why:** it would need two credentials on one stdin, and an undo over `mise.toml`, `dns/`, `autark8s.yaml` and the cluster's files.

### `dns provider add` also sets the domain for the first provider

- **Decided (the maintainer, 2026-12-31):** with flags and a prompt. `dns infra set` stays for later changes.
- **Cost accepted:** two commands can write `dns.infra`.

### The domain's parent is `dns.infra.parent`

- **Decided (the maintainer, 2026-12-31):** "dns.infra.parent: beside the domain; dns.zones stays for app zones". It names a zone of `dns.zones`. Sync makes the domain's zone and delegates it from that parent when the driver of `dns.infra.provider` can make zones.
- **In the commands:** `--parent` on `dns infra set`, and `--infra-parent` on `dns provider add`, beside `--infra-zone`.
- **Rejected:** an entry for the domain itself in `dns.zones`, with a `parent`.

### autark8s does not make writer identities

- **Decided (the maintainer, 2026-12-31):** "Not for v0.3.0; revisit after the journeys ship".
- **Why:** the project's credentials would need the right to create users, and no driver implements it.

### v0.3.0 waits for every iteration

- **Decided (the maintainer, 2026-12-31):** "All of them, 3 to 10".
- **Rejected:** releasing with 3 to 6, which leave the main journey with no hand edit, and the rest after it.

### The driver names its settings and credentials

- **Decided (the maintainer, 2026-12-31):** the driver tells the CLI, through `describe` of ADI 1.2 ([#2097](https://github.com/a-h-i/autark8s/pull/2097)). The CLI has no table of driver keys.
  - **A setting** has a `data_type`: `string`, `number` or `multiline-text`.
  - **A type of credential** has a name and fields. A field is always a string, with `multiline` true or false.
- **Why:** it also covers a driver of one's own.
- **Rejected:** a table in the CLI, and key names typed by the adopter. The cost accepted is a release of all four drivers before v0.3.0.

### Credentials come from a hidden prompt, a file or stdin

- **Decided (the maintainer, 2026-12-31):** a hidden prompt in a terminal, a path, or `-` for stdin. A plain file is allowed, with a warning to delete it once the credentials are written encrypted, and not before: until then the next run needs it. autark8s itself writes no plain file.

  > We can't only prompt for credentials in terminals, we must also be able to accept a file with the credentials as well

- **Rejected:** environment variables.

### The commands replace the files they write

- **Decided (the maintainer, 2026-12-31):** the project's credentials file and a cluster's writer file are generated. Running the command replaces one that exists, also one made by hand, and the preview says so.

  > even if was made by hand, running the commands overwrites

- **`dns provider add` replaces the provider too,** settings and credentials. An optional one left out is dropped. A credentials file of another name stays, unused, and the command says so.
- **One refusal stays:** a file that a provider of another name uses, since replacing it would break that provider.

### Rules and checks are in the facade

- **Decided (the maintainer, 2026-12-30 and 2026-12-31):** they are in `cli/internal/model`, with `project` and `topology`. A command file only asks, shows and confirms ([the decision it follows](../cli-project-rules/decisions.md#one-base-layer-on-v4-of-the-library-a-facade-on-top-then-every-command)).

### No command for ACME issuers

- **Decided (the maintainer, 2026-12-31):** [#1676](https://github.com/a-h-i/autark8s/issues/1676) keeps it.

### Comments are kept as the shared YAML layer keeps them

- **Decided (the maintainer, 2026-12-30):** formatting and comments are not promised ([the decision](../cli-project-rules/decisions.md#formatting-and-comments-are-not-promised)). Entries that are not the command's are always kept.

### `dns zone add` takes the project's only provider

- **Decided (the lead, 2026-12-31):** `--provider` is optional, and the output says which provider was taken. With several providers a terminal asks, and elsewhere the command refuses and lists them.
- **Why:** low friction, and [design.md](design.md#where-each-rule-lives) already makes the only provider the default. The tree in [journeys.md](journeys.md#command-tree) shows the flag as required; the rule table wins.

## A writer file that is there is not asked about

- **Decided (the lead, 2026-12-31):** journey 3 wins over the earlier sentence of `design.md`: when the cluster has the writer's file, `cluster dns add` asks nothing about the writer. With no identity stated and a driver that can grant, one `info:` line says that sync grants the zone to nobody, and that `--writer` states it.
- **Why:** the maintainer approved the journey, and it asks less.

## The CLI says nothing of one driver

- **Decided (the lead, 2026-12-31):** the driver-specific hints of the journeys are left out of the commands:
  - journeys 4 and 5, Route 53's zones per IAM user and Google's `roles/dns.reader`, which the page of iteration 10 says;
  - the Route 53 role in the `info:` line of `cluster sync` for an unset `dns.writers`, which ends "leave unset if the writer already has its rights".
- **Why:** the driver is the one home of what is its own, and the `info:` line shows for every driver that can grant.

## The lead's calls, which the maintainer can overturn

Taken on 2026-12-31 from rules that exist.

1. **Piped credentials need `--apply`,** as every change without a terminal does. Without it the run is a dry run that checks them.
2. **Removing a cluster's last zone at a provider keeps the writer file,** and names the command that removes it. `cluster signal remove` keeps its credential file the same way.
3. **`--parent` adds a parent zone that is missing** to `dns.zones`, at the same provider, `--infra-parent` too, and the preview shows it.
4. **The verb for a writer is `add`, also when it replaces,** as for `admin add` and `dns provider add`.
5. **Every value has a named flag, and a driver's settings a repeatable `--setting key=value`.** There is no `--params`: it would hide the options from `--help` and from Tab.
6. **`cluster dns writer add` does not print the driver's version and capabilities,** which the [journeys](journeys.md) show: what a missing capability changes, it says where it matters.

7. **`dns provider add` pins the driver in a copy of the mise files,** and writes them with the rest after the yes. The first plan edited `mise.toml` in the project and put it back. The copy needs no undo, also when the run is killed.

## Still the maintainer's to decide

He approved the journeys on 2026-12-31 and delegated the rest: "yes we agreed on the journey, merge it yourself unless you feel like there is something in the scenarios I need to decide on". One choice stays with him:

- **What `cluster dns writer remove` does while the cluster still writes a zone there,** for iteration 7. Recommended: do it, after a preview that says the cluster's names stop being updated.

## Calls made in planning

1. **mise edits `mise.toml`,** by `mise config set`. The facade holds YAML only, and mise keeps the comments.
2. **The pin is the driver's newest release,** as `<major>.<minor>`, so the CLI holds no driver version.
3. **A project without `mise.lock` is refused,** with `autark8s doctor --fix` as the way out. Locking the driver alone would make a lock that lacks every other tool.
4. **`dns.writers` is spoken of only when the driver can grant** ([#2139](https://github.com/a-h-i/autark8s/pull/2139)). Sync refuses the entry elsewhere, so advice to add it would break the next sync.
5. **`--infra-zone` and `--infra-parent` imply `--set-infra`.** A domain given while adding a provider is that provider's. `--set-infra` alone is for a project that has its domain set.
6. **The rules that need a driver stay in `internal/dns`.** The facade can't import it, and a second copy would drift.
