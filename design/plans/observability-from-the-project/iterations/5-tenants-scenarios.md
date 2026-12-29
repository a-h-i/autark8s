Status: approved 2026-12-29

# The ingest knows its tenants: scenarios

Iteration 5 of [the plan](../design.md#5-the-ingest-knows-its-tenants). What was decided about it is in [the decisions](../decisions.md#the-ingests-tenants). ★ marks the critical scenarios, to be read one by one.

- **The ingest** is the cluster of the project that `observability.ingest.cluster` names. It is called `mon` below. A `url` alone is an ingest outside the project.
- **A tenant** is each cluster that sends to the ingest, the ingest's own cluster, the hosts together, and every name with a config of its own.
- **A tenant's config** says where Alertmanager sends its alerts. **A config of its own** is the file a person keeps for it in `apps/lgtm/alertmanager/`.
- **The derived folder** is `apps/lgtm/generated/` of the ingest's cluster. A command writes everything in it: each tenant's config, and Grafana's tenant list and data sources.

"Known to the ingest" means that the tenant has a config, and that Grafana has its alerts. For a cluster, Grafana also has its data and its rules.

## What each command does

No command and no flag is new. What the design left open in this table is under [Choices open](#choices-open).

| Command                                                          | The derived folder                                   | Writes              |
| ---------------------------------------------------------------- | ---------------------------------------------------- | ------------------- |
| `cluster sync` of any cluster, `cluster signal add` and `remove` | brought in line with the whole project               | as today, on a yes  |
| `cluster sync --files-only`, `cluster add`                       | the same                                             | as today, at once   |
| `observability set`                                              | the same, when the ingest's cluster runs LGTM        | as today, on a yes  |
| `cluster component add <ingest> app:lgtm`                        | made, with the Alloy of the ingest's cluster         | as today, at once   |
| `cluster sync --check`, `autark8s check`                         | compared; fails and names each file that is behind   | nothing             |
| `autark8s update` to v0.3.0                                      | made, from the lists the project keeps by hand today | as each update step |

## Scenarios

### The first use

**★ 1. A cluster added later is known to the ingest without an edit there**

- **Given** a project whose ingest `mon` runs LGTM, with files of mine beside the derived folder
- **When** I add the cluster `ci`, which sends signals
- **Then** `ci` has a config, and Grafana lists it with its data, its alerts and its rules
- **And** the command names each file it wrote in the folder of `mon`
- **And** no file of mine there is different, and every other tenant is as it was

**★ 2. LGTM may come last, and until then its cluster runs no Alloy**

- **Given** a project that names `mon` as its ingest, where `mon` sends signals and has no LGTM, and where `ci` is set up
- **When** I sync `mon`
- **Then** `mon` runs no Alloy, gets no password, and the command says that it will once LGTM is added, and how
- **When** I add LGTM to `mon`
- **Then** the same run gives `mon` an Alloy that writes to the stores beside it
- **And** `mon`, `ci` and the hosts are known to the ingest, and I am not asked for a Slack webhook to make it build

### Where a tenant's alerts go

**★ 3. A tenant without a destination has a config that sends nowhere**

- **Given** an ingest with no Slack file
- **When** I sync
- **Then** every tenant has a valid config whose alerts go nowhere, and `autark8s check` accepts the project
- **And** the ingest's own tenant still sends `Watchdog` to the dead man's switch, and nothing else

**★ 4. A tenant sends to Slack once its key is filled**

- **Given** a Slack file with a filled key for `ci`, an empty one for `hosts`, and a filled one for `cl`, which is no tenant
- **When** I sync
- **Then** `ci` sends its alerts to Slack as a tenant does today, and `hosts` sends nowhere
- **And** the command names `hosts` as a key still to fill, and `cl` as a key of no tenant
- **And** I did not have to list the Slack file anywhere
- **When** I fill the key of `hosts` and do not sync
- **Then** `autark8s check` fails and says which sync to run

### What stays in a person's hands

**★ 5. A config of its own wins over the derived one**

- **Given** a config of its own for `ci` that sends to email, and a filled Slack key for `ci`
- **When** I sync
- **Then** the ingest uses my config for `ci` as I wrote it, and no command changes my file
- **When** I edit my file and do not sync
- **Then** `autark8s check` fails and names the copy that is behind
- **When** I delete my file and sync
- **Then** `ci` has the derived config again

**6. A writer from another project is a tenant through its config**

- **Given** a writer `partner` that is no cluster of this project, and a config of its own for it
- **When** I sync any cluster
- **Then** `partner` is known to the ingest like a cluster of this project

### A tenant that goes

**★ 7. A cluster that is removed or stops sending leaves the lists**

- **Given** a cluster `ci` that is known to the ingest and has no config of its own
- **When** I take its last signal out, or remove its files from the project and sync another cluster
- **Then** the command says that the tenant `ci` leaves, and that its data and its rules stay in the stores until they are deleted
- **And** `ci` has no config and is nowhere in Grafana's lists, and every other tenant is as it was
- **When** it sends again
- **Then** it is known to the ingest as before

### The refusals, and where nothing is derived

**8. A run that only shows changes writes nothing, and no run needs an admin's key**

- **Given** a cluster the ingest does not know yet
- **When** I run `cluster sync`, and say no, or run it outside a terminal without `--apply`
- **Then** it names the files it would change in the folder of `mon`, and no file is different
- **When** someone without an admin's key runs it with `--files-only`
- **Then** the ingest knows the cluster, and the Slack keys that are filled and empty are told apart

**9. Without an ingest of its own, a project gets no derived tenants**

- **Given** a project whose ingest is outside it, or that states none
- **When** I sync a cluster
- **Then** nothing is derived about tenants, and the clusters run the Alloy they run today: with a credential for the outside ingest, or none

### A project of today

**★ 10. The update moves the lists, and the ingest does the same as before**

- **Given** a v0.2 project whose ingest runs LGTM, with its tenants in the lists `component add` wrote, a filled Slack key for each, a config I changed, and settings of my own in the same files
- **When** I run `autark8s update` to v0.3.0
- **Then** each tenant has the same config as before, and Grafana has the same tenant list and the same data sources, under the same names
- **And** the configs nobody changed are gone from my folder, and the one I changed is still there and wins
- **And** my own settings and comments in those files are kept, and a sync afterwards changes nothing

**★ 11. The update stops before it loses a tenant**

- **Given** the same project, where Grafana's lists have a tenant or a data source that would not be derived, a data source I changed, or a list the update can't read
- **When** I run `autark8s update`
- **Then** it stops, names each with its file, and leaves these lists as they are
- **When** I settle what it named and run it with `--continue`
- **Then** it goes on, and nothing it named is lost without my edit

**12. A project that has not run the update is pointed to it**

- **Given** the new release's CLI on a project that still keeps the lists by hand
- **When** I sync a cluster or run `autark8s check`
- **Then** it refuses, names `autark8s update`, and changes no file

## Choices open

The scenarios assume the recommendation of each.

1. **Any cluster's sync brings the whole derived folder in line, not only its own tenant.** This is what lets a removed cluster leave, as it has no sync of its own. So the check of any cluster also fails while the folder is behind. The password list differs on purpose: it needs a key.
2. **An ingest that has no LGTM today loses its Alloy at the first sync after the update.** It sent to stores that are not there, so nothing is lost. The release note says so. When that cluster has an addition of its own to Alloy, the sync stops and names it, as it does today for any cluster that would lose its Alloy.
3. **A cluster that lists Alloy by hand is a tenant when its topology file states signals.** Its writer may send elsewhere; then Grafana has an empty entry. The alternative, to leave it out, loses its alerts with no word.
4. **A cluster whose credential has another user** (`ci-old`) writes to the tenant `ci-old`, as the ingest takes the tenant from the user. The derived tenant is still `ci`, since reading the user needs an admin's key. Recommended: the sync's message about such a cluster, which is there today, also says to keep a config of its own for `ci-old`.
5. **Sync lists the Slack file when it is there, and takes the entry out when it is gone.** A derived folder can't list a file outside itself, so the entry is in the person's kustomization, as with Alloy's credential. The alternative is an entry by hand until iteration 6, which breaks "nothing by hand".
6. **A Slack key of no tenant is named** (`cl` in scenario 4). The design names only the empty ones. Until iteration 6 a person types these names, and a typo would mean alerts that go nowhere with no word.
7. **A derived config follows the Slack file only.** A project that gets the Secret `alertmanager-slack` from elsewhere, such as External Secrets, has no such file, and its tenants would become silent at the update. Recommended: where the project's kustomization does not list the file, the update keeps every config that sends to Slack as the tenant's own, and says so. This is an exception to "a file that still equals what `component add` wrote is removed".
8. **The update removes an unchanged config only when the tenant would be derived.** The runbook of today tells people to copy a config for a writer from another project, so that copy equals the starter's. A cluster that sends nothing has one too. Removing either would drop the tenant. Recommended: such a file stays, and the tenant with it. The stop of scenario 11 is then only for what is in Grafana's lists and has no config file.
9. **At the update, a tenant whose Slack key is empty or missing gets a config that sends nowhere,** and is named. Today its config can't be loaded, so its alerts are lost already.
10. **A data source a person changed stops the update,** as one that would be dropped does. The alternative, to take the derived one, loses the edit. A source of one's own goes under another key of `datasources` in `grafana-patch.yaml`.
11. **When the ingest moves to another cluster, the old one's derived folder stays as it was last written.** The design does not say. The old stack goes on building, and its data and alerts can be looked at until LGTM is taken out, which `observability set` already asks for. No later sync changes that folder. To empty it would break the old stack's build.
12. **A removed cluster that has a config of its own stays a tenant** until that file is deleted: it can't be told from a writer of another project. The runbook step for a removed cluster says to delete it.
13. **No page tells how to remove a cluster.** The design counts on "the runbook for removing a cluster", and there is none in `docs/`. Recommended: this iteration adds the tenant's part as a section of the tenant runbook (its rules, its line in the ingest's list, its config), and the message of scenario 7 links to it. A whole runbook for removing a cluster is a piece of work of its own.

### Approved tests that this iteration makes wrong

Your yes changes these too. They were found by reading, not by a run. The specification agent changes them, not the builder.

- **The ingest's cluster has a local Alloy without LGTM.** It is assumed by `TestObservabilityAcceptanceStateTheIngest`, `TestObservabilityAcceptanceDropTheIngest`, one case of `TestObservabilityAcceptanceDroppingBreaksNothing`, the project all `TestClusterSignalAcceptance…` tests start from, and the cases of `ingest-update-acceptance` with a local writer, whose fixture has no LGTM. Decided against on 2026-12-29. Each gets LGTM where it is about the local writer.
- **A new tenant without a config is pointed at the runbook.** `TestPasswordsAcceptanceANewClusterIsAccepted` holds it. It was approved "until iteration 5", and goes.

## Not covered

- **`autark8s observability slack`:** iteration 6. Here a person makes the Slack file with `secret new` and fills it with `sops edit`.
- **How a writer signs in.** #1748 decided on tokens in place of passwords, after this design was written. No scenario here names a password but the one `mon` never gets, so they hold for both.
- **Taking a line out of the ingest's password list,** as in iteration 4.
- **Moving or deleting stored data and rules,** by decision. The commands say what stays.
- **A tenant's retention and limits:** patches of a person's own, as today.
- **A destination other than Slack:** a config of its own.
- **LGTM in a folder other than `apps/lgtm`.** `component add` writes only that one.
- **LGTM on a cluster that is not the ingest:** `component add` refuses it today, and that stays.
- **An invalid config of its own:** `autark8s check` refuses it today, and that stays.

## The proof, tried

With the CLI built at `367b4e34`, on a throwaway project with a key made for it.

| Scenario  | What was tried                                                                                                                                                                               |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1         | `newPasswordProject` with an ingest and LGTM runs. `cluster add` from a shell stopped at the release's signature, for want of `cosign`; inside the tests it runs, as those of iteration 4 do |
| 2         | Today `mon` has a local Alloy with no LGTM, so the test fails for the right reason. `component add` asks for the Slack file today, and the kustomization lists it                            |
| 3         | `amtool check-config` accepts a config with one receiver that sends nowhere                                                                                                                  |
| 4, 8      | In a Slack file made by `secret new` with one key filled, the empty keys are readable as empty with no key                                                                                   |
| 5         | With `kustomize build`, a derived folder listed as a component gives the config list, and a patch beside it wins over a derived value                                                        |
| 6, 7, 9   | Not run by themselves. They need the files of 1 and a comparison before and after, which the test helpers have                                                                               |
| 10, 11    | Not run. `ingest-update-acceptance` updates a v0.2 project and compares what it builds before and after, which is the shape needed. Its fixture has no LGTM, so this needs a project with it |
| 12        | With the old list left beside a derived folder, `kustomize build` fails on two ConfigMaps of one name. So a sync that did not refuse would break the project                                 |
| Choice 11 | `observability set` moves the ingest away from a cluster that runs LGTM today, and its dry run says nothing of the tenants                                                                   |

## Where the tests go

All run on files, through the CLI, with real `sops` and `kustomize`. They read what `kustomize build` gives for the folder of `mon`, not the names of the derived files, so the builder is free to choose those.

| Scenarios | File                                                         | Level                                                                                 |
| --------- | ------------------------------------------------------------ | ------------------------------------------------------------------------------------- |
| 1 to 9    | `cli/autark8s/cmd/tenants_acceptance_test.go`                | Go, on the helpers of the passwords' tests                                            |
| 10, 11    | `mise-tasks/tests/manage-projects/tenants-update-acceptance` | bats, with the updater and a v0.2 project with LGTM, as in `ingest-update-acceptance` |
| 12        | `cli/autark8s/cmd/tenants_acceptance_test.go`                | Go, on the starter's files of v0.2                                                    |

**What keeps the builder from changing them:** nothing in the repository enforces it. No required check, hook or `CODEOWNERS` protects a path. As in iteration 4, each file says in its head that the builder does not change it, the brief names the commit they were approved at, and the reviewer compares the files with that commit.

## What no test can show

Each is looked at on the dev platform's `full` stage (`tests/e2e/run full`), whose ingest is the cluster `small`. The stage has one cluster, and its Slack file is filled for both tenants before the first push.

| What                                                                                                  | Can it run there?                                                                                                                                                    | What the stage lacks                                                                                                        |
| ----------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| **A second writer added later shows in Grafana and has a config,** in a stack that is already running | Yes, with a cluster of files only and a request sent as it. Grafana's list and data are read as the signed-in admin                                                  | The second cluster, a push after the stack is up, and a write as another user than `hosts`, which is fixed in the script    |
| **A tenant without a destination raises no error**                                                    | Yes: the second writer starts with no Slack key. An alert of it is seen in Grafana's data source, a silence is taken, and Mimir counts no failed notification for it | A rule in the second tenant. No Alloy syncs one, so it is written through Mimir's rules API, as was done by hand for #1683  |
| **With its key filled, its alert reaches the Slack stand-in**                                         | Yes: the receiver keeps a path for each tenant                                                                                                                       | The key added to the file that is there, a sync and a push                                                                  |
| **A removed tenant leaves Grafana,** its data sources too, and Mimir unloads its config               | Yes: the second cluster's files are removed. Whether Grafana prunes a provisioned source shows only here                                                             | The removal and a push                                                                                                      |
| **A forgotten rule of a removed tenant raises `MimirAlertsNotDelivered`**                             | Yes, by leaving that rule in place. The design rests on it, and it was only read in Mimir's source                                                                   | A wait for the counter, then for the alert                                                                                  |
| **A running stack goes through the update** with no tenant's alerts or data sources lost              | No. The stage starts from the checkout's CLI and never holds a v0.2 project                                                                                          | A project of the last release. Scenario 10 shows that what is applied is the same; the rest waits for the release candidate |

These are new steps before `host-stops`, each with its `--break`. **Not tried:** no VM was started for this page, so it is not known whether `autark8s check` accepts a second cluster on the stage's one server, where the `host-capacity` check counts its VMs. If not, the second cluster states smaller ones, as it never runs.

## Shown at acceptance

1. A project where LGTM is added last, then a second cluster: every command, its output, and the files it changed.
2. The `full` stage's result, with the second tenant added, sending to Slack, and removed.
3. The reference project before and after the update: what it builds, compared. It has a Slack key and an unchanged config for every tenant.
4. The tenant runbook without its steps in the ingest's cluster, and the release note.
