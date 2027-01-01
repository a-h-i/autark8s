Status: approved 2027-01-01

# Slack by command: scenarios

Iteration 6 of [the plan](../design.md#6-slack-by-command). ★ marks the critical scenarios, to be read one by one: a mistake there loses a tenant's alerts or a webhook.

- **`mon`** is the cluster the project's ingest names, and runs LGTM. `prod` is another cluster that sends to it. The tenants are `mon`, `prod` and `hosts`.
- **The Slack secret** is the file with a webhook per tenant.
- **`slack add`** is short for `autark8s observability slack add`, and so are `slack remove` and `slack list`.

The scenarios follow [the choices](#choices) the maintainer decided.

## Scenarios

**★ 1. A tenant gets Slack**

- **Given** a project without a Slack secret
- **When** I go through the steps, for `prod` or for `hosts`
- **Then** each step gives what the table says

| Step                                     | Then                                                                                                                              |
| ---------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| the sync that brings LGTM to `mon`       | it says that no tenant's alerts are sent anywhere yet, and names `slack add`                                                      |
| `slack add prod`, without an admin's key | `mon` applies a Slack secret with an empty place for `prod`. The output names the `sops edit` to fill it in and the sync after it |
| `autark8s check`                         | it fails on one thing, the empty webhook of `prod`, and names the `sops edit`                                                     |
| an admin fills it in, and syncs `mon`    | `prod`'s alerts go to its webhook, and the other tenants' go where they went. `autark8s check` passes                             |

**2. A second tenant gets Slack, and the first keeps its own**

- **Given** `prod` sends to Slack, and I hold an admin's key
- **When** I run `slack add mon hosts`
- **Then** both have an empty place, `prod`'s webhook is the one it was, and its alerts still go there
- **When** I run `slack add prod`, which has a webhook
- **Then** it is named as there already, and no file changes
- **When** I answer no, or run it outside a terminal without `--apply`
- **Then** the change is shown, and no file changes

**★ 3. `slack add` refuses what would do nothing**

- **Given** a project of the table
- **When** I run `slack add prod`, or the command the table gives
- **Then** it is refused as the table says, and no file changes, also where another tenant of the same command could be added

| The project                                                        | The refusal names                                           |
| ------------------------------------------------------------------ | ----------------------------------------------------------- |
| states no ingest                                                   | `autark8s observability set`                                |
| its ingest is outside the project                                  | that its alerts are set up where the ingest runs            |
| `mon` does not run LGTM yet                                        | `autark8s cluster sync mon`, which says what LGTM waits for |
| `mon` runs LGTM without the folder that holds its own files for it | the folder that is missing                                  |
| `prod` has an Alertmanager config of its own                       | that file, which decides where its alerts go                |
| `slack add prdo`, which is no tenant                               | the tenants there are                                       |

**★ 4. A Slack secret written by hand in v0.2 keeps working**

- **Given** a project that came from v0.2, whose Slack secret a person wrote, with webhooks for `mon` and `hosts`
- **When** I run `slack list`
- **Then** both are shown as sending to Slack, and no file changes
- **When** I run `slack add prod`, fill it in and sync `mon`
- **Then** `prod`'s alerts go to its webhook, and those of `mon` and `hosts` go to the ones they had
- **And** the secret is still one file, applied once

**★ 5. A tenant leaves Slack without losing its Alertmanager**

- **Given** `prod` and `hosts` send to Slack
- **When** I run `slack remove prod`
- **Then** in that one run its webhook is gone and its alerts are sent nowhere, by a config that Alertmanager takes. Those of `hosts` go where they went, and `autark8s check` passes
- **When** I run `slack remove hosts`, the last one
- **Then** the project has no Slack secret and `mon` applies none, as before the first `slack add`
- **When** I run it for a tenant without a place in the secret
- **Then** it is named, and no file changes
- **When** I run it for a cluster that has left the project, whose webhook is still there
- **Then** the webhook is taken out
- **When** I run it for a tenant with an Alertmanager config of its own
- **Then** it is refused and names that file, as `slack add` is, and no file changes

**6. Without an admin's key a later change is refused whole**

- **Given** `prod` and `hosts` send to Slack, and no key that opens the secret
- **When** I run `slack add mon`, or `slack remove prod`
- **Then** it is refused, says that an admin runs it, and no file changes

**7. `slack list` shows who sends to Slack, without a key**

- **Given** no admin's key, and a tenant for each row of the table
- **When** I run `slack list`
- **Then** every tenant has a line that says what the table says, no webhook is printed, and no file changes
- **When** I run `slack list prod`
- **Then** only `prod`'s line is shown

| The tenant                     | Its line says                                    |
| ------------------------------ | ------------------------------------------------ |
| has a webhook                  | it sends to Slack                                |
| has an empty place             | it sends nowhere until its webhook is filled in  |
| has no place                   | it does not send to Slack                        |
| has a config of its own        | that file decides                                |
| has a webhook and is no tenant | it is no tenant, and `slack remove` takes it out |

- **And** where `slack add` would be refused for the project as a whole, `slack list` says why and does not fail

## Not covered, and why

- **How a filled webhook becomes the tenant's config, and the sync that names an empty one:** built and tested in `cli/tests/ingest/tenants_acceptance_test.go`.
- **A webhook that is wrong,** such as one Slack has revoked. The files can't show it.
- **Two people who each add a tenant on a branch.** The secret conflicts in git, as every encrypted file does.
- **A filled webhook that no sync has followed.** `autark8s check` fails on it today and names the sync. `slack list` does not repeat it.
- **A tenant with a config of its own that sends to Slack,** so every writer from another project. Its place in the secret is still made by hand (choice 2).
- **The words of the lines,** the help and what the shell completes: the builder's.

## Choices

Decided by the maintainer on 2027-01-01. The design left them open.

1. **`autark8s check` stays red between `slack add` and `sops edit`,** and `slack add` says so. It fails on any empty value in an encrypted file (`cli/internal/check/home/check.d/sops-encrypted.sh:54`). The alerts go nowhere until the webhook is filled in, and red is what reminds someone. A tenant that wants no webhook has no place in the secret.
   - The cost: whoever adds a tenant without the webhook at hand can't pass the checks until it is filled in or removed.
   - Rejected: the check lets this one file through, and only sync names the tenant. A forgotten webhook would reach the cluster with everything green.
2. **A tenant with an Alertmanager config of its own is refused by `slack add`.** A place in the secret does nothing for a tenant whose config does not read it.
   - The cost: for such a tenant someone still types the name ([the runbook](../../../../docs/runbooks/add-an-observability-tenant.md)), so the outcome holds for the project's clusters and hosts.
   - Rejected: to add it, and say that the config has to read it. That leaves a place that may do nothing.
3. **The last `slack remove` deletes the file and its entry,** so the project is as before the first `add`, and the next `add` needs no key. This one `remove` needs none either: anyone can delete a file.
   - Rejected: an empty secret stays. It does nothing, and the next `add` needs an admin.
4. **`slack add` and `slack remove` take several tenants.** The first `add` can then make a place for every tenant without a key. If one is refused, none is changed.
   - Rejected: one tenant in a command. The second would need an admin.
5. **`slack add` takes a tenant the ingest knows, and `slack remove` any name in the secret but that of a tenant with a config of its own.** So a cluster that has left can be cleaned up, and both commands have one rule for a config of a person's own: it is theirs, and the command names it. Tried on today's commands: such a config that loses the webhook it reads passes sync and check.
   - The cost: the place of such a tenant is taken out by hand, also where its config does not read it.
   - Rejected: to read whether the config still uses the webhook. The command would have to understand a file a person wrote.
   - Rejected: `slack add` takes any name, for a cluster to come. A typing mistake would be found only at the sync.
6. **`slack remove` brings the tenants' configs in line in the same run.** Otherwise a push before the sync leaves a config that reads a webhook that is gone, and the tenant has no Alertmanager.
   - Rejected: to name the sync instead.
7. **`slack list` lists every tenant, or the one named.**
   - Rejected: a tenant is required. Nobody could then see who has no Slack.
8. **`slack add` is refused where `mon` runs LGTM without the folder that holds its own files for it,** and names the folder. A sync derives no tenant config there, so a webhook would do nothing.
   - Rejected: to add it all the same. The command would say it gave Slack to a tenant when it did not.

## Shown at acceptance

**Live, in the `full` stage** (`tests/e2e/run full`, about 65 minutes on the dev platform). It has a receiver in the cluster that stands in for Slack, and its step `tenants` already gives a cluster added later its webhook and waits for the alert.

1. In the step `observability`, `slack add small hosts` takes the place of `secret new`. It moves behind the sync that lists LGTM, since `add` is refused before (`tests/e2e/full.sh:147` makes the secret first today). Then the fill, a sync, and `autark8s check` passes. The step `alerts` judges that both arrive.
2. In the step `tenants`, `slack add late`, the fill and a sync take the place of the `sops set` that types the name (`tests/e2e/full.sh:664`). The alert arrives at the webhook, which is the outcome.

The steps were read for this page, not run. All they need exists but the command.

**In a terminal, on a throwaway project:** `slack add`, the red check, the fill, the sync, `slack list` and `slack remove`, each with its output.

**What cannot be shown:**

- **A message in Slack itself.** The receiver takes Alertmanager's request; no stage has a Slack workspace, and the receiver's way out of the cluster is the stage's own.
- **`slack remove` on a running cluster.** No step takes a webhook away. The test holds that the config built is one Alertmanager takes and that it sends nowhere, and the step `tenants` shows such a config running.
- **A real v0.2 project.** The stage never holds one. Scenario 4 runs on files of that shape.

## Level of each scenario

| Scenarios | Level                                                                                                                                         | File                                        |
| --------- | --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| 1 to 7    | Go acceptance tests through the CLI, with the real sops: its output, the project's files, the offline build, and `amtool` for where alerts go | `cli/tests/ingest/slack_acceptance_test.go` |
| 1, 2      | also live, as above                                                                                                                           | `tests/e2e/full.sh`                         |

**Nothing in the repository keeps the builder from changing the test file:** no code owner, hook, permission or check covers it. As with the earlier iterations, the file says in its head that the builder does not change it, the brief names the commit it was approved at, and the reviewer compares it with that commit.

**No approved test becomes wrong,** found by searching and not by a run: they make the Slack secret with `secret new`, which still works.

### The proof, tried

At this branch's base, with throwaway tests that are not kept, on today's commands and the real sops.

| Scenario | What was tried                                                                                                                                                                                             |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1        | A Slack secret is made without a key. With an empty webhook and a sync, `sops-encrypted` is the one check that fails (`tofu-validate` left out). Once filled in and synced, the tenant's config is written |
| 2, 6     | sops adds an empty name to a secret that exists with an admin's key, and refuses to add or remove one without                                                                                              |
| 3        | LGTM reached without a folder of its own: the sync says that all is in line, and the check passes                                                                                                          |
| 5        | A webhook taken out without a sync fails `cluster-files`. A secret without a name left passes every check. A config of its own that reads a webhook that is gone passes sync and check                     |
| 4, 7     | Not tried: the commands don't exist. Today's sync already reads which names are filled in without a key, in a hand-written secret too                                                                      |
