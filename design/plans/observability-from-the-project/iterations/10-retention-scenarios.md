Status: draft

# Retention stated in the project: scenarios

Iteration 10 of [the plan](../design.md#10-retention-stated-in-the-project). What was decided about it is in [the decisions](../decisions.md#retention). ★ marks the critical scenarios, to be read one by one: a mistake there deletes data.

- **A tenant** is a cluster, the hosts together, or a writer from another project. The project's ingest is called `mon` below, and runs LGTM.
- **A period** is how long the stores keep a signal. The signals are metrics, logs, traces and audit. Audit is a signal of its own and no part of logs; it is read from Loki, as logs are.
- **In force** means what a store ends up with for a tenant, after the platform's defaults, what the project states and a person's own patches.
- **Today's periods** are 30 days for metrics and logs, 14 days for traces and a year for audit. The hosts have a year for everything.

## What each command does

No command and no flag is new. What the design left open here is under [Choices made](#choices-made).

| Command                                                                                           | The periods of every cluster that runs LGTM                                   | Writes              |
| ------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- | ------------------- |
| `cluster sync` of any cluster, `cluster signal add` and `remove`, `observability set` and `unset` | brought in line with what is stated                                           | as today, on a yes  |
| `cluster sync --files-only`, `cluster add`                                                        | the same                                                                      | as today, at once   |
| `cluster component add <ingest> app:lgtm`                                                         | made                                                                          | as today, at once   |
| `cluster component add <cluster> app:arc-runners`                                                 | the cluster's topology file gets its periods, and the rest is brought in line | as today, at once   |
| `cluster sync --check`, `autark8s check`                                                          | compared; fails and names each file that is behind                            | nothing             |
| `autark8s update` to v0.3.0                                                                       | made, with the 14 days of a cluster `ci`                                      | as each update step |

## Scenarios

**★ 1. A project that states nothing keeps today's periods**

- **Given** a project with LGTM that states no retention
- **When** I sync, and also before the first sync
- **Then** today's periods are in force for its clusters, for the hosts and for a writer from another project

**★ 2. A stated period is in force for whom it is stated**

- **Given** a project with the clusters `mon`, `prod` and `dev`
- **When** I state a period and sync
- **Then** it is in force as the table says, and every other tenant and signal is as it was

| I state                                                       | In force                                                                                     |
| ------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| 60 days of metrics for the clusters                           | every cluster and a writer from another project; the hosts keep a year                       |
| 90 days of logs for the hosts                                 | the hosts; their metrics keep a year                                                         |
| 3 days of traces and 7 of logs for `dev`, beside the 60 above | `dev`, with 60 days of metrics. Tempo still makes metrics from its traces                    |
| 3 days of traces for `dev`, which sends metrics only          | `dev`. At most a note says that it sends no traces                                           |
| `retention` and no `signals` for `dev`                        | `dev`, which runs no Alloy. Adding a signal by command, or taking it out, leaves the periods |
| `48h` of logs for `dev`                                       | `dev`, for 48 hours. The derived data says `48h`, as I wrote it                              |
| `4w` of traces for the clusters                               | every cluster. Tempo's default is `672h`, as it reads no weeks there                         |

- **When** I change a period and do not sync
- **Then** `autark8s check` fails and says which sync to run

**★ 3. Audit has its own period**

- **Given** a project that states nothing about audit
- **When** I state a period and sync
- **Then** audit is kept as the table says, and logs as stated for logs

| I state                                                     | Audit is kept                                                              |
| ----------------------------------------------------------- | -------------------------------------------------------------------------- |
| 7 days of logs, for the clusters, the hosts and `dev`       | a year, for every tenant                                                   |
| 90 days of audit for the clusters, and two years for `prod` | two years for `prod`, 90 days for the other clusters, a year for the hosts |

**4. A period that can't be is refused**

- **When** I state `0`, `12h`, `1.5d`, a signal that does not exist, or traces for the hosts
- **Then** `autark8s check` and sync refuse it and name the file and the key, and sync changes no file

A period is a Prometheus duration of 24 hours or more. `1.5d` is none. The other inputs are the builder's own tests, a period in the file of a single host among them.

**★ 5. A period that becomes shorter gets an info line**

- **Given** `prod`, and `dev` with a period of logs of its own
- **When** I make the change in the table, and sync
- **Then** an info line comes before the command's usual output. It names each tenant the change shortens, the signal, the old and the new period, and says that older data is deleted for good once the change reaches the cluster
- **And** the command goes on as for any other change: `cluster sync` asks what it asks today, and a run without a prompt writes

| In force for `prod`  | The change                                                         | The info line names                  |
| -------------------- | ------------------------------------------------------------------ | ------------------------------------ |
| 30 days, the default | 7 days for `prod`                                                  | `prod`, 30 to 7 days                 |
| 30 days, the default | 7 days for the clusters                                            | `prod` and the others, but not `dev` |
| 90 days of its own   | its files are removed from the project, and I sync another cluster | `prod`, 90 to 30 days                |
| 30 days, the default | 90 days for `prod`                                                 | nothing                              |
| `2d` of its own      | `48h` for `prod`                                                   | nothing: they are equal              |

**★ 6. LGTM on a cluster that is not the ingest keeps its periods**

- **Given** `mon` with LGTM, and 90 days of logs stated for `prod`
- **When** the project's ingest moves to another cluster or to an address outside the project, or is dropped
- **Then** the periods in force in the stack of `mon` are as before
- **And** a period I change later is in force there after a sync of any cluster

**★ 7. A person's own patch wins, and one that a stated period would switch off is named**

- **Given** a patch of my own in the kustomization of `mon`'s LGTM
- **When** I state the period in the table, and sync
- **Then** the outcome is the table's, and no command changes my patch

| My patch                                                                                | I state                                             | Outcome                                                                   |
| --------------------------------------------------------------------------------------- | --------------------------------------------------- | ------------------------------------------------------------------------- |
| 90 days for `prod`: a merge patch, or a JSON patch that adds `prod` in Mimir or in Loki | 14 days for `prod`                                  | it builds as today, and 90 days are in force                              |
| a store's default period                                                                | another one for the clusters                        | my patch is in force                                                      |
| Loki's default audit rules                                                              | for `prod`, another audit period than the clusters' | the sync stops, names the patch and says why, and changes no file         |
| Loki's default audit rules                                                              | for `prod`, the clusters' audit period              | the sync goes through, and my rules hold for `prod`                       |
| Tempo's defaults for every tenant                                                       | traces for `prod`                                   | the sync names the patch, says that it does not reach `prod`, and goes on |

**★ 8. The update keeps every period in force**

- **Given** a v0.2 project whose ingest runs LGTM, with a cluster `ci`, and a patch of my own that gives `obs` 90 days of metrics
- **When** I run `autark8s update` to v0.3.0
- **Then** the periods in force are the same for every tenant as before, and a sync afterwards changes nothing
- **And** `ci` states 14 days of metrics and logs in its topology file, also when its Alloy is kept by hand, and the rest of that file is as I wrote it
- **And** my patch is left in place, and named with the key that now states it

**9. The CI runners' starter gives its cluster shorter periods and no traces**

- **Given** the cluster `build`, which can take the CI runners
- **When** I run `autark8s cluster component add build app:arc-runners`
- **Then** its topology file is as the table says, the rest of the file is as I wrote it, and the command says what it changed there
- **And** its files follow in the same run, so a sync afterwards changes nothing. A period this shortens gets the info line of scenario 5

| The file has under `telemetry`                                | Afterwards                                                     |
| ------------------------------------------------------------- | -------------------------------------------------------------- |
| `signals: [metrics, logs, audit]`, as `cluster add` writes it | the same signals, and 14 days of metrics and of logs           |
| `signals: [metrics, logs, traces]`                            | `signals: [metrics, logs]`, and 14 days of metrics and of logs |
| 60 days of logs                                               | still 60 days of logs, and 14 days of metrics                  |

- **When** I add traces or change a period later, and run the same command again
- **Then** nothing changes, as the cluster has the component already
- **When** I take the component out of the cluster
- **Then** `telemetry` stays as it is

## Choices made

The maintainer approved these on 2026-12-30.

1. **The notes appear in sync and in `autark8s check`,** which does not fail for them: a signal the cluster does not send, and retention without effect.
   - Not taken: sync only, which is quieter for a period stated early on purpose.
2. **`autark8s check` does not name a shorter period** while the change is not committed: it has no "before". It fails only because the derived files are behind, and the sync it points to prints the info line.
   - Not taken: to compare with the last commit, which would make a check depend on git's history.
3. **`observability set` and `unset` keep `retention`,** though `set` states the whole ingest and `unset` takes it out.
   - Not taken: to drop retention with the ingest, which would shorten periods in a stack that still runs.
4. **A cluster named `hosts` is refused by check and sync when it states a period.** `cluster add` refuses the name already, but a file by hand passes, and its period would be the hosts'.
   - Not taken: to refuse such a cluster always, which could stop a project that works today.
5. **The update gives `ci` its 14 days wherever a cluster of the project runs LGTM.** An old stack beside an outside ingest has the platform's `ci` period too.
   - Not taken: only when the ingest is a cluster of the project, which would keep that data 30 days.
6. **For a signal of `ci` that a person's own patch covers, the update writes no 14 days.** The file would state a period that is not in force.
   - Not taken: to write it always. Removing the patch later would then delete data down to 14 days.
7. **The update stops on a patch that would no longer build,** names it and the key that now states the period, and goes on with `--continue`. That is a JSON patch with `replace` on the tenant `hosts` or `ci`, or on the first audit rule: the platform no longer has that path, and the empty maps don't help.
   - Not taken: to only name it, which leaves a project whose LGTM does not build.
8. **Sync does not say when a person's patch hides a stated period,** but for scenario 7. Its info line speaks of what is stated, so with a patch in place it may name a deletion that does not happen.
   - Not taken: to look for such patches at every sync, as the update does once.

### Approved tests that this iteration makes wrong

The approval covers these too. They were found by reading, not by a run. The specification agent changes them together with the new acceptance tests, not the builder.

- **`tenants-update-acceptance`** compares all that the ingest's cluster applies before and after the update, but for the tenants. Its project has a cluster `ci` and LGTM, so the 14 days of `ci` appear there. The comparison leaves the periods out, and scenario 8 compares those in force.
- **`ingest-update-acceptance`, "a cluster with no Alloy entries gets nothing written, and still runs no Alloy",** holds that the topology file of `ci` gains only its certificates in v0.3.0. It also gains its 14 days.

## Not covered

- **A project that has not run the update** is refused and pointed to it. The gate that does this is there already and has its tests.
- **The warning that a stated period has no effect** in a project where no cluster runs LGTM. No data is lost by it, so it is the builder's test. Its wording is the builder's too, also for an ingest that gets LGTM later.
- **"Build the same manifests", from [the outline](../outline.md).** It was written for iterations 1 to 4. Here the periods leave the HelmReleases on purpose, so the manifests differ. Scenarios 1 and 8 hold the periods in force instead.
- **`retention set`:** iteration 12. Here a person edits the file and syncs.
- **Forever, and a period for a single host:** decided against.
- **A period of its own for a writer from another project.** It has the clusters' periods, or a patch as today.
- **A patch that sets a HelmRelease's `valuesFrom`.** It would take the periods away. No starter or runbook has one; the design watches it.
- **The update stopping on a patch of Loki's audit rules.** The design names it, but a v0.2 project states no audit period, so no tenant needs a rule of its own then.
- **The shape of the derived files,** and which pods restart: the first is the builder's, the second is looked at on a cluster.

## The proof, tried

With the pinned `kustomize`, `flux-operator` and `yq`, at `68680770`. The input and the template were throwaway ones, for Mimir's metrics only.

| Scenario | What was tried                                                                                                                                                                                                                                                                     |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1, 2     | `kustomize build` with a patch of one input, then `flux-operator build rset` with that input, gives a ConfigMap with the default, the hosts and `ci`                                                                                                                               |
| 3        | Not run here. [The spike](../findings.md#the-periods-through-a-resourceset) rendered an audit rule for one cluster only                                                                                                                                                            |
| 4 to 6   | Not run: the keys do not exist. Three of today's tenant tests ran on the helpers these need: a cluster added, one that goes, and an ingest that moves away from LGTM. They pass                                                                                                    |
| 7        | A JSON patch that adds `prod` builds with the empty maps, in Mimir and in Loki; for Mimir it fails without them. For Mimir, laid over the rendered values it wins. Patches of the three default periods build. The patches of the audit rules and of Tempo's defaults were not run |
| 8        | One test of `tenants-update-acceptance` ran on a v0.2 project with LGTM, and passes. It is the shape needed                                                                                                                                                                        |
| 9        | Not run. The tests of today add LGTM through the same command, and change the signals of a cluster through `cluster signal`                                                                                                                                                        |
| Choice 7 | `replace` on the hosts' period in Mimir and in Loki, and on the first audit rule, builds today and fails with the empty maps                                                                                                                                                       |

**What does not exist yet, and comes with the acceptance tests:**

- **A helper that gives the periods in force.** It builds the stack, renders the ResourceSet, and lays each HelmRelease's own values over the rendered ones as Flux does: maps merge, lists are replaced. It then reads the period of a tenant and a signal in each store, whatever its spelling: `30d` and `720h` are the same.
- **The periods of v0.2, to compare with.** The update's tests build a v0.2 project with this checkout's platform, so "before" has to be the list of today's periods, written in the test, plus the person's patch.

## Where the tests go

All run on files. They read the periods in force, not the names of the derived files, the input or its keys.

| Scenarios | File                                                           | Level                                                                                        |
| --------- | -------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| 1 to 7, 9 | `cli/autark8s/cmd/retention_acceptance_test.go`                | Go, through the CLI: its output and files, and the offline render where a period is in force |
| 8         | `mise-tasks/tests/manage-projects/retention-update-acceptance` | bats, with the updater and the v0.2 project with LGTM, then the render                       |

**The fixture and the reference project.** `fixture-projects/forgejo` states the 14 days of `ci` in the builder's change, and a case of scenario 1 holds that today's periods are in force there. `examples/reference` is on v0.2.5, whose CLI does not know the key, so it gets the 14 days from its own `autark8s update` in the pull request the release opens. No test here can show that earlier.

**What keeps the builder from changing them:** nothing in the repository enforces it, as in iteration 5. Each file says in its head that the builder does not change it, the brief names the commit they were approved at, and the reviewer compares the files with that commit.

## What no test can show

Each is looked at on the dev platform's `full` stage (`tests/e2e/run full`), in a new step `retention` before `host-stops`, with its `--break`. The step is to be written. The stage's cluster is `small`, and its step `tenants` already adds a second writer.

| What                                                                           | The live step                                                                                                                                                                           |
| ------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **A store waits for its periods** and never starts with the chart's own        | When LGTM first comes up: each HelmRelease is not installed before its ConfigMap is there                                                                                               |
| **Each store takes the periods**                                               | State other periods for the clusters, the hosts and `small`, traces and audit among them, and push. Each store is asked for the period of a tenant with none, of `hosts` and of `small` |
| **A change arrives at once,** and no pod is restarted by hand                  | The time from Flux applying the input to the HelmRelease's upgrade is well under its interval. The break: the ConfigMap without Flux's watch label                                      |
| **Tempo still makes metrics from the traces** of a cluster with its own period | A trace is sent as `small` after the change, and its span metrics are in Mimir                                                                                                          |
| **A running stack goes through the update**                                    | Not on this stage, which never holds a v0.2 project. It is looked at on the release candidate: the hosts' year is in force throughout                                                   |
| **A shorter period deletes, and a longer one keeps**                           | Nowhere before the release: nothing on the stage is a day old. It was read in the stores' source                                                                                        |

**Not tried:** no cluster was started for this page. How each store is asked for a tenant's period was not checked against the pinned versions either; the builder of the step settles it first.

## Shown at acceptance

1. A project that states a default, a cluster's own periods and an audit period: each command, its output, and the periods in force.
2. The info line for a shorter period, and for a cluster that is gone.
3. The `full` stage's result, with what each store reports.
4. A v0.2 project before and after the update: the periods in force for every tenant, side by side.
5. A cluster that gets the CI runners: the command's output, and its topology file before and after.
6. The tenant runbook without its patches of three stores, and the release note.
