Status: approved 2026-12-31

# LGTM comes with the ingest: scenarios

Iteration 11 of [the plan](../design.md#iterations). What was decided about it is in [the decisions](../../../observability/observability.md#how-lgtm-comes-to-its-cluster). ★ marks the critical scenarios, to be read one by one: a mistake there breaks a cluster's apps, starts a second stack, or changes a project that asked for nothing.

- **`mon`** is the cluster the project's ingest names. `prod` is another cluster that sends to it.
- **The stack** is LGTM. **Its folder** is `kubernetes/mon/apps/lgtm/`, with its alert rules in `kubernetes/mon/configs/platform-monitoring/lgtm/`.
- **Listed** means that `mon`'s `apps` and `platform-monitoring` kustomizations have the line `lgtm`, so Flux applies the stack.
- **Waiting** means that the folder is there and the stack is not listed.

## What the stack waits for

All of it is read from the project's files. Each thing still missing gets one line, with its file and what to do.

| What                                        | Is there when                                                                                                                                                          | The line also says                                                                   |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| The shared gateway                          | `mon` takes `infra:envoy-gateway`, also through a folder of my own                                                                                                     | `autark8s cluster component add mon infra:envoy-gateway`                             |
| Every file the folder's kustomization names | the file exists, a patch included. My list counts, not the starter's: a file I took out of it is not asked for                                                         | for a secret: its keys, and the `autark8s secret new` command that makes it          |
| Each secret, filled                         | every key the stack reads from it has a value                                                                                                                          | the empty or missing key, and `sops edit <file>`                                     |
| The object store                            | in `object-storage.yaml`, the endpoint and each of the three buckets has a value other than the starter's; in `object-storage-egress.yaml`, the starter's host is gone | which of the values it is                                                            |
| The list of the ingest's users              | a command made it, or can make it in this run                                                                                                                          | that an admin runs `autark8s cluster sync mon`, or that no writer has a password yet |

The region is not judged, as `region-1` may be a real one. The two files of the object store are not compared with each other.

## Scenarios

**★ 1. Stating the ingest brings its stack**

- **Given** a project with `mon` and `prod`, whose `mon` has the gateway and no stack
- **When** I go through the steps, and never add `app:lgtm`
- **Then** each step gives what the table says

| Step                                                             | Then                                                                                                                                                             |
| ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `observability set --cluster mon`                                | the folder is there, nothing is listed, and what is missing is named. `mon` runs no Alloy yet                                                                    |
| I fill in the object store and the secrets, and sync `mon`       | in that one sync: the stack is listed, the list has every writer's password, `mon` runs its own Alloy, and the tenants and periods are there. `mon`'s apps build |
| I sync again                                                     | nothing changes, and `autark8s check` passes                                                                                                                     |
| or: the folder was already filled when I ran `observability set` | that one run does all of the second step                                                                                                                         |

**★ 2. A stack that waits breaks nothing and says what it waits for**

- **Given** a folder where everything is filled in but what the table says
- **When** I sync `mon`
- **Then** nothing is listed, `mon`'s apps build as before, and the output names that thing and no other
- **And** `autark8s check` passes, but for the empty value, and its output has the same line

| What is missing                                            | Named                                                                                                                |
| ---------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| the gateway                                                | the command that adds it                                                                                             |
| the file of the object store's key                         | the file, its two keys and the command that makes it                                                                 |
| a value in that file                                       | the file and the key. `autark8s check` fails on an empty value in a secret, as it does today                         |
| a file that holds other keys than the stack reads          | the file and the keys it lacks                                                                                       |
| one bucket, still the starter's                            | the file and that bucket                                                                                             |
| the endpoint in the egress policy alone                    | that file                                                                                                            |
| the dead man's switch's secret                             | the file, its key and the command. If I take its line out of the folder's kustomization instead, the stack is listed |
| a key that opens the writers' passwords: I am not an admin | that an admin runs `autark8s cluster sync mon`. When one does, the stack is listed                                   |
| any writer's password: `mon` is alone, and no host has one | that no writer has a password yet, and `autark8s host configure`, which makes the hosts'                             |

**3. The commands write the folder, and never over a file of mine**

- **Given** a project that states `mon` as its ingest and has no folder
- **When** I run a command of the table
- **Then** it does what the table says
- **And** a file that is already in the folder stays as it is, whatever the command

| Command                                                                                 | The folder                                                         |
| --------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| `cluster sync mon`, `cluster signal add` or `remove` for `mon`, `observability set`     | written on a yes, with the command's other changes                 |
| `cluster sync mon --files-only`, or `cluster add mon` where the ingest was stated first | written at once                                                    |
| the same commands for `prod`                                                            | not written, and nothing is listed for `mon`                       |
| `cluster sync mon --check`, `autark8s check`                                            | not written: the check fails and names `autark8s cluster sync mon` |
| any of them, in a project whose ingest is outside it, or that states none               | not written                                                        |

- **When** the folder holds only a secret I made beforehand, and I sync `mon`
- **Then** the starter's other files are added beside it

**★ 4. One stack at a time after the ingest moves**

- **Given** `mon` runs the stack, and `prod` has the gateway
- **When** the project's ingest moves to `prod`, and I go through the steps
- **Then** each step gives what the table says

| Step                                                        | Then                                                                                                                                                               |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `observability set --cluster prod`                          | `prod` gets its folder. `mon`'s stack stays listed, its folder and periods as they were                                                                            |
| I fill in `prod`'s folder, and sync `prod`                  | nothing is listed for `prod`. The output names `mon`'s stack and the line to take out, `lgtm` in `kubernetes/mon/apps/kustomization.yaml`. `autark8s check` passes |
| I take that line out, and sync `prod`                       | the stack is listed for `prod`, with all that scenario 1 lists. `mon` gets none back                                                                               |
| or: both clusters already listed a stack when I sync either | both stay listed: no command takes one out                                                                                                                         |

**★ 5. A project that runs the stack sees no change**

- **Given** `mon` runs the stack, and the project is as the table says
- **When** I sync `mon`, and run `autark8s check`
- **Then** no file changes, nothing is written or listed a second time, and nothing is named as missing

| The project                                                      |
| ---------------------------------------------------------------- |
| as `component add app:lgtm` made it in an earlier release        |
| `mon`'s apps list a folder of my own, which takes in `apps/lgtm` |
| its object store still has the starter's values                  |
| I took the stack's line out of `platform-monitoring`             |
| I took the gateway's line out after the stack was listed         |

- **And** where a folder of my own takes in the platform's stack and there is no `apps/lgtm`, I get no starter file and no line either. The first sync writes only the list of users there, as today.

**★ 6. The line I take out comes back while the ingest names the cluster**

- **Given** `mon` runs the stack, and its folder is filled in
- **When** I take its line out of `mon`'s apps, and do what the table says
- **Then** the outcome is the table's, and the files of the folder are as I left them

| Then I                                                   | Outcome                                                   |
| -------------------------------------------------------- | --------------------------------------------------------- |
| run `autark8s check`                                     | it fails and names `autark8s cluster sync mon`            |
| sync `mon`                                               | the line is back, once, and the stack is as before        |
| run `observability unset`, then sync `mon`               | the project has no ingest, and the line stays out         |
| run `observability set --url <address>`, then sync `mon` | the ingest is outside the project, and the line stays out |
| leave the line in and run `observability unset`          | it is refused and names the line, as today                |

**7. `component add` points to the ingest, and Radar can still be added**

- **When** I run a command of the table
- **Then** it does what the table says, and a refusal changes no file

| Command                                                 | Outcome                                                                                |
| ------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `cluster component add mon app:lgtm`, stack or no stack | refused: it names `autark8s observability set --cluster mon`                           |
| `cluster component add mon app:radar`, stack listed     | added, also where I reach the stack through a folder of my own                         |
| `cluster component add mon app:radar`, stack waiting    | refused: Radar needs the stack, and `autark8s cluster sync mon` says what it waits for |

**★ 8. A v0.2 project goes through the update**

- **Given** a v0.2 project of the table
- **When** I run `autark8s update` to v0.3.0, and then sync the ingest's cluster
- **Then** the outcome is the table's, and in no row does a cluster's apps stop building

| The v0.2 project                                       | The update                                                           | The first sync                                                                                                      |
| ------------------------------------------------------ | -------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| its ingest's cluster runs the stack                    | leaves the stack and its folder listed as they were                  | changes nothing                                                                                                     |
| it reaches `apps/lgtm` through a folder of its own     | the same                                                             | changes nothing                                                                                                     |
| it states a cluster as its ingest, which runs no stack | writes no folder, and `autark8s check` then fails and names the sync | writes the folder, lists nothing and names each missing thing, the gateway among them. `autark8s check` then passes |

## Choices

The design leaves these open. The scenarios are written as recommended.

1. **An empty Slack key does not hold the stack back.** The design says "each secret among them is filled", and sync itself lists the Slack file. But a tenant without a webhook is allowed.
   - Alternative: the rule to the letter. A stack whose line was taken out would then not come back until every tenant has a webhook.
2. **`autark8s check` passes when only the list of users is left to make,** and says that an admin syncs. It runs without a key, so it can't tell whether a sync could make the list.
   - Alternative: to fail once the rest is there. It would remind an admin, but keep the check red for everyone who can't fix it.
3. **A folder without a kustomization gets the starter's missing files.** That is what someone has who made a secret first. With a kustomization in it, the folder is mine: a missing file is named, not written.
   - Alternative: to name the missing kustomization. No command could then make it, short of deleting the folder.
4. **Only a command that writes the files of the ingest's own cluster writes the folder and lists the stack.** A sync of `prod` does neither.
   - Alternative: any cluster's sync, as for the tenants. A change to one cluster would then start a stack on another.
5. **After a move the new cluster gets its folder at once,** though the old stack is still listed, so that it can be filled in before the old one goes. Only the line in `apps` counts as a stack. A line left in `platform-monitoring` holds nothing back.
   - Alternative: no folder until the old line is out. The time without a stack would then include the filling in.
6. **The sign-in's values and the dead man's switch's host are named as still to do, and don't hold the stack back,** while it waits. `component add` prints them today, and nothing else would.
   - Alternative: to leave them to the page. Then a stack comes up that nobody can sign in to, with no word of it.
   - With the recommendation, "no other" in scenario 2 means no other thing the stack waits for.
7. **A cluster that adds to its own Alloy is still refused as the ingest until its stack can be listed,** as today. The message says to take the addition out, and to put it back once the stack is listed. With a filled folder there is no refusal.
   - Alternative: to write the folder all the same and drop the refusal. The addition would then build against an Alloy that is not there, which breaks the cluster's controllers.

### Approved tests that this iteration makes wrong

They run `component add ... app:lgtm`, which is now refused, on projects without a gateway and with the starter's buckets. Found by reading, not by a run. The specification agent changes them together with the new acceptance tests, not the builder. What they hold stays, but for the third.

- **`tenants_acceptance_test.go`:** the helper that gives a cluster LGTM. The tests of the tenants and of the periods all use it, and so does "take the last signal out" in `cluster_signal_acceptance_test.go`. "LGTM comes last" also expects the old command in the output.
- **`passwords_acceptance_test.go`:** the helper that gives the project a receiver, which `passwords_hosts_acceptance_test.go` uses too.
- **`passwords_acceptance_test.go`, "a writer before the receiver":** it expects the old command to be named, and the list to be made by it. Here the sync that lists the stack makes the list.
- **`observability_acceptance_test.go`, "dropping breaks nothing":** two rows add LGTM with the command.

The three update acceptance tests start from a stack that is already listed, so they stay. The builder's own tests that run the command are the builder's to change, and so is `tests/update-journey/make/v0.3.0`.

## Not covered

- **A stack that is not the platform's,** on a cluster that the project names as its ingest. The files can't tell it from no stack, so it gets the folder. The way out is to state it by its address, `observability set --url`; its passwords are then made by hand. The release note says so.
- **A v0.2 stack with no `apps/lgtm` at all, through the update.** The update already stops there when the project has a cluster `ci`, and says to make that folder. Scenario 5 holds the sync.
- **A mistake in a file I filled in,** such as a broken patch. The stack is listed, and `autark8s check` fails on the build, as for any app.
- **The folder left behind** when the ingest moves or goes while its stack waits. It stays, and nothing uses it.
- **The dead man's switch as an option,** Slack by command and retention by command: other changes.
- **The words of the lines,** the command's help and what the shell completes: the builder's.

## The proof, tried

At `6418c4b3`, with throwaway tests that are not kept, on today's commands.

| Scenario | What was tried                                                                                                                                                                                                                                                                                                                                       |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1, 5     | The test project takes the gateway, its secrets are made and filled with the real sops, and with the stack listed all checks but `tofu-validate` pass. `observability set` makes the hosts' password, so there is a list to make even where `mon` is alone                                                                                           |
| 2        | A starter folder that is not listed and lacks its secrets passes the same checks. A secret with empty values fails `sops-encrypted`. A check that passes can print a line, as one about the periods does today. A key that opens nothing has its helper                                                                                              |
| 3        | Not run: no command writes the folder yet. The helper that compares every file of the project exists                                                                                                                                                                                                                                                 |
| 4        | `observability set` moves the ingest and names the old stack's line. A later sync does not name it today                                                                                                                                                                                                                                             |
| 5        | A folder of my own that takes in `apps/lgtm` counts as the stack, and a sync changes nothing. One that takes in the platform's stack directly counts too: the first sync writes the list of users into `apps/lgtm`, the next changes nothing, and the checks pass                                                                                    |
| 6        | With the line out, `cluster sync mon --check` fails today too, over Alloy, and `observability unset` goes through                                                                                                                                                                                                                                    |
| 7        | Radar is refused without the stack and added with it. It is refused today where the stack is reached through a folder of my own, which scenario 7 changes                                                                                                                                                                                            |
| 8        | The second and third projects were made from the update's fixtures, and updated. With the folder of its own, the sync changes nothing. Without a stack, the update states the cluster as the ingest, `cluster-files` fails until the sync, and passes after it; that fixture has no gateway. The first is what `ingest-update-acceptance` runs today |

**What does not exist yet, and comes with the acceptance tests:** a helper that brings a stack up by the steps of scenario 1. The tests above then use it in place of the old command.

## Where the tests go

| Scenarios | File                                                      | Level                                                                       |
| --------- | --------------------------------------------------------- | --------------------------------------------------------------------------- |
| 1 to 7    | `cli/tests/ingest/lgtm_acceptance_test.go`                | Go, through the CLI: its output, the project's files, and the offline build |
| 8         | `mise-tasks/tests/manage-projects/lgtm-update-acceptance` | bats, with the updater and the fixtures of the other update tests           |

Nothing in the repository keeps the builder from changing them. Each file says in its head that the builder does not, the brief names the commit they were approved at, and the reviewer compares the files with that commit.

## What no test can show

The `full` stage (`tests/e2e/run full`) already follows these steps in its step `observability`: it makes the buckets, states the ingest, adds `app:lgtm`, fills in the files, syncs, checks and pushes. The change is small: the line that adds `app:lgtm` becomes a look at the waiting stack. All it needs exists on the dev platform. It was read for this page, not run.

| What                                                                        | How it is looked at                                                                                                                                                                                                                                                    |
| --------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **One sync brings up a stack that runs**                                    | In the step `observability`: after `observability set` nothing is listed and each missing thing is named; after the files are filled, one sync lists the stack. The steps after it, from `certificates` to `host-stops`, then judge the running stack as they do today |
| **A bucket that is not there, a wrong credential, no default StorageClass** | Nowhere: the files can't show them, the stack is listed and its pods wait. The page says so                                                                                                                                                                            |
| **That a missing gateway would stop the cluster's apps**                    | Nowhere: read, not run. The stack waits for the gateway either way                                                                                                                                                                                                     |
| **A move from one running stack to another**                                | Nowhere: the stage has one cluster. When both changes are pushed at once, the old stack may still hold the name for a while as the new one starts                                                                                                                      |
| **A running v0.2 stack through the update**                                 | Not on this stage, which never holds a v0.2 project. It is looked at on the release candidate                                                                                                                                                                          |

## Shown at acceptance

1. A new project from `observability set` to a listed stack: each command, its output and what is still missing.
2. A move of the ingest, with the line to take out, and the new stack after it.
3. A v0.2 project with a stack and one without, before and after the update and the first sync.
4. The `full` stage's result.
5. The observability page without `component add ... app:lgtm`, and the release note.
