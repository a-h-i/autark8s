Status: approved 2026-12-28

# No tenant's password is made by hand: scenarios

Iteration 4 of [the plan](../design.md#4-no-tenants-password-is-made-by-hand). What was decided about it is in [the decisions](../decisions.md#passwords). It takes in [#1680](https://github.com/a-h-i/autark8s/issues/1680), by the maintainer's decision of 2026-12-28. ★ marks the critical scenarios, to be read one by one.

- **The ingest** is the cluster of the project that `observability.ingest.cluster` names, also when a `url` gives its address. A `url` alone is an ingest outside the project.
- **A writer** is a cluster that sends to the ingest, or the hosts together. The ingest's own cluster needs no password, and neither does one that sends no signals or lists Alloy itself.
- **The ingest's list** is the file of users and password hashes that the ingest accepts.

## What each command does

No command and no flag is new. This table is what the scenarios assume; what the design left open in it is under [Choices open](#choices-open).

| Command                                                         | Makes a missing password for             | Brings into the ingest's list        | Writes                                      |
| --------------------------------------------------------------- | ---------------------------------------- | ------------------------------------ | ------------------------------------------- |
| `cluster sync` of a writer, `cluster signal add`, `cluster add` | that cluster                             | that cluster                         | as today: on the yes, `cluster add` at once |
| `cluster sync` of the ingest's cluster                          | nobody                                   | every writer that has a password     | as today: on the yes                        |
| `observability set --cluster`                                   | every cluster that writes, and the hosts | every writer                         | as today: on the yes                        |
| `cluster component add <ingest> app:lgtm`                       | nobody                                   | every writer that has a password     | as today: at once                           |
| `host add`                                                      | the hosts                                | the hosts, when it made the password | as today: at once                           |
| `host install`, `host configure`                                | the hosts                                | the hosts, when it made the password | on the yes, before the hosts change         |

- **Each file is named** as every other file a command writes: `would create` or `would change` before, `created` or `changed` after. The ingest's list is named although it is in another cluster's folder.
- **No command prints a password** or its hash.
- **A new address:** `observability set`, and a `cluster sync` that finds the address edited by hand, name the credentials that would go to it, before they ask.
- **`cluster sync --files-only`** writes without asking, as today. **`--check`** fails on a writer without a password and names the file.

## Scenarios

### The first use, in both orders

**★ 1. A new cluster gets its password, and the ingest accepts it**

- **Given** a project whose ingest `mon` has LGTM, and a cluster `ci` that lists signals and has no password: its credential file is missing, or is there with empty values
- **When** I run `autark8s cluster sync ci` and say yes
- **Then** `ci` has a credential with the user `ci` and a long random password, and runs Alloy
- **And** the ingest's list accepts that user with that password, and accepts every other user as before
- **And** the output names both files and shows no password

**★ 2. A writer set up before there is a receiver is accepted once there is one**

- **Given** a project that names `mon` as its ingest, where `mon` has no LGTM or does not exist yet
- **When** I sync `ci` and configure a host
- **Then** both have their password, and each command says that the ingest learns it when LGTM is added to `mon`
- **When** I later add LGTM to `mon`
- **Then** the ingest's list accepts `ci` and the hosts with the passwords they already have, and I am not asked to make that file

**★ 3. The hosts get their password from the command that sets them up**

- **Given** a project whose ingest is its own cluster, and no password for the hosts
- **When** I run `autark8s host configure host-1`
- **Then** its dry run runs to the end, and says that it would make the hosts' password
- **When** I say yes
- **Then** the password is made, the host's Alloy sends with it, and the ingest's list accepts the user `hosts` with it
- **And** a second host set up later gets the same password

### What must not change

**★ 4. A project that has its passwords keeps them**

- **Given** a project whose clusters and hosts have passwords made by hand, and whose ingest accepts them
- **When** I sync each cluster, configure the hosts and state the same ingest again
- **Then** no credential and no line of the ingest's list changes, users that are no part of the project included

**★ 5. A run that only shows changes writes no secret**

- **Given** a writer without a password
- **When** I run `cluster sync`, `observability set` or `host configure`, and say no, or run it outside a terminal without `--apply`
- **Then** it names the files it would make or change, and no file of the project is different afterwards

**6. A credential with a user of its own stays in a person's hands**

- **Given** a cluster `ci` whose credential has the user `ci-old`, and an ingest that accepts it
- **When** I sync `ci`, or the ingest's cluster
- **Then** the credential and the ingest's list stay as they are, and the command says that this user's line is kept by hand

### When the two sides differ

**7. The ingest follows the writer**

- **Given** a cluster `ci` whose password is not the one the ingest's list has for it, or for which the list has no line
- **When** I sync `ci`, or the ingest's cluster
- **Then** the ingest accepts `ci` with the password `ci` has, and every other user as before
- **And** the credential of `ci` is not changed

### The refusals, and where it can't

**★ 8. An ingest outside the project gets no made-up password**

- **Given** a project whose ingest is an address outside it, and writers without a password
- **When** I sync a cluster, or run `host install` or `host configure`
- **Then** no password is made. The cluster runs no Alloy and the sync names the file to make, and the host command stops before its dry run and says how to set the password, as today

**9. Without an admin's key, the writer gets its password and the ingest learns it later**

- **Given** an ingest that has its list, a cluster `ci` with no credential file, and no key on my machine that opens the project's secrets
- **When** I run `autark8s cluster sync ci --files-only`
- **Then** `ci` has its password, the ingest's list is as it was, and the command says that an admin brings it in with `autark8s cluster sync mon`
- **When** an admin runs that
- **Then** the ingest accepts `ci`

**10. No cluster takes the hosts' name**

- **Given** any project
- **When** I run `autark8s cluster add hosts`
- **Then** it refuses before it writes a file, and says that `hosts` is the user all hosts send with

### When the ingest's address changes

**★ 11. I see which passwords would go to a new address while I can still say no**

- **Given** a project where `ci` and the hosts have passwords, and whose ingest moves to another address, or was dropped and is now stated again
- **When** I run `autark8s observability set` with the new address
- **Then** before it asks "make these changes?" it names the credential of every cluster that has one, but for the new ingest's own cluster, and the hosts' password, and says that the new address will be sent them
- **And** a no leaves every file as it was, and a yes keeps the credentials as they are, so an ingest that takes the same ones needs no edit
- **And** a `set` that changes nothing names none of them

**12. An address edited by hand is noticed by the sync**

- **Given** the same project, where I changed the ingest's address in `autark8s.yaml` myself
- **When** I run `autark8s cluster sync ci`
- **Then** it names the same credentials, before it asks. With `--files-only`, which never asks, it names them and writes

## Choices the maintainer approved

Approved with the scenarios on 2026-12-28.

1. **`observability set` makes the passwords of the clusters too, not only the hosts'.** The design names only sync for a cluster. Recommended: `set` writes the same files as a sync of each cluster, and an exception would leave them different. The same goes for `cluster add` and `cluster signal add`.
   - It contradicts an approved test of iteration 1. In `TestObservabilityAcceptanceStateTheIngest`, "a cluster that does not exist yet" expects a cluster without its credential to run no Alloy and the file to be named. Your yes changes that case.
2. **A host command makes the password after the yes, never for the dry run.** The dry run says it would, and gives Ansible a stand-in, as `host install` does with a new disk passphrase. The alternative, to write the file first, leaves a changed project after a no.
3. **`host configure` does not look at the ingest's list when the password is there already.** The sync of the ingest's cluster does. The alternative makes every host run decrypt a cluster's file.
4. **A password made by hand is kept, and its line follows it** (scenarios 4 and 7). So changing a password by hand is one `sops edit` of the writer's file and a sync.
5. **A credential with empty values holds no password** where the ingest is the project's own, and is filled in. That needs an admin's key; without one the command stops and names the file. For an ingest outside the project an empty file counts as a credential, as today: changing that is not needed here.
6. **A user that is not the cluster's name: nothing is touched, and the command says so** (scenario 6). The alternative is to follow the user it finds. Two clusters with one user and two passwords would then overwrite each other's line at every sync, and a cluster with the user `hosts` would lock the hosts out.
7. **No LGTM on the ingest yet:** the command that makes a password says that the ingest learns it when LGTM is added, and gives the command. Later syncs of that writer say nothing. Adding LGTM needs nobody to remember anything.
8. **Adding LGTM without an admin's key** adds LGTM as today, and names the ingest's list as left, with the sync that makes it. Recommended over a refusal, since adding a component needs no key today. In the same way, a `cluster sync --files-only` without a key that has no password to make works as today and stays quiet, although it can't compare the two sides.
9. **`hosts` is refused by `cluster add` in this iteration.** From here on a command would write two writers to one line. A cluster that already has the name gets no password made and its line is left alone, with a message: refusing its sync would stop a cluster that works.
10. **`cluster sync --check`, and so `autark8s check`, fails on a writer without a password.** Today such a project passes, and its cluster silently sends nothing. The release note has to say so. It can't see a line that is out of step, because it runs without a key.
11. **A new writer's alerts.** A tenant without an Alertmanager config loses its alerts, and no alert reports that. Today the password step leads a person to the runbook that adds the config; this iteration takes that step away. Recommended: a command that makes a cluster's password names the runbook while the ingest has no `alertmanager/<cluster>.yaml` for it, until iteration 5. The alternative is to release 4 only together with 5.
12. **A move from the project's own ingest to one outside it only names the passwords; it does not refuse.** The old ingest may still take them, so whoever runs the new address could write there as that tenant. Recommended all the same:
    - Nothing is sent by the yes itself. The clusters send after the commit is pushed, and a host after its next `host configure`, so the line comes in time and says to replace a credential before either.
    - The command can't tell a password it made from one made by hand, nor whether the new ingest takes it. A refusal needs a flag to pass it, and breaks the move that needs no edit.
    - What would change my mind: a move where the line was read past. Then a refusal with a flag, for this one direction.
13. **The hand edit is covered, by the sync** (scenario 12). The settings file that a sync writes holds the address of the last run, so the sync can compare, with no new record. The same comparison covers a `set` that broke off halfway. The first sync after the edit names every cluster's credential and the hosts', since later ones find the address already written.

## Not covered

- **Rotation,** by decision.
- **A tenant's Alertmanager config and its place in Grafana:** iteration 5.
- **Taking a line out.** A cluster that is gone, or that stops sending, keeps its line, and its password is still accepted until a person removes it. That is so today.
- **Two branches that each add a writer** both change the one encrypted list, and git reports a conflict in it. Taking either side and syncing the ingest's cluster brings back every line, by scenario 7. This goes in the runbook, not in a test.
- **Moving the ingest to another cluster of the project:** scenarios 2, 7 and 11 hold for the new one.
- **`host configure` straight after a hand edit, with no sync between.** It sends the hosts' password to the new address without a word. `autark8s check` fails on such a project until a sync has run, and that sync names the password. A comparison in the host commands would be a second place for the same message.
- **An inventory of one's own,** given with `ANSIBLE_INVENTORY`: it brings its own password, as today.

## The proof, tried

With today's CLI at `193cf740`, on a throwaway project with a key made for it, and sops 3.13.3. The fixture `forgejo` can't carry these tests, because nobody holds its keys. The CLI's test helper `newIngestProject` makes a project with a key of its own.

| Scenario | What was tried                                                                                                                                                                                                                                       |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1, 7     | An empty credential file was filled in with sops. A line was added to an encrypted list, the other line stayed, and `htpasswd -v` accepted the user with the password                                                                                |
| 2        | `observability set` with an ingest that does not exist, then `cluster add` of it and `component add app:lgtm`: each runs, and names what is missing today                                                                                            |
| 3        | On the AlmaLinux container of `alloy-ingest-acceptance`, a dry run passes with a stand-in password, on a host without Alloy and on one that runs it, and the stand-in is not on the host after. The password and the address were given by hand      |
| 4, 6     | Not run by themselves: they need the files of 1 and a comparison before and after, which the test helpers have                                                                                                                                       |
| 5        | `observability set` and `cluster sync` run without `--apply` in the existing tests. A full `cluster sync` stops at the stub of OpenTofu in this project; the stubs of `newSyncProject` go further but replace sops, so the test needs the two joined |
| 8        | `host configure` stops today, and the existing acceptance tests cover it with an ingest outside the project. They stay as they are                                                                                                                   |
| 9        | sops makes a new encrypted file without a private key, and refuses to change one that exists                                                                                                                                                         |
| 10       | `cluster add hosts` succeeds today, so the test fails for the right reason                                                                                                                                                                           |
| 11       | Run in each way the issue lists. Only a direct move names the cluster's file, and after the files are written; its dry run names nothing. After `unset` and `set`, nothing is named. The hosts' password is never named                              |
| 12       | After a hand edit, `cluster sync --files-only` changes the address in the settings file and names nothing. The file held the old address until then                                                                                                  |

## What no test can show

- **That the gateway accepts the password, and telemetry arrives.** The tests check the list with `htpasswd`, not with Envoy Gateway. Looked at on the dev platform's whole-cluster stage, which is being built: a second cluster and a host send, and their series and logs are found in their tenants, with no password typed or copied.
- **That a writer runs well while there is no receiver.** The dev platform's `init` stage has an ingest that does not answer, and judges that Alloy is Ready there. The whole-cluster stage should set the writers up first and add LGTM after, so that both orders are seen live.
- **That a running gateway takes in a new line** without a restart. Looked at in the same run, with a second writer added once the first one sends.

## Shown at acceptance

1. A new project where a cluster and a host are set up first and LGTM is added after, then a second cluster: every command, its output and the files it changed.
2. The whole-cluster stage's result: the telemetry of the second cluster and of the host, found in their tenants.
3. A project with passwords made by hand, before and after a sync of each cluster with its admin's key, with no difference. The reference project can't show it, because nobody holds its keys.
4. The tenant runbook without its password steps, and the release note.
