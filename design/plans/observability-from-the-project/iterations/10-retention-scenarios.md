Status: draft

# Retention stated in the project: scenarios

Iteration 10 of [the plan](../design.md#10-retention-stated-in-the-project). What was decided about it is in [the decisions](../decisions.md#retention). ★ marks the critical scenarios, to be read one by one: a mistake there deletes data.

- **A tenant** is a cluster, the hosts together, or a writer from another project. The project's ingest is called `mon` below, and runs LGTM.
- **A period** is how long the stores keep a signal: metrics, logs, traces, and audit, which is the Kubernetes audit log.
- **In force** means what a store ends up with for a tenant, after the platform's defaults, what the project states and a person's own patches.
- **Today's periods** are 30 days for metrics and logs, 14 days for traces and a year for audit. The hosts have a year for everything.

## What each command does

No command and no flag is new. What the design leaves open here is under [Choices open](#choices-open).

| Command                                                                                           | The periods of every cluster that runs LGTM        | Writes              |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------- | ------------------- |
| `cluster sync` of any cluster, `cluster signal add` and `remove`, `observability set` and `unset` | brought in line with what is stated                | as today, on a yes  |
| `cluster sync --files-only`, `cluster add`                                                        | the same                                           | as today, at once   |
| `cluster component add <ingest> app:lgtm`                                                         | made                                               | as today, at once   |
| `cluster sync --check`, `autark8s check`                                                          | compared; fails and names each file that is behind | nothing             |
| `autark8s update` to v0.3.0                                                                       | made, with the 14 days of a cluster `ci`           | as each update step |

## Scenarios

### Stating a period

**★ 1. A project that states nothing keeps today's periods**

- **Given** a project with LGTM that states no retention
- **When** I sync
- **Then** today's periods are in force for its clusters, for the hosts and for a writer from another project
- **And** that holds before the first sync too, the hosts' year among them

**2. A period of the project holds for every cluster, and the hosts have their own**

- **Given** a project with the clusters `mon` and `prod`
- **When** I state 60 days of metrics for the clusters and 90 days of logs for the hosts, and sync
- **Then** every cluster, and a writer from another project, has 60 days of metrics
- **And** the hosts have 90 days of logs and still a year of metrics
- **And** every signal I did not state keeps today's period
- **When** I change a period and do not sync
- **Then** `autark8s check` fails and says which sync to run

**★ 3. A cluster's own period holds for that cluster alone, traces included**

- **Given** a project that states 60 days of metrics for its clusters
- **When** I state 3 days of traces and 7 days of logs for `dev`, and sync
- **Then** `dev` has those two, and takes 60 days of metrics from the project
- **And** every other tenant is as it was
- **And** the metrics that Tempo makes from the traces of `dev` are still made

### Audit

**★ 4. A shorter period for logs never shortens the audit log**

- **Given** a project that states nothing about audit
- **When** I state 7 days of logs for the clusters, for the hosts and for `dev`, and sync
- **Then** the audit log of every tenant is still kept a year

**★ 5. An audit period holds for whom it is stated**

- **When** I state 90 days of audit for the clusters and two years (`730d`) for `prod`, and sync
- **Then** `prod` keeps its audit log for two years, and every other cluster for 90 days
- **And** the hosts keep theirs for a year, as I stated nothing for them
- **And** every tenant's other logs are kept as before

### Retention and signals

**6. A period does not depend on what the cluster sends**

- **Given** `dev`, which sends metrics only
- **When** I state 3 days of traces for it, and sync
- **Then** the period is in force, nothing fails, and the command notes that `dev` sends no traces
- **When** `dev` states `retention` and no `signals`
- **Then** it runs no Alloy, as a cluster that states no signals does today, and its periods are in force
- **When** I add a signal to it by command, or take its last one out
- **Then** its stated periods are as I wrote them

### The refusals

**7. A period that is not whole days, or is stated where it can't be, is refused**

- **When** I state `0d`, `0`, `36h`, `1.5d` or a signal that does not exist, for the project or for a cluster
- **Or** traces for the hosts, or a period in the file of a single host
- **Then** `autark8s check` and sync refuse it, name the file and the key, and sync changes no file

### A period that becomes shorter

**★ 8. A shorter period is named before anything is written**

- **Given** `prod` with 30 days of logs in force
- **When** I state 7 days for it, and sync
- **Then** before it asks, the command names `prod`, logs, 30 days and 7 days, and says that older data is deleted for good once the change reaches the cluster
- **And** when I say no, no file is different
- **When** I shorten a period of the project instead
- **Then** it names the tenants this shortens, and not a cluster with a period of its own
- **When** I state a longer one
- **Then** it does not speak of deleting

**★ 9. A cluster whose topology file is gone is named the same way**

- **Given** `prod` with 90 days of logs of its own
- **When** I remove its files from the project and sync another cluster
- **Then** the command names `prod`, logs, 90 days and the 30 days it falls to, before anything is written

### Where the stack is, and is not

**★ 10. LGTM on a cluster that is not the stated ingest has the periods too**

- **Given** `mon` with LGTM, and 90 days of logs stated for `prod`
- **When** the project's ingest moves to another cluster, to an address outside the project, or is dropped
- **Then** the periods in force in the stack of `mon` are as before
- **When** I change a period and sync any cluster
- **Then** the stack of `mon` has the new one

**11. Where no cluster runs LGTM, stated retention has no effect, and the command says so**

- **Given** a project whose ingest is outside it, and no cluster with LGTM
- **When** I state a period and sync
- **Then** the command warns that it has no effect here, nothing is derived from it, and nothing is refused

### What stays in a person's hands

**★ 12. A person's own patch of a period still wins**

- **Given** my own patch in the kustomization of `mon`'s LGTM that gives `prod` 90 days
- **When** I state 14 days for `prod`, and sync
- **Then** 90 days are in force for `prod`, and no command changes my patch
- **And** this holds for a merge patch and for a JSON patch that adds `prod` to Mimir's or Loki's tenants: both build and apply as today
- **And** a patch of a store's default period wins over the project's stated one

**★ 13. A patch that a stated period would switch off is named**

- **Given** my own patch of Loki's default audit rules
- **When** I state an audit period for `prod` that differs from the clusters', and sync
- **Then** the sync stops, names the patch and says why, and changes no file
- **When** I state the same audit period for `prod` as for the clusters
- **Then** the sync goes through, and my rules hold for `prod`
- **Given** my own patch of Tempo's defaults for every tenant
- **When** I state a period of traces for `prod`, and sync
- **Then** the sync names the patch, says that it does not reach `prod`, and goes on

### A project of today

**★ 14. The update keeps every period in force**

- **Given** a v0.2 project whose ingest runs LGTM, with a cluster `ci`, and a patch of my own that gives `obs` 90 days of metrics
- **When** I run `autark8s update` to v0.3.0
- **Then** the periods in force are the same for every tenant as before
- **And** `ci` states 14 days of metrics and logs in its topology file, also when its Alloy is kept by hand, and the rest of that file is as I wrote it
- **And** my patch is named with the key that now states it, and is left in place
- **And** no sync is needed for any of this, and one afterwards changes nothing

**15. A project that has not run the update is refused as before**

- **Given** the new release's CLI on a v0.2 project, to which I added a period
- **When** I sync a cluster or run `autark8s check`
- **Then** it refuses, names `autark8s update`, and changes no file

## Choices open

The scenarios assume the recommendation of each.

1. **A period is written as `<n>d` only.** `720h`, `4w`, `1y` and a bare `30` are refused. One spelling reads the same everywhere. The alternative, to take hours and weeks too, needs a rule for `36h`.
2. **Where the notes appear.** A signal the cluster does not send, and retention without effect: in sync and in `autark8s check`, which does not fail for them. The alternative, sync only, is quieter for a period stated early on purpose.
3. **`autark8s check` does not name a shorter period** while the change is not committed: it has no "before". It fails only because the derived files are behind, and the sync it points to names the shorter period. The alternative is to compare with the last commit, which would make a check depend on git's history.
4. **A run without a prompt names the shorter period first, then writes.** That is `--files-only`, `cluster add` and `--apply`. The files still have to be committed and pushed before anything is deleted. The alternative, to refuse without a flag, protects more and stops every script that syncs.
5. **An ingest that is to run LGTM and does not yet.** Recommended: the warning of scenario 11 says that the period takes effect once LGTM is added to `mon`. The alternative is the same words as for an outside ingest, which would be wrong a day later.
6. **`observability set` and `unset` keep `retention`.** Today `set` states the whole ingest, and `unset` takes it out. The alternative, to drop retention with the ingest, would shorten periods in a stack that still runs.
7. **A cluster named `hosts` is refused by check and sync when it states a period.** `cluster add` refuses the name already, but a file by hand passes, and its period would be the hosts'. The alternative is to refuse such a cluster always, which is cleaner and could stop a project that works today.
8. **The update gives `ci` its 14 days wherever a cluster of the project runs LGTM,** not only when the ingest is a cluster of the project, as the design has it. An old stack beside an outside ingest has the platform's `ci` period too. The alternative keeps that data longer, 30 days in place of 14, and deletes nothing.
9. **For a signal of `ci` that a person's own patch covers, the update writes no 14 days.** The file would state a period that is not in force. The alternative, to write it always, is simpler, and removing the patch later would then delete data down to 14 days.
10. **A patch that replaces a period the platform no longer has in its files.** A JSON patch with `replace` on the tenant `hosts` or `ci`, or on the first audit rule, builds today and does not build afterwards, for want of its path. The empty maps don't help it. Recommended: the update stops, names the patch and the key that now states it, and goes on with `--continue`. The alternative, to only name it, leaves a project whose LGTM does not build.
11. **Sync does not say when a person's patch hides a stated period,** but for scenario 13. Its message about a shorter period speaks of what is stated, so with a patch in place it may name a deletion that does not happen. The alternative is to look for such patches at every sync, as the update does once.

### Approved tests that this iteration makes wrong

Your yes changes these too. They were found by reading, not by a run. The specification agent changes them together with the new acceptance tests, not the builder.

- **`tenants-update-acceptance`** compares all that the ingest's cluster applies before and after the update, but for the tenants. Its project has a cluster `ci` and LGTM, so the 14 days of `ci` appear there. The comparison leaves the periods out, and scenario 14 compares those in force.
- **`ingest-update-acceptance`, "a cluster with no Alloy entries gets nothing written, and still runs no Alloy",** holds that the topology file of `ci` gains only its certificates in v0.3.0. It also gains its 14 days.

## Not covered

- **"Build the same manifests", from [the outline](../outline.md).** It was written for iterations 1 to 4. Here the periods leave the HelmReleases on purpose, so the manifests differ. Scenarios 1 and 14 hold the periods in force instead.
- **`retention set`:** iteration 12. Here a person edits the file and syncs.
- **Forever, and a period for a single host:** decided against.
- **A period of its own for a writer from another project.** It has the clusters' periods, or a patch as today.
- **A patch that sets a HelmRelease's `valuesFrom`.** It would take the periods away. No starter or runbook has one; the design watches it.
- **The update stopping on a patch of Loki's audit rules.** The design names it, but a v0.2 project states no audit period, so no tenant needs a rule of its own then.
- **The shape of the derived files,** and which pods restart: the first is the builder's, the second is looked at on a cluster.

## The proof, tried

With the pinned `kustomize`, `flux-operator` and `yq`, at `68680770`. The input and the template were throwaway ones, for Mimir's metrics only.

| Scenario  | What was tried                                                                                                                                                                                                                             |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1 to 3    | `kustomize build` with a patch of one input, then `flux-operator build rset` with that input, gives a ConfigMap with the default, the hosts and `ci`                                                                                       |
| 4, 5      | Not run here. [The spike](../findings.md#the-periods-through-a-resourceset) rendered an audit rule for one cluster only                                                                                                                    |
| 6 to 11   | Not run: the keys do not exist. Three of today's tenant tests ran on the helpers these need: a cluster added, one that goes, and an ingest that moves away from LGTM. They pass                                                            |
| 12        | A JSON patch that adds `prod` builds with the empty maps, in Mimir and in Loki; for Mimir it fails without them. For Mimir, laid over the rendered values it wins, and the hosts and the default stay. Patches of the three defaults build |
| 13        | Not run by itself: a patch in the kustomization and a sync are what the helpers have                                                                                                                                                       |
| 14        | One test of `tenants-update-acceptance` ran on a v0.2 project with LGTM, and passes. It is the shape needed                                                                                                                                |
| 15        | Not run. The tests of iterations 1 and 5 hold the same refusal without a stated period                                                                                                                                                     |
| Choice 10 | `replace` on the hosts' period in Mimir and in Loki, and on the first audit rule, builds today and fails with the empty maps                                                                                                               |

**What does not exist yet, and comes with the acceptance tests:**

- **A helper that gives the periods in force.** It builds the stack, renders the ResourceSet, and lays each HelmRelease's own values over the rendered ones as Flux does: maps merge, lists are replaced. It then reads the period of a tenant and a signal in each store, whatever its spelling: `30d` and `720h` are the same.
- **The periods of v0.2, to compare with.** The update's tests build a v0.2 project with this checkout's platform, so "before" has to be the list of today's periods, written in the test, plus the person's patch.

## Where the tests go

All run on files. They read the periods in force, not the names of the derived files, the input or its keys.

| Scenarios   | File                                                           | Level                                                                                 |
| ----------- | -------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| 1 to 5, 12  | `cli/autark8s/cmd/retention_acceptance_test.go`                | Go, through the CLI, then the offline render                                          |
| 6 to 11, 13 | the same                                                       | Go, through the CLI: its output, its files, and the render where a period is in force |
| 14          | `mise-tasks/tests/manage-projects/retention-update-acceptance` | bats, with the updater and the v0.2 project with LGTM, then the render                |
| 15          | `cli/autark8s/cmd/retention_acceptance_test.go`                | Go, on the starter's files of v0.2                                                    |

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
2. The message for a shorter period, and for a cluster that is gone.
3. The `full` stage's result, with what each store reports.
4. A v0.2 project before and after the update: the periods in force for every tenant, side by side.
5. The tenant runbook without its patches of three stores, and the release note.
