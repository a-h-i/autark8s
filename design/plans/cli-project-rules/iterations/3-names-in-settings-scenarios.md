Status: approved 2026-12-29 (the lead, under the maintainer's delegation for the iterations of this plan, after two rounds of independent review)

# Cluster names in `autark8s.yaml`: scenarios

Iteration 3 of [the plan](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779). Two places in `autark8s.yaml` hold a cluster's name: `observability.ingest.cluster` and the keys of `clusters`. Both get [the name rule](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches) of iteration 1. Lines are at `bb838245`.

No question is open. [What `check` prints](#settled-by-the-lead) and [where the adopter's action goes](#the-release-note) are the lead's calls, for the maintainer to see at the outcome. The rest is [settled by the specifier](#settled-by-the-specifier).

## What is wrong today

Each row was run on `main`: the last with the update step's own test fixture, the others with the built CLI on a throwaway copy of `examples/reference`, `observability set` always without `--apply`.

| `autark8s.yaml` holds                                                               | Command                                                               | What happens                                                                                                         |
| ----------------------------------------------------------------------------------- | --------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| the reference project's own ingest                                                  | `observability set --cluster 1ci`                                     | Taken: `it would send it to: https://1ci.infra.example.com, the cluster 1ci`                                         |
| `observability.ingest.cluster: 1ci`                                                 | `cluster sync ci --files-only`                                        | Writes files for it, and advises ``add it with `autark8s cluster add 1ci` ``                                         |
| the same                                                                            | `cluster add 1ci`, as advised, with [its flags](#the-advised-command) | Refused: `"1ci" is not a cluster's name: ...`                                                                        |
| the same                                                                            | `check --only topology-schema`                                        | Passes                                                                                                               |
| `observability.ingest.cluster: Mon_1`                                               | `observability set --cluster observability`, `unset`                  | Both refused for `Mon_1`, the name they would replace. Only a hand edit helps, and the message does not say so       |
| the same                                                                            | `cluster sync ci --files-only`                                        | Refused: `autark8s.yaml: observability.ingest.cluster: "Mon_1" is not a cluster's name`. It gives no rule or way out |
| `clusters.1ci`                                                                      | `check --only topology-schema`                                        | Passes. `clusters.Ci` is refused                                                                                     |
| no ingest, in a project of v0.2.3 where the cluster `mon-` has Alloy's local writer | the step of `autark8s update` to v0.2.4                               | Succeeds and writes `cluster: mon-`. The next read refuses it: `"mon-" is not a cluster's name`                      |

**Who can have such a name:** v0.2.5 takes `observability set --cluster 1ci`, and its `cluster add` refuses `1ci`. So an ingest called `1ci` is a cluster that was never made, or one whose files were written by hand.

### The advised command

Without `--host` and `--api-hostname` it stops at those. This gives the line in the table, before it makes a secret (`--modules` and `--tag` are for a development build):

```sh
autark8s cluster add 1ci --host xeon-w2145 --api-hostname k8s.1ci.infra.example.com \
  --modules ./tofu --tag v0.2.5
```

## What it prints

A trial build of this iteration, which is not in the pull request, printed these lines, with two exceptions. The way out at the end of the lines for a name in the file was reworded after it, and no build has printed the stop of `update`.

**A name given to `observability set`,** in the words of iteration 1:

```text
autark8s: "1ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter
```

**A cluster's name that can't be part of a host name,** such as `mon-` or one of 64 letters, is refused with or without `--url`, as today. Today's words say that it is not a cluster's name, which it is:

```text
autark8s: "mon-" can't be the ingest: its default address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit
```

**A name that is in the file already,** to every command that reads the ingest but `observability set` and `unset`. Each is one line:

```text
autark8s: autark8s.yaml: observability.ingest.cluster: "1ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter; name another with `autark8s observability set --cluster <name> [--url <url>]`, or, if no cluster needs Alloy or LGTM, drop the ingest with `autark8s observability unset`
```

```text
autark8s: autark8s.yaml: observability.ingest.cluster: "mon-" can't be the ingest: its default address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit; name another with `autark8s observability set --cluster <name> [--url <url>]`, or, if no cluster needs Alloy or LGTM, drop the ingest with `autark8s observability unset`
```

`set` states the whole ingest, so a `url` that is left out is lost. `[--url <url>]` is the hint in the line. The sentence "To keep an explicit ingest URL, pass it again with `--url <url>`." is in the docs (E9) and the release note.

**`check`,** here with both faults and an unrelated one:

```text
topology-schema:
  autark8s.yaml:
    - at '/dns/infra': additional properties 'colour' not allowed
    - clusters.1ci: "1ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter; if this is a stray key and no cluster runs under it, correct or remove it by hand
    - observability.ingest.cluster: "1ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter; name another with `autark8s observability set --cluster <name> [--url <url>]`, or, if no cluster needs Alloy or LGTM, drop the ingest with `autark8s observability unset`
```

**`update`,** where it would have to name `mon-` itself. The address is the one the project sends to today, when that is known and passes the check of `url`. Otherwise the line has `https://<host>` in its place, and never the unchecked text:

```text
  autark8s.yaml: the cluster mon- has Alloy's local writer, and "mon-" can't be the ingest: its default address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit: state where the telemetry goes, as `observability: {ingest: {url: https://observability.infra.example.com}}`
```

## Scenarios

**1. `observability set` takes only a name a cluster can have**

- **Resolves:** I don't point my telemetry at a cluster whose name breaks the grammar, so that no `cluster add` can ever make it.
- **Given** any project
- **When** I run `autark8s observability set --cluster 1ci`
- **Then** it is refused with [the text above](#what-it-prints), and nothing changes
- **And** a good name of a cluster the project does not have yet is taken, as today
- **Test:** unit, in `project`, pure: `Ingest.Check`, comparing the whole message for `1ci`, `Mon_1`, `mon-` and 64 letters, and for `mon-` with a `url`. `mon` and 63 letters pass. Red today for every refusal.

**2. A bad name in the file is refused with the way out**

- **Resolves:** the command that stops tells me the command that gets me going again.
- **Given** an `autark8s.yaml` with `observability.ingest.cluster: 1ci`
- **When** I run a command that needs the ingest, such as `autark8s cluster sync ci`
- **Then** it is refused with [the text above](#what-it-prints), and nothing is written
- **Test:** unit, in `project`: `ReadIngest` on an `autark8s.yaml` with `1ci`, and one with `mon-`, comparing the whole message from `autark8s.yaml:` on. Red today. The CLI adds `autark8s: ` to every error.

**3. `observability set` and `unset` get past the bad name**

- **Resolves:** the way out works, also for `Mon_1`, where today both commands are refused for the name I came to replace.
- **Given** the same file, with `1ci` or `Mon_1`
- **When** I run `autark8s observability set --cluster mon`, or `autark8s observability unset`
- **Then** the old name does not stop it. On a project where no cluster runs LGTM or adds to Alloy, what `unset` shows begins with:

  ```text
  the project sends its telemetry to: https://Mon_1.infra.example.com, the cluster Mon_1
  it would send it to:                 nowhere
  would change autark8s.yaml
  ```

- **And** `unset` on the reference project still stops, now for the right reason and before any preview:

  ```text
  autark8s: the project would have no observability.ingest:
    the cluster ci adds to Alloy, and it would run none: take alloy-metrics-drop out of kubernetes/ci/controllers/kustomization.yaml first
    the cluster observability runs LGTM, whose listener and certificate take the ingest's name: take lgtm out of kubernetes/observability/apps/kustomization.yaml first
  nothing changed
  ```

- **And** only the old cluster's name is let past. `observability set --cluster 2ci` on the same file is refused for `2ci`, and a bad `--url`, a bad `url` in the file and a project that has not moved from `base_remote_url` are refused as today
- **Test:** the two commands, without `--apply`, on a folder that holds only an `autark8s.yaml` with `dns.infra.zone` and the ingest. It needs no tool, stub, fixture or secret, and ran in 12 ms on the trial build. Each case compares the whole error, or the first three lines:
  - `Mon_1` with `unset`, and with `set --url https://x.example.com`: both go on. Red today, and red again if the call is dropped.
  - `Mon_1` with `set --cluster 2ci`: refused for `2ci`. Red today, and red if the new value is let past.
  - `1ci` with `base_remote_url` beside the ingest, and with `url: http://x.example.com` in it, both with `unset`: refused as today. Green today, they guard the two checks.
- The stop on the reference project has its tests today. It is run once more with the built CLI.

**4. `check` refuses what the commands refuse**

- **Resolves:** I find a bad name in CI, not when a sync stops.
- **Given** an `autark8s.yaml` with `1ci` as the ingest's cluster, or as a key of `clusters`
- **When** I run `autark8s check`
- **Then** `topology-schema` fails with [the text above](#what-it-prints): one line for each bad name, with the place, the rule and the way out
- **Test:** unit, in `topology`, pure, two of them:
  - **The names:** `TestTheNameRuleAndTheSchemasAgree` runs its names through both places of the project schema, each alone in an otherwise valid file, the key as `<name>: {}`. The keys of `clusters` give the same answers as a cluster file's `name`. The ingest differs for `a-` and the name of 70 letters, which it refuses, and takes 63 letters and not 64. Red today for `1ci` in both places.
  - **The words:** `Validate` of `autark8s.yaml` with the key alone, the ingest alone, and both beside an unrelated fault, comparing the whole text. Red today. A name such as `1 ci` is shown as `<key>`, in the place and in the quoted reason, and the name itself is nowhere in the text.

**5. `update` does not write an ingest that can't be one**

- **Resolves:** the update stops where I can still say what I want, and not at the first command after it.
- **Given** a project of v0.2.3 that states no ingest, whose cluster `mon-` has Alloy's local writer
- **When** I run `autark8s update`, and it reaches v0.2.4
- **Then** it stops with [the text above](#what-it-prints), and `autark8s.yaml` is as it was when the step began
- **And** once I have stated the ingest as it says, `autark8s update --continue` goes on, and leaves the `controllers/kustomization.yaml` of `mon-` as it is
- **Test:** two, both red today:
  - unit, in `project`: `SetIngest` with `mon-` is refused and leaves the file's bytes as they were.
  - the step, in `update`, on the fixture its tests have (`v023Project`): the whole stop, no changed file named, the settings as they were when it began. Then `Continue` with the stated `url`: it finishes, and the `controllers/kustomization.yaml` of `mon-` has the same bytes. A second case has a `base_remote_url` that fails the check: the stop has the placeholder, and not that text.
- **How it was found:** the reviewer traced it in the source. It was then run on that fixture: `main` writes `mon-`, and the trial build refuses it with the settings unchanged. With the `url` stated by hand, the step finishes.

## The entry points

Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

| #   | Place                                                     | What changes                                                                                                                                                                                                                       | Scenario |
| --- | --------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| E1  | `project/ingest.go:54` `Ingest.Check`                     | Asks `topology.CheckName`, then `dnsLabel`, each with its words. `set` calls it (`cmd/observability/observability.go:56`)                                                                                                          | 1        |
| E2  | `project/ingest.go:107`, `:139` `ParseIngest`             | Adds the place and the way out. A second read, by its own name, leaves only the cluster's name unjudged, and keeps the check of the `url` and `checkMoved` (`:143`)                                                                | 2, 3     |
| E3  | `cmd/observability/observability.go:103`                  | `change` reads `from`, and nothing else, with that second read                                                                                                                                                                     | 3        |
| E4  | `cmd/observability/observability.go:226` `describe`       | The old name and address go through `topology.Printable`: they are no longer known to be safe for a terminal                                                                                                                       | 3        |
| E5  | `check/home/share/schemas/project.schema.json:21`, `:190` | `^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$` for the ingest, `^[a-z][a-z0-9-]*$` for the keys                                                                                                                                               | 4        |
| E6  | `topology/validation.go:113`, `:121` `validate`           | For `autark8s.yaml`, the bad names come from the value it has decoded already, in place of the schema's own lines for them. No second read or decode. `field` (`:179`) still hides what is no plain name, in the quoted reason too | 4        |
| E7  | `project/ingest.go:195` `SetIngest`                       | Asks `Ingest.Check` before it edits                                                                                                                                                                                                | 5        |
| E8  | `update/observability_ingest.go:121`                      | Returns a refusal of `Ingest.Check` as a `Stop`, as `:108` does. Any other failure, such as a file that can't be written, stays an error. It names `autark8s.yaml` as changed only once it is                                      | 5        |
| E9  | `docs/project/settings.md:87`, `:121`                     | What each name may be, and the sentence on keeping a `url`                                                                                                                                                                         |          |

**Get scenario 2 with no change of their own:**

- `cluster sync`, `cluster signal add` and `remove` (`entail/entail.go:153`, `:171`), and `cluster signal` itself (`cmd/cluster/signal.go:104`, `:223`)
- `cluster add` (`cmd/cluster/add.go:69`, `project/clusteradd.go:152`)
- `cluster component add <cluster> app:lgtm` (`entail/passwords.go:232`, `project/component.go:151`)
- `host add`, `host install` and `host configure` (`project/hostspassword.go:36`), and the inventory of every host play (`ansible/inventory.go:180`)

**For the builder to know:**

- **`topology` needs the words of the ingest's rule too,** for `check`, and can't import `project`. So the rule, its words and the way out sit in `topology`, once, and `project` asks for them.
- **The step of `update` keeps the strict read** (`update/observability_ingest.go:106`).
- **One test has to change:** `TestAnIngestThatReadsAsAnotherTypeIsWrittenAsText` (`project/ingest_test.go:166`) uses `7` and `1e3` as names, which are refused now. `true` and `null` keep what it is for.
- **When it is built,** the first row of [the repairs](../design.md#repairs-land-with-the-refusal) and iteration 3 leave the plan for [the project model](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches).

## The release note

**An adopter with such a name must act,** so it is breaking. The action goes into the breaking note of iteration 1, `docs/releases/unreleased/one-name-rule.yaml`, and there is no second note. This is the lead's call, for the maintainer to see at the outcome. The builder adds it with the change, because a note must not promise what is not built.

- **Who:** an ingest called `1ci`, which one command replaces, and a key such as `clusters.1ci`, which a person edits. `check` passes both today.
- **Before updating, `check` does not show either.** So the action says where to look.

Added to the body:

> The same rule holds where `autark8s.yaml` names a cluster: `observability.ingest.cluster` and the keys under `clusters`. A bad name such as `1ci` in either now fails `autark8s check`, and one in the ingest also stops the commands that read it, such as every `cluster sync`. `autark8s update` stops where it would have to make a cluster the ingest whose name can't be part of a host name, such as `mon-`, and says what to state.

Added to the action:

> Then look in `autark8s.yaml`, where the release you have may accept such names. Replace a bad `observability.ingest.cluster` with `autark8s observability set --cluster <name>`. To keep an explicit ingest URL, pass it again with `--url <url>`. If no cluster needs Alloy or LGTM, you can drop the ingest with `autark8s observability unset` instead. Both ask before they write, and need `--apply` outside a terminal. A release that refuses the old name already, such as `Mon_1`, refuses both commands too: correct the name by hand, or run them once you have the new CLI. Correct or remove a bad key under `clusters` by hand, but only if it is a stray key and no cluster runs under it. If one does, don't rename the key alone: its secrets would lose their rule in `.sops.yaml`.

- **If iteration 1 ships first,** this needs a breaking note of its own.

## Settled by the lead

- **`check` gives the key, the rule and the way out in `topology-schema`** (2026-12-29), under call 11 of [the design](../design.md#calls-made-without-the-maintainer).
  - **Rejected:** the schema's own lines, `at '/clusters': additional properties '1ci' not allowed` and `at '/observability/ingest/cluster': failed pattern validation`. They cost only two patterns, and give neither the rule nor the way out.
- **The line for a key says "if this is a stray key and no cluster runs under it".** The reviewer proposed "correct the key under clusters in autark8s.yaml by hand". Renaming the key `ci` alone was run on the copy: `secret sync` then finds no rule for three of the cluster's secrets.

## Settled by the specifier

- **A bad key under `clusters` stops no command, only `check`.** `secret sync` and the `admin` commands go on. A refusal there would stop someone who is taking an admin's access away, for a key that harms nothing. Iteration 4 decides what the section stops.
- **A bad `url` in the file still stops `set` and `unset`,** as today. The narrower read is for the cluster's name. The commands print the old address, and a refused one could hold a password.
- **`set` takes `hosts`, `autark8s` and the nine names YAML can misread,** which `cluster add` refuses at creation only. `set` can't refuse them outright, because a cluster may have such a name already. Telling the two apart is a rule more, for names nobody has asked for.
- **`update` gets no lenient read.** It writes no old name back, and v0.2.3's schema has no `ingest`, so only the name it finds itself can be bad (scenario 5).
- **No live run.** Everything new is computed by our own code, and the tests run that code.

## Found, not in this iteration

- **`cluster-files` prints one refusal of the settings once per cluster:** three times in the reference project. Iteration 4 has it [in its first slice](../design.md#what-it-prints).
