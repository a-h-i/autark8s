Status: approved 2027-01-01

# Retention by command: scenarios

Iteration 12 of [the plan](../design.md#12-retention-by-command). ★ marks the critical scenarios, to be read one by one: a mistake there deletes telemetry that was to be kept.

- **`mon`** is the cluster the project's ingest names, and runs LGTM. `prod` and `dev` are other clusters that send to it. The tenants are `mon`, `prod`, `dev` and `hosts`.
- **`set`** is short for `autark8s observability retention set`, and so are `unset` and `list`.
- **In force** is what Mimir, Loki and Tempo run with once Flux has applied the project's files.
- Where a scenario does not say otherwise, the command is run with `--apply`.

## Scenarios

**★ 1. A period is in force for whom I set it**

- **Given** a project that states no period
- **When** I run a command of the table, and no sync after it
- **Then** the period is in force for whom the table says, and every other period is as before
- **And** `autark8s check` passes, `autark8s.yaml` keeps its comments, and no file changes but the one that states the period and the derived files of `mon`'s LGTM

| The command                                                                      | In force for                     |
| -------------------------------------------------------------------------------- | -------------------------------- |
| `set clusters metrics=60d traces=4w`                                             | every cluster, and not the hosts |
| `set hosts logs=2y`                                                              | the hosts                        |
| `set dev logs=48h`                                                               | `dev`                            |
| `set dev logs=90d`, after other ones                                             | `dev`, whose other periods stay  |
| `set dev logs=60d`, with `prod` named as the ingest and `mon` still running LGTM | `dev`, in `mon`'s LGTM too       |

- **When** I run `set prod logs=30d`, which it has anyway, and then `set clusters logs=60d`
- **Then** `prod` still keeps its logs 30 days

**★ 2. A period I take out falls back to the next one**

- **Given** the project states 60 days of logs for the clusters, and `prod` states 90 for itself, and 30 days of traces
- **When** I run `unset prod logs`
- **Then** `prod` keeps its logs 60 days, as the project says, and its traces 30
- **When** I run `unset clusters logs`
- **Then** every cluster keeps its logs 30 days, as the platform says
- **When** I take out the last periods, the hosts' too
- **Then** every period is the platform's, and `autark8s check` passes

**★ 3. A period that becomes shorter gets its line, and is not refused**

- **Given** `dev` states 60 days of logs for itself
- **When** I run a command of the table
- **Then** it first names each tenant of the table with the signal and both periods, and says that older data is deleted. It gives no other tenant such a line
- **And** in a terminal that comes before its one question, without `--apply` it is shown too, and with a yes or `--apply` the new period is in force

| The command            | It names                            |
| ---------------------- | ----------------------------------- |
| `set clusters logs=7d` | `mon` and `prod`, from 30 days to 7 |
| `set prod logs=7d`     | `prod`, from 30 days to 7           |
| `unset dev logs`       | `dev`, from 60 days to 30           |

**4. Nothing is written without a yes**

- **Given** periods for the clusters and for `prod`
- **When** I run `set` or `unset` for either, and answer no, or run it outside a terminal without `--apply`
- **Then** it names the files it would change, and no file changes

**5. What can't be is refused whole**

- **When** I run a command of the table
- **Then** it is refused, names what the table says, and no file changes, also where another period of the same command could be set

| The command                                                   | The refusal names                                |
| ------------------------------------------------------------- | ------------------------------------------------ |
| `set clusters logs=12h`, and the same for `hosts` and `dev`   | the period, and `24h`                            |
| `set clusters logs=forever`, `set dev logs=1.5d`              | the period, and that it has to be a duration     |
| `set dev metrics=60d logs=12h`                                | `logs` and its period                            |
| `set hosts traces=30d`                                        | the hosts and `traces`                           |
| `set prdo logs=60d`, `unset prdo logs`                        | `clusters`, `hosts` and the project's clusters   |
| `set clusters profiles=60d`, `unset dev profiles`             | the four signals                                 |
| `set dev audit=2y`, beside my own patch of Loki's audit rules | my patch and `dev`, as `cluster sync` does       |
| `cluster add clusters`                                        | the name, which `retention` uses for all of them |

**6. `list` shows every tenant's periods, and who states each**

- **Given** the project states 60 days of metrics for the clusters and 90 days of logs for the hosts, and `prod` states 7 days of logs, and the year of audit it has anyway
- **When** I run `list`
- **Then** each tenant is shown as in the table, and no file changes

| Tenant       | Metrics          | Logs              | Traces            | Audit            |
| ------------ | ---------------- | ----------------- | ----------------- | ---------------- |
| `mon`, `dev` | 60 days, project | 30 days, platform | 14 days, platform | 1 year, platform |
| `prod`       | 60 days, project | 7 days, cluster   | 14 days, platform | 1 year, cluster  |
| `hosts`      | 1 year, platform | 90 days, project  | none              | 1 year, platform |

- **When** I run `list prod` or `list hosts`
- **Then** only that tenant is shown
- **When** I run `list prdo`
- **Then** it is refused, and names the hosts and the project's clusters

**7. Where no cluster runs LGTM, the period is stated and has no effect yet**

- **Given** a project without an ingest, with one outside the project, or whose LGTM still waits for its files to be filled in
- **When** I run `set clusters logs=7d` or `set prod logs=7d`
- **Then** the project states the period and no other file changes
- **And** the command says that no cluster runs LGTM, so it has no effect, and does not speak of deleting

## Not covered, and why

- **How a stated period reaches each store,** audit's own period, spelling in hours or weeks, and a person's own patch that wins: held for `cluster sync` by `cli/tests/ingest/retention_acceptance_test.go`. One refusal beside such a patch is in scenario 5, since the command must not leave the setting written when the files can't follow.
- **A longer period that gets no line:** held there too.
- **A period that was stated before LGTM came:** held by `cli/tests/ingest/lgtm_acceptance_test.go`.
- **The words of the lines,** the help and what the shell completes: the builder's.

## Choices

The design left these open. The maintainer took every recommendation on 2027-01-01. The tests hold 1 to 4; 5 to 10 have no test, and get one in the scenario named if the answer should be held.

1. **What the files get beside the setting.** Recommended: the derived files of each LGTM, and nothing else a sync would bring, such as a password.
2. **A period that `cluster sync` would refuse beside a person's own patch.** Recommended: refused before the setting is written. Otherwise the project is left with a period that stops every later sync.
3. **The form of `list`.** Recommended: a tenant's lines start with its name, each period stands behind its signal, and the source is one word: `cluster`, `project` or `platform`. The test reads this form, so a table with a column for each signal would need another test.
4. **An unknown signal given to `unset`.** Recommended: refused, as for `set`, and not passed over as not stated.
5. **What `list clusters` shows,** since `clusters` is a scope and no tenant (scenario 6). Recommended: a row `clusters`, in the full list too: the periods of every tenant without its own. A writer from another project has those, and no other row shows them.
6. **A cluster that is named `clusters` already** (scenario 5). Recommended: only `cluster add` refuses the name, as for the other names no new cluster gets. In `retention` the word always means all clusters, and that cluster's own period stays an edit.
7. **A period that is stated already, or one to take out that is not stated** (scenario 4). Recommended: it is named and left, without an error, as `cluster signal` does.
8. **What `unset` leaves of an empty section** (scenario 2). Recommended: nothing. `retention`, and `telemetry` where it held nothing else, go with the last period.
9. **A person's own patch of a store, and a period not synced yet, in `list`** (scenario 6). Recommended: `list` shows what the project states, and its help says that an own patch wins. `autark8s check` names files that are behind.
10. **`list` where no cluster runs LGTM** (scenario 7). Recommended: it lists the periods, says that they have no effect yet, and does not fail.

## Shown at acceptance

**Live, in the `full` stage** (`tests/e2e/run full`). Its step `retention` asks each store through its own API how long it keeps every tenant's signals, before and after a change. Today that change is two edits of YAML and a sync (`tests/e2e/full.sh:841`). They become:

```sh
autark8s observability retention set clusters metrics=40d logs=5w audit=2y traces=4w --apply
autark8s observability retention set hosts logs=100d --apply
autark8s observability retention set small metrics=45d logs=48h audit=400d traces=3d --apply
```

The step's judgement stays as it is, so the stores report the periods that the commands set. The step was read for this page, not run. All it needs exists but the command.

**In a terminal, on a throwaway project:** `set`, `list` and `unset`, with a period that becomes shorter, each with its output.

**What cannot be shown:**

- **Data deleted by a shorter period.** No stage runs for a day, the shortest period. The stage shows that the stores report the period, not that the compactor acts on it.
- **`unset` on a running cluster.** The step only sets periods. The tests hold that the files after `unset` give the stores the next period.

## Level of each scenario

| Scenarios | Level                                                                                                             | File                                                    |
| --------- | ----------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| 1 to 7    | Go acceptance tests through the CLI: its output, the project's files, and the stores' values in the offline build | `cli/tests/ingest/retention_command_acceptance_test.go` |
| 1         | also live, as above                                                                                               | `tests/e2e/full.sh`                                     |

**Nothing in the repository keeps the builder from changing the test file.** As with the earlier iterations, the file says in its head that the builder does not change it, the brief names the commit it was approved at, and the reviewer compares it with that commit.

**The proof, tried:** the tests passed against a throwaway implementation that is not kept. Each of five faults put into it made at least one fail: no derived files, no line for a shorter period, the setting written before the yes, a wrong source in `list`, and no word about a missing LGTM.
