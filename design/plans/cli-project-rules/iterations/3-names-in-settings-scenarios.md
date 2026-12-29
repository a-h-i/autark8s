Status: draft

# Cluster names in `autark8s.yaml`: scenarios

Iteration 3 of [the plan](../design.md#the-iterations), for [#1779](https://github.com/a-h-i/autark8s/issues/1779). Two places in `autark8s.yaml` hold a cluster's name: `observability.ingest.cluster` and the keys of `clusters`. Both get [the name rule](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches) of iteration 1. Lines are at `bb838245`.

**One question is open:** [what `check` prints](#open-question).

## What is wrong today

Each row was run on `main`, with the built CLI on a throwaway copy of `examples/reference`, `observability set` always without `--apply`.

| `autark8s.yaml` holds                 | Command                                              | What happens                                                                                                         |
| ------------------------------------- | ---------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| the reference project's own ingest    | `observability set --cluster 1ci`                    | Taken: `it would send it to: https://1ci.infra.example.com, the cluster 1ci`                                         |
| `observability.ingest.cluster: 1ci`   | `cluster sync ci --files-only`                       | Writes files for it, and advises ``add it with `autark8s cluster add 1ci` ``                                         |
| the same                              | `cluster add 1ci`, as advised                        | Refused: `"1ci" is not a cluster's name: ...`                                                                        |
| the same                              | `check --only topology-schema`                       | Passes                                                                                                               |
| `observability.ingest.cluster: Mon_1` | `observability set --cluster observability`, `unset` | Both refused for `Mon_1`, the name they would replace. Only a hand edit helps, and the message does not say so       |
| the same                              | `cluster sync ci --files-only`                       | Refused: `autark8s.yaml: observability.ingest.cluster: "Mon_1" is not a cluster's name`. It gives no rule or way out |
| `clusters.1ci`                        | `check --only topology-schema`                       | Passes. `clusters.Ci` is refused                                                                                     |

**Who can have such a name:** v0.2.5 takes `observability set --cluster 1ci`, and its `cluster add` refuses `1ci`. So an ingest called `1ci` is a cluster that was never made, or one whose files were written by hand.

## What it prints

A name given to `set`, in the words of iteration 1:

```text
autark8s: "1ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter
```

A cluster's name that can't start a host name, such as `mon-` or one of 64 letters. Today `set` says that it is not a cluster's name, which it is:

```text
autark8s: "mon-" can't be the ingest: its address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit
```

A name that is in the file already, to every command that reads the ingest but `set` and `unset`. It is one line:

```text
autark8s: autark8s.yaml: observability.ingest.cluster: "1ci" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter; name another with `autark8s observability set --cluster <name>`, or drop the ingest with `autark8s observability unset`
```

`mon-` in the file gets its own reason between the same start and the same end.

`check`, if the recommendation of [the open question](#open-question) is taken:

```text
topology-schema:
  autark8s.yaml:
    - at '/clusters': additional properties '1ci' not allowed
    - at '/observability/ingest/cluster': failed pattern validation
```

## Scenarios

**1. `observability set` takes only a name a cluster can have**

- **Resolves:** I don't point my telemetry at a cluster that `cluster add` then refuses to make.
- **Given** any project
- **When** I run `autark8s observability set --cluster 1ci`
- **Then** it is refused with [the text above](#what-it-prints), and nothing changes
- **And** a good name of a cluster the project does not have yet is taken, as today
- **Test:** unit, in `project`, pure: `Ingest.Check` with `1ci`, `Mon_1`, `mon-` and 64 letters, comparing the whole message, and with `mon`, which passes. Red today for all four refusals.

**2. A bad name in the file is refused with the way out**

- **Resolves:** the command that stops tells me the command that gets me going again.
- **Given** an `autark8s.yaml` with `observability.ingest.cluster: 1ci`
- **When** I run a command that needs the ingest, such as `autark8s cluster sync ci`
- **Then** it is refused with [the text above](#what-it-prints), and nothing is written
- **Test:** unit, in `project`, pure: `ParseIngest` with the section in, for `1ci` and `mon-`, comparing the whole message. Red today.

**3. `observability set` and `unset` get past the bad name**

- **Resolves:** the way out works, also for `Mon_1`, where today both commands are refused for the name I came to replace.
- **Given** the same file, with `1ci` or `Mon_1`
- **When** I run `autark8s observability set --cluster mon`, or `autark8s observability unset`
- **Then** it shows the old name as where the telemetry goes now, and goes on as for any other ingest
- **Test:** unit, in `project`, pure: the narrower read of the section gives `1ci` and `Mon_1` as they stand. It still refuses `cluster: 7`, `ingest: {}` and `url: http://x.example.com`, with today's messages. Red today for `Mon_1`.
- **What the test can't show:** that the command uses this read. It is one call (E3), which the build review reads, and the rows above for `set` and `unset` are run again with the built CLI, without `--apply`.
- `unset` is still refused while a cluster runs LGTM or adds to Alloy. That is today's rule and has its tests.

**4. `check` refuses what the commands refuse**

- **Resolves:** I find a bad name in CI, not when a sync stops.
- **Given** an `autark8s.yaml` with `1ci` as the ingest's cluster, or as a key of `clusters`
- **When** I run `autark8s check`
- **Then** `topology-schema` fails and names the place
- **Test:** unit, in `topology`, pure: `TestTheNameRuleAndTheSchemasAgree` runs its names through these two places of the project schema too. The keys of `clusters` give the same answers as a cluster file's `name`. The ingest differs for `a-` and the name of 70 letters, which it refuses. Red today for `1ci` in both places.

## Open question

**What does `check` print for a bad name in `autark8s.yaml`?** Call 11 of [the design](../design.md#calls-made-without-the-maintainer) wants the key, the rule and the way out in the message. `check` reads the file through its schema, which gives the place alone.

- **A. The schema's own line, as above (recommended).** It costs two patterns in the schema.
  - For the ingest, `cluster-files` prints the full message of scenario 2 in the same run, once for each cluster. This was run on a trial build.
  - For `clusters.1ci`, the line names the key. `cluster add` never wrote such a key, so it was typed by hand. If that cluster has a topology file, `check` gives the rule for that file already.
- **B. The rule in words, in `topology-schema` too:** `autark8s.yaml: clusters.1ci: "1ci" is not a cluster's name: ...`, and the same for the ingest. It costs a second reading of the settings in `topology`, beside the schema, and a test of its own.
- **What B gains:** the rule for a project with a bad ingest and no cluster yet, and for a stray key typed by hand.

## The entry points

Paths are below `cli/internal/`, and `cmd/` is `cli/autark8s/cmd/`.

| #   | Place                                                     | What changes                                                                                                              | Scenario |
| --- | --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- | -------- |
| E1  | `project/ingest.go:55` `Ingest.Check`                     | Asks `topology.CheckName`, then `dnsLabel`, each with its words. `set` calls it (`cmd/observability/observability.go:56`) | 1        |
| E2  | `project/ingest.go:107`, `:139` `ParseIngest`             | Adds the place and the way out. A second read, by its own name, leaves the cluster's name unjudged                        | 2, 3     |
| E3  | `cmd/observability/observability.go:103`                  | `change` reads the old ingest with that second read                                                                       | 3        |
| E4  | `cmd/observability/observability.go:226` `describe`       | The old name and address go through `topology.Printable`: they are no longer known to be safe for a terminal              | 3        |
| E5  | `check/home/share/schemas/project.schema.json:21`, `:190` | `^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$` for the ingest, `^[a-z][a-z0-9-]*$` for the keys                                      | 4        |
| E6  | `docs/project/settings.md:87`, `:121`                     | What each name may be                                                                                                     |          |

**Get scenario 2 with no change of their own:**

- `cluster sync`, `cluster signal add` and `remove` (`entail/entail.go:153`, `:171`), and `cluster signal` itself (`cmd/cluster/signal.go:104`, `:223`)
- `cluster add` (`cmd/cluster/add.go:69`, `project/clusteradd.go:152`)
- `cluster component add <cluster> app:lgtm` (`entail/passwords.go:232`, `project/component.go:151`)
- `host add`, `host install` and `host configure` (`project/hostspassword.go:36`), and the inventory of every host play (`ansible/inventory.go:180`)

**For the builder to know:**

- **One test has to change:** `TestAnIngestThatReadsAsAnotherTypeIsWrittenAsText` (`project/ingest_test.go:166`) uses `7` and `1e3` as names, which are refused now. `true` and `null` keep what it is for.
- **When it is built,** the first row of [the repairs](../design.md#repairs-land-with-the-refusal) and iteration 3 leave the plan for [the project model](../../../the-project-model.md#names-of-clusters-hosts-and-vswitches).

## The release note

One note, `Changed`, area `cli`. **No adopter must act by hand on a cluster or a project's layout:** one command replaces the name.

> **A cluster's name in `autark8s.yaml` follows the same rule as everywhere else.**
>
> `observability set --cluster` refuses a name that no cluster can have, such as `1ci`. Where `observability.ingest.cluster` holds one already, the commands that read the ingest stop and say how to replace it, and `autark8s check` refuses it, as it does such a key under `clusters`.
>
> **What to do:** if `autark8s check` names `observability.ingest.cluster`, run `autark8s observability set` with the ingest you want.

- **A cluster that runs as `1ci`** was made by hand. The breaking note of iteration 1, `one-name-rule.yaml`, covers it: stay on the release you have, and move to a cluster with an allowed name. Neither note is released yet. If iteration 1 ships first, this has to be looked at again.

## Settled by the specifier

- **A bad key under `clusters` stops no command, only `check`.** `secret sync` and the `admin` commands go on. A refusal there would stop someone who is taking an admin's access away, for a key that harms nothing. Iteration 4 decides what the section stops.
- **A bad `url` in the file still stops `set` and `unset`,** as today. The narrower read is for the cluster's name. The commands print the old address, and a refused one could hold a password.
- **`set` takes `hosts`, `autark8s` and the nine names YAML can misread,** which `cluster add` refuses at creation only. `set` can't refuse them outright, because a cluster may have such a name already. Telling the two apart is a rule more, for names nobody has asked for.
- **`update` gets no lenient read.** The one step that reads the ingest is that of v0.2.4 (`update/snapshot.go:75`), and v0.2.3's schema has no `ingest`. So no project that passes `check` meets it with a bad name.
- **No live run.** Everything new is computed by our own code, and the tests run that code.

## Found, not in this iteration

- **`cluster-files` prints one refusal of the settings once per cluster:** three times in the reference project. Iteration 4 has it [in its first slice](../design.md#what-it-prints).
