# DNS by command

Status: approved 2026-12-31

What is wanted and why is in [#2082](https://github.com/a-h-i/autark8s/issues/2082). The command tree and what a person sees are in [journeys](journeys.md), the reasons in [decisions](decisions.md), and what the plan rests on in [findings](findings.md).

## Goals

- An adopter gets from a project with no DNS to a cluster whose apps have names by typing commands, with no file edited by hand.
- They think in zones. The command finds the provider, the parent and the writer where the project already states them.
- The driver is the one home of its key names, so a driver of one's own gets the same commands.
- A wrong name or a missing value is refused when it is typed, not at the next sync.
- No credential is in an argument, in output or in a file autark8s writes in clear.

## Architecture

A command asks, shows and confirms. The facade changes the project in memory and refuses what breaks a rule. Nothing is written before the yes, but for the driver's pin in `dns provider add`.

```mermaid
flowchart LR
  cmd["command files<br/>ask, show, confirm"]
  input["credentials input<br/>prompt, file, stdin"]
  driver["internal/dns<br/>the driver: describe, capabilities"]
  model["the facade, internal/model<br/>Settings, Cluster"]
  entail["internal/entail<br/>the files that follow"]
  cmd --> input -->|"which names?"| driver
  cmd -->|"change"| model
  model -->|"the cluster as it is to be"| driver
  driver --> entail
  entail -->|"planned files"| cmd
  cmd -->|"save, after the yes"| model
```

### What the facade gains

One method for each change to the project, whichever command makes it. "Callers" are the commands of the tree.

| On         | Method                             | Does                                                                                       | Callers                                     |
| ---------- | ---------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------- |
| `Settings` | `DNS()`                            | the project's DNS, parsed and judged, with changes not saved yet                           | every `add` command, the lists              |
| `Settings` | `SetProvider(name, provider)`      | states a provider, or replaces it whole                                                    | `dns provider add`                          |
| `Settings` | `SetInfra(zone, provider, parent)` | exists; `parent` is new. It states a parent zone that `dns.zones` lacks, as `AddZone` does | `dns infra set`, `dns provider add`         |
| `Settings` | `AddZone(name, zone)`              | states a zone, and its parent when that is missing                                         | `dns zone add`, `cluster dns add`           |
| `Settings` | `RemoveZone(name)`                 | takes a zone out                                                                           | `dns zone remove`                           |
| `Cluster`  | `AddAppZone`, `RemoveAppZone`      | changes `dns.app_zones`; the last zone at a provider takes its `dns.writers` entry along   | `cluster dns add`, `remove`                 |
| `Cluster`  | `SetWriter(provider, writer)`      | the identity, the encrypted Secret or both; what is empty stays as it is                   | `cluster dns writer add`, `cluster dns add` |
| `Cluster`  | `RemoveWriter(provider)`           | takes out the entry, the file and its line in `kustomization.yaml`                         | `cluster dns writer remove`                 |
| `Project`  | `DNSUse()`                         | for each cluster, the zones it writes, by provider, with the writer                        | the four `list` commands, `dns zone remove` |

Each change returns what it was and what it is, as `InfraChange` and `SignalChange` do, and the command prints that.

- **A provider's name, driver, settings, file and image are the `project.DNSProvider` that exists,** and a zone is `project.DNSZone`. There are no new types for them.
- **`SetWriter` takes the credentials as a map and plans only the encrypted text.** The clear values stay in memory.
- **Not built:** a `DNS` object of its own beside `Settings` and `Cluster`. It would hold the same two files a second time, and each save would need to know which half it owns.

### Where each rule lives

| Rule                                                                                                      | Home                                 | State                                                                                  |
| --------------------------------------------------------------------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------- |
| Names, a zone's provider exists, a parent is stated and above its zone                                    | `project.DNS`                        | exists                                                                                 |
| Two providers for one name, a zone between two of another provider                                        | `project` and `internal/dns`         | exists                                                                                 |
| A `parent` needs a driver that makes zones; a writer's identity needs one that grants                     | `internal/dns`                       | exists; `dns zone add` and `dns infra set`, which have no cluster, call the same check |
| `dns.infra.parent` is above the domain, also when the domain changes                                      | `project.DNS`                        | new, with [#2157](https://github.com/a-h-i/autark8s/pull/2157)                         |
| `dns.infra` fits every cluster                                                                            | `Settings.SetInfra`                  | exists                                                                                 |
| The only provider is the default; a missing one names `dns provider add`                                  | `Settings.AddZone`                   | new                                                                                    |
| A zone that is stated with another provider or parent is refused, naming what is stated                   | `Settings.AddZone`                   | new                                                                                    |
| A provider that is replaced still fits every cluster that uses it: zones made by sync, identities granted | `internal/dns`, run for each of them | new                                                                                    |
| A credentials file that another provider uses is not replaced                                             | `Settings.SetProvider`               | new                                                                                    |
| A zone that a cluster, a child zone or `dns.infra.parent` uses is not removed                             | `Settings.RemoveZone`                | new                                                                                    |
| Which settings and credentials a driver takes, their types, and what is missing                           | `internal/dns`, from `describe`      | new                                                                                    |
| A credential is written only encrypted                                                                    | `internal/secrets`                   | stronger                                                                               |

The rules that need a driver stay in `internal/dns`, which imports the facade; the facade can't import it back. `dns.For` already runs them on a cluster with unsaved changes, so `cluster dns add` gets them without a second copy.

### The credentials input

One input, for `dns provider add`, `cluster dns writer add` and `cluster dns add`:

1. **`internal/dns` reads the driver's `version`, then `describe`.** `Open` is split for it, since it asks for `capabilities` before the settings are whole. A driver without ADI 1.2 is refused: the message gives its version and how to pin a newer one. Nothing falls back to a table of names.
2. **The input takes one mapping of names to strings,** from the prompt, a path or `-`. The prompt is hidden, restores the terminal on Ctrl-C, and offers the types of credential when there are several. A field with `multiline` is asked for as the path of a file, and its exact text is kept. A path that was used gets the warning to delete the file.
3. **`internal/dns` checks the mapping:** the fields of exactly one type, with every required one. Without a terminal, all that is missing is in one error. A setting is checked by its `data_type`: `string`, `number` or `multiline-text`. Another type is refused, with the by-hand page named.

`--same-credentials` gives the same check the project's own values. It reads them with the admin's key.

**What a credential never does:**

- **It is in no message.** An unknown name in a file or on stdin is refused without being printed, since a pasted value can parse as a name. The parser's words and sops's are not shown either.
- **It is on disk only encrypted.** Before anything is written, each value is found at its place in the encrypted text and is not the value that was given. Today's check is weaker ([findings](findings.md#in-the-cli)).

### What a command file is left with

- **`cluster dns add`, `remove`, `writer add` and `writer remove` are one flow with a different change in it:** resolve, plan the files that follow, show, ask, check, save. `cluster signal add` and `remove` have that flow (`changeSignals`), so it is taken out of them and shared by all six.
- **`internal/entail` reads the writer file from the texts the plan holds,** not from the disk, so a writer that is not written yet counts. That is three reads in `internal/entail/dns.go`, not the wider change that [was turned down](../cli-project-rules/decisions.md#the-derived-files-are-planned-after-the-secrets-and-the-writes) for `cluster add`.
- **`cluster dns add` saves `autark8s.yaml` first, then the cluster.** A run cut short between the two leaves a zone nobody uses, and one cut short in the cluster's files can leave a writer file without its identity. The same command finishes both, so it needs no undo: it asks for the identity whenever the driver can grant and none is stated, also when the writer file is there.

### `dns provider add`

1. **Refuse what needs no driver:** a bad name, no `mise.lock`, a credentials file of another provider, a file that can't be opened.
2. **Pin, lock and install the driver.** mise edits `mise.toml`.
3. **Ask for the settings, the credentials and, for the first provider, the domain.**
4. **Show and ask, then write** `dns/<name>.sops.yaml`, then `autark8s.yaml`, which makes the provider count.

- **A dry run, a no, Ctrl-C or a failure before step 4 writes** puts `mise.toml` and `mise.lock` back, each only if it is still as the command wrote it. One that changed is left, and named. The driver stays in mise's own folder. After the first write nothing is undone, and the command says to run it again.
- **A built-in driver's pin follows from its name:** the alias to the repository autark8s is pinned from, `version_prefix` `adi/drivers/<driver>/v`, `matching_regex` `^autark8s-dns-<driver>-`, and as `version` the newest release's `<major>.<minor>`. A pin that is there is used as it is.
- **A driver of one's own** is pinned by the adopter first and given with `--image`. The command says which file it runs, and leaves `mise.toml` alone.
- **The domain:** `--infra-zone`, `--infra-parent` and `--set-infra`, or a prompt when the project has no `dns.infra.provider`. Without a terminal and without the flags, `dns.infra` stays as it is and the command names `dns infra set`.

## Iterations

Iterations 1 (`dns infra set`, [#2099](https://github.com/a-h-i/autark8s/pull/2099)) and 2 (`describe`, [#2097](https://github.com/a-h-i/autark8s/pull/2097)) are built. Each one below is one pull request, and corrects the steps of `docs/project/dns.md` that it replaces.

| #   | Iteration                                                                    | Size   | After                                                | Can run beside |
| --- | ---------------------------------------------------------------------------- | ------ | ---------------------------------------------------- | -------------- |
| 3   | `cluster dns writer add`                                                     | large  |                                                      | 5              |
| 4   | `dns provider add`, with the domain                                          | large  | 3, 5                                                 | 6              |
| 5   | `dns zone add`, and `dns infra set --parent`                                 | small  | [#2157](https://github.com/a-h-i/autark8s/pull/2157) | 3              |
| 6   | `cluster dns add`                                                            | medium | 3, 5                                                 | 4              |
| 7   | `cluster dns remove`, `cluster dns writer remove`, `dns zone remove`         | medium | 6                                                    | 9              |
| 8   | The four `list` commands                                                     | small  | 7                                                    | 9              |
| 9   | `cluster add` fills in `--api-hostname`; it and `cluster sync` name commands | small  | 4, 6                                                 | 7, 8           |
| 10  | `docs/project/dns.md` rewritten around the journeys                          | small  | 8, 9                                                 |                |

**v0.3.0 waits for all of them** ([the decision](decisions.md#v030-waits-for-every-iteration)). Side by side they are five steps: 3 with 5, 4 with 6, 7 with 9, 8, then 10. The longest chain is 3, 6, 7, 8, 10, so 3 is the one to start first. 4 waits for 3, since they share the credentials input, and for 5, which brings the domain's parent.

**No remove verb has to come early.** Before a commit, git takes back what an `add` wrote. After it, the edits by hand are today's, and sync refuses the likely mistakes by name: a `dns.writers` entry with no zone, and a listed writer file that is gone. A zone made at a provider is not deleted by any verb.

### 3. `cluster dns writer add`

- **Outcome:** a cluster gets its writer without a key name, a path or a Secret's name to look up.
- **Holds:** the credentials input, `SetWriter`, the shared flow, `--writer`, `--same-credentials`. Replaces `secret new --k8s-secret` and `sops edit` for DNS, and the end-to-end stage's own steps.
- **Shown by:** [its scenarios](iterations/3-cluster-dns-writer-add-scenarios.md).
- **Watch:**
  - The suite's fake driver has no `describe` yet. As it is, it stands for the driver that is too old.
  - A driver built without a version reports `dev`, which `entail` refuses once a writer file exists. Build it with one, as `tests/e2e/full.sh` does.
  - A cluster that has its writer file and gets only `--writer` keeps its credentials, so the advice of sync to add an identity is safe to follow.
  - `writer-grants` decides whether the identity is asked for. The Route 53 line has to say to leave it out for a role.

### 4. `dns provider add`

- **Outcome:** a project gets a provider and its domain with one command.
- **Holds:** the pin and its undo, `SetProvider`, the domain, a driver of one's own.
- **Shown by:** journeys [1](journeys.md#1-new-project-gets-dns-provider--domain) and 2 on a new project.
- **Watch:**
  - `mise config set` needs `--file mise.toml`, and must write `version` first ([findings](findings.md#the-pin)).
  - The environment read before the install does not have the driver on its `PATH`.
  - A provider that exists is replaced whole: an optional value left out is dropped, and the preview shows it. Its settings and image are in the files of each cluster that uses it, so the command ends with the clusters to sync. With another driver it also names the writers to give again, whose files hold the old driver's names.

### 5. `dns zone add`, and `dns infra set --parent`

- **Outcome:** an app zone is stated by a command, and so is the parent that sync makes the domain's zone from.
- **Holds:** `AddZone`, and the parent in `SetInfra`, which iteration 4 uses for `--infra-parent`.
- **Shown by:** a zone, and then the domain, with a parent the project lacks: the preview has both entries, and `cluster sync` makes the zone.
- **Watch:** `dns.infra.parent` comes with [#2157](https://github.com/a-h-i/autark8s/pull/2157), so `--parent` on `dns infra set` waits for its merge. `dns.zones` is for app zones and their parents, and the domain needs no entry there.

### 6. `cluster dns add`

- **Outcome:** a cluster gets an app zone, and what it lacks for it, with one command.
- **Holds:** `AddAppZone`, and the parts of 3 and 5 joined.
- **Shown by:** journeys 3 to 6.
- **Watch:** a writer that exists is not asked for again. `--credentials` replaces it. A project without the provider is refused before any question, with the `dns provider add` command.

### 7 to 10

- **7. The remove verbs:** a zone leaves a cluster and the project, and the command says what stays at the provider. `cluster dns remove` names `cluster dns writer remove`, so both are in one pull request. An identity is taken out with its writer, then the writer is added again without one. Watch: with no provider left, `entail` drops the `external-dns` namespace while a kept writer file is still listed there. It keeps the namespace for the TSIG file only ([findings](findings.md#in-the-cli)).
- **8. The `list` commands:** what the project and its clusters have, with no secret decrypted and no provider reached.
- **9. The notices:** `cluster add` and `cluster sync` name the command to type next, not the file that is missing.
- **10. The page:** journeys first, the files by hand after, for a driver that can't describe itself.

**Left out:** removing a provider, ACME issuers (#1676), raising a driver's pin in `autark8s update`, deleting anything at a provider.

## Before v0.3.0

1. **The four driver releases.** The notes are merged ([#2161](https://github.com/a-h-i/autark8s/pull/2161)): azure, google and route53 0.3.0, rfc2136 0.2.0. Each driver's `adi-live-<driver>` run on the commit is green. **Owner only:** the four signed tags.
2. **A day passes.** mise does not take a younger release, so until then `dns provider add` would pin the old driver and refuse it. The tags can go before any iteration is built.
3. **The reference project's driver pin and lock are raised,** and iteration 4 is walked by hand on the published drivers.
4. **[#2156](https://github.com/a-h-i/autark8s/pull/2156) and [#2157](https://github.com/a-h-i/autark8s/pull/2157) are built apart from this plan.** Iteration 5 waits for the second, which brings `dns.infra.parent`.

## Proof

- **Each iteration's scenarios are Go tests of the command,** with the real sops, a throwaway key and made-up values, on the suite's fake driver.
- **Credentials:** a rule that leaves one readable is refused, also when the value starts with `ENC[`. A value pasted as a name, broken YAML and a failing sops print none of the input. A Google key is the same string from a file, stdin and the prompt.
- **`dns provider add`, offline in CI,** with a fake mise only for `latest`, `lock` and `install`: a dry run and a cancel leave the two mise files as they were, also with one edited meanwhile; a run after a failed last save succeeds; a driver of one's own, without the driver and without `--image`.
- **In rootless podman, in a real terminal:** what is typed is not echoed, and after Ctrl-C the terminal echoes again. No test of the command shows either.
- **On the dev platform:** the end-to-end stage makes its writer with `cluster dns writer add`, and the cluster writes a name.
- **Nothing runs against a real provider by hand.** Only the drivers' live workflows reach one, in their sandbox accounts.

## Left to the builder

- The names of the change types, and how the shared flow takes its change.
- The words of the prompts and messages, but for what this page and the journeys say they hold.
