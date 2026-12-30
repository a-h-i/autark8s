Status: draft

# Clusters sign in with tokens: scenarios

Iteration 7 of [the plan](../design.md#7-clusters-sign-in-with-tokens). What was decided about it is in [the decisions](../decisions.md#how-writers-sign-in). ★ marks the critical scenarios, to be read one by one: a mistake there loses telemetry, or opens the ingest to a writer that should not get in.

- **The ingest** is the cluster that runs LGTM, called `mon` below. `prod` and `dev` are other clusters of the project.
- **A token** is what a cluster signs in with. The cluster makes it and renews it itself.
- **A cluster's key** is the public half of its service account key, a file of the project in clear. It checks the cluster's tokens and can't make one.
- **A password** is a cluster's credential file with a value in it, as today.

## What a person meets

No command and no flag is new. What the design left open here is under [Choices made](#choices-made).

| Command                                                                          | What is new                                                                                |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `cluster add`                                                                    | writes the cluster's key. Makes no password where the ingest is a cluster of the project   |
| `cluster sync <cluster>`, with an admin's age key                                | writes the cluster's key again from its Talos secrets, as it does the Kubernetes CA        |
| every command that derives the ingest's tenants, `cluster sync --files-only` too | brings the keys the ingest accepts in line, without an age key. Says what scenario 6 lists |
| `cluster sync --check`, `autark8s check`                                         | fail while those keys are behind the project, and on a key that is not valid               |
| `autark8s update` to v0.3.0                                                      | writes the key of every cluster, which needs an admin's age key once                       |

## Scenarios

**★ 1. A new cluster signs in with its token, and nobody makes anything**

- **Given** a project whose ingest `mon` runs LGTM, and no admin's age key at hand
- **When** I run `cluster add prod`
- **Then** `prod` sends every signal it states, and its alert rules, with its token and as the tenant `prod`
- **And** the ingest accepts `prod`'s key, `prod` has no credential file, and the ingest's password list is as it was
- **And** a sync of any cluster changes nothing more, and `autark8s check` passes

| The project                                            | Outcome                                                                 |
| ------------------------------------------------------ | ----------------------------------------------------------------------- |
| `mon` gets LGTM after `prod` was added                 | `prod` sends with its token, and `mon` accepts its key once it has LGTM |
| `prod` states no signals, and gets its first one later | its key is accepted from then on                                        |
| the ingest is `mon` at a `url` of its own              | the token is made for that address                                      |
| it has 17 such clusters                                | each is accepted: one policy of the gateway takes 16                    |
| the ingest is outside the project                      | as today: a password, put in by hand                                    |

**★ 2. The ingest takes a token only for the tenant it belongs to**

- **Given** `mon` accepts the keys of `prod` and `dev`
- **When** a request comes in as the table says
- **Then** the ingest answers as the table says, on each path a writer uses, and a refused request reaches no store

| The request                                                                             | Answer            |
| --------------------------------------------------------------------------------------- | ----------------- |
| `prod`'s token, for the tenant `prod`                                                   | taken, as `prod`  |
| `prod`'s token, for `dev`, for `hosts`, for no tenant, or for `prod` and `dev` together | refused           |
| the token of another service account of `prod`, or one made for another address         | refused           |
| a token that has ended, or whose key the project does not have                          | refused           |
| a token that says it is `prod`'s and is signed by `dev`                                 | refused           |
| no token and no password, or a wrong password                                           | refused, as today |

**★ 3. A key that is not valid never reaches the ingest**

- **Given** a cluster's key that is empty, cut short, has a merge conflict in it, or is a private key; or one that is missing, for a cluster that signs in with a token
- **When** I run `autark8s check`, or a command that derives the ingest's tenants
- **Then** it stops, names the file and the cluster, and says that an admin's sync of that cluster writes the key again. No file changes, and a private key is not printed
- **And** `autark8s check` also refuses what is wrong only in what `mon` builds: a broken derived file, which a sync writes anew, or a patch of my own in its LGTM

A key set that is not valid would stop the whole ingest, for writers with a password too.

**★ 4. Who signs in with a password today goes on with it**

- **Given** a cluster with a password, a cluster whose credential has a user of its own, one that lists the platform's Alloy itself, the hosts, a writer from another project, and a cluster of a project whose ingest is outside it
- **When** I run any command, and the ingest accepts tokens beside passwords
- **Then** each sends as before, its credential is as it was, and the ingest's password list still has its line
- **And** the commands still make the hosts' password when there is none

**★ 5. I move a cluster from its password to its token**

- **Given** `prod` with a password, and its key at the ingest
- **When** I sync `prod`
- **Then** an info line says that `prod` still signs in with a password, which file to delete to move it, and to do so only once `mon` runs a release that takes tokens and has `prod`'s key
- **When** I delete that file and sync `prod`
- **Then** `prod` signs in with its token, no new password is made, and nothing of `prod` lists the file any more
- **And** the command says that the old password still opens the ingest until its line is taken out of the list, and names the list

**★ 6. Where the ingest lacks a writer's current key, I am told what to do**

- **Given** `mon` runs LGTM, and `prod` signs in with its token
- **When** I make the change in the table
- **Then** the command's info line names `prod`, the ingest's cluster `mon`, that the change has to be committed and pushed before `mon` has it, and what holds until then. The command goes on as for any other change

| The change                                                                                  | Until `mon` has it                                                       |
| ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `cluster add prod`, or the first signal of a cluster that had none                          | `prod` is refused, and loses logs after some minutes                     |
| `prod`'s service account key is another one in its Talos secrets, and an admin syncs `prod` | the same. The line comes before the question, as the sync changes `prod` |
| `prod`'s `api_hostname` is another one, and I sync a cluster                                | the same                                                                 |
| `prod`'s files are taken out of the project, or its last signal, and I sync a cluster       | `prod`'s key still opens the ingest                                      |
| `observability set` names another cluster of the project, which runs LGTM                   | every cluster that signs in with a token is refused there                |

- **When** I make such a change by hand and run no sync
- **Then** `autark8s check` fails until the derived keys are in line. It says the same, and names `autark8s cluster sync mon --files-only`
- **And** neither says anything while the keys are in line

**★ 7. The update gives each cluster its key, and moves no writer**

- **Given** a v0.2 project whose ingest runs LGTM, with clusters that sign in with a password
- **When** I run `autark8s update` to v0.3.0 with an admin's age key
- **Then** every cluster has its key in the project, the ingest accepts the keys, and every writer still signs in with its password
- **And** a sync afterwards changes nothing and needs no age key, and `autark8s check` passes
- **When** I run it without a key that opens a cluster's Talos secrets
- **Then** it stops, names each such file and whose key it needs, and `--continue` goes on where that key is

**★ 8. A refused writer waits, and I hear which one it is**

- **Given** `mon` runs LGTM
- **When** the ingest refuses `prod`'s token, for any reason of scenario 2
- **Then** it answers 503, so `prod` keeps what it has and sends it again
- **And** after 15 minutes without an accepted request an alert of `mon`'s names `prod`, and says to look whether `mon` has its key
- **And** no alert names a tenant that is no cluster of the project, or fires for a cluster that sends no requests at all

## Choices made

Each is a recommendation, and the scenarios assume it.

1. **A cluster with a password keeps it until a person deletes the file; the update switches no writer.** The first time, a 503 does not help: until `mon` runs the release it has no token route, and answers a token with 401, which Alloy drops. One merge reaches every cluster, and `mon`'s ingest is in the last of its Flux layers while a writer's Alloy is in the first.
   - The alternative: the update switches every cluster at once. Nobody deletes a file, and each cluster loses what it sends until `mon` has caught up.
2. **The info line asks for a sync only where one is left to do.** The keys are public, so the command that causes the change brings `mon`'s files in line itself, as it does the tenants. What is left is the commit and the push, and that is what the line says. `autark8s check` names the sync.
   - The alternative: always name the sync, as the decision reads. It is simpler, and sends people to a command that changes nothing.
3. **`autark8s check` does not see a service account key that changed in the Talos secrets,** since it has no age key. The admin's sync does, and says it.
   - The alternative: compare when a key is at hand. The same check would then pass for one person and fail for another.
4. **A changed key replaces the old one at the ingest.** `prod` is refused from its sync until `mon` has the new key.
   - The alternative: keep both for a while. It closes that gap, and something has to remember the old key and take it out. No command changes this key today.
5. **The update writes the key of every cluster, also in a project without an ingest of its own.** Stating one later then needs no admin.
   - The alternative: only where the ingest is a cluster of the project. It spares the others an age key now, and `observability set` would need it later.
6. **A cluster that moves to its token leaves its line in the password list,** as a cluster that is gone does today. Iteration 9 removes the list.
   - The alternative: sync takes the line out. It needs an admin's age key.
7. **The alert goes by the name in a refused request,** which nobody has proven. A stranger who writes `prod` there can make it fire only while `prod` itself is not accepted.
   - The alternative: alert when nothing arrives from a cluster. It can't be faked, and fires for each cluster that is added and not yet built, or switched off on purpose.

### Approved tests that this iteration makes wrong

Found by reading. The specification agent changes them with the new acceptance tests, not the builder.

- **`passwords_acceptance_test.go`, scenarios 1, 2, 5 and 9:** a cluster without a password, or with empty values, gets one made. It now signs in with its token. What they hold of a password that is there stays.
- **`observability_acceptance_test.go`, `cluster_signal_acceptance_test.go` and the shared list `remoteAlloy`:** a cluster that writes to the project's own ingest is expected to list its credential.

## Not covered

- **Hosts and their keys:** iteration 8. **Taking the password route away:** iteration 9.
- **A writer from another project with a token.** It keeps its password here. Iteration 9 needs a way for it to hand over a key, and no iteration has it yet.
- **A command that changes a cluster's service account key.** There is none.
- **Whether a push has reached `mon`.** No command sees that. The alert of scenario 8 does.
- **The names and shape of the derived files,** and how the route is split past 16 clusters: the builder's.

## The proof, tried

Offline, at `eef9a5aa`, with the pinned tools and Talos secrets made for the try and deleted.

| Scenario | What was tried                                                                                                                                                                                                           |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1        | From new Talos secrets, the public half alone gives the same key set as the private key. The gateway's schema takes a policy of 16 tenants and refuses 17. Today's tests of a cluster added later pass: the shape needed |
| 1        | `alloy validate` takes a writer with the token for metrics, logs, traces and both rule syncs                                                                                                                             |
| 2        | Not run here. [The spike](../findings.md#signing-in-with-tokens) ran the cases at the gateway                                                                                                                            |
| 3        | The gateway's schema takes a key set that is `not json`: only a check of ours can refuse it                                                                                                                              |
| 4, 5     | Today's tests of a kept password, a user of its own, the hosts and an ingest outside pass                                                                                                                                |
| 6        | Today's tests of a cluster that goes, by its files or its last signal, pass, and so do those that hold that the check fails on a derived folder that is behind                                                           |
| 7        | `ingest-update-acceptance` and `tenants-update-acceptance` pass. Their project's secrets open for nobody, so scenario 7 needs a fixture with a test key of its own                                                       |
| 8        | Not run. `promtool`, which tests an alert, is pinned. The platform sets no log format for the gateway, so the builder has to see to it that the log names the tenant                                                     |

## Where the tests go

| Scenarios | File                                                        | Level                                                                                                    |
| --------- | ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| 1, 3 to 6 | `cli/tests/ingest/tokens_acceptance_test.go`                | Go, through the CLI: its output, its files and what a cluster builds                                     |
| 2         | the same file                                               | Go, on the built route and policy: who is let in, by a model of the gateway's rules. The gateway is live |
| 7         | `mise-tasks/tests/manage-projects/tokens-update-acceptance` | bats, with the updater                                                                                   |
| 8         | the same Go file, with `promtool`                           | the 503 in what is built, and the alert on made-up series. The waiting is live                           |

Nothing in the repository keeps the builder from changing them, as in iteration 10: each file says so in its head, and the reviewer compares them with the commit they were approved at.

## What no test can show

Looked at on the dev platform's `full` stage (`tests/e2e/run full`), each in a step with its `--break`. **The stage's one cluster is the ingest, which writes beside its stores and needs no token.** So the stage has to build a second one: `late`, which its step `tenants` adds today and never builds. Whether one node is enough for it, and its memory beside the 34 GiB the stage needs, was not tried.

| What                                               | The live step                                                                                                                                                  |
| -------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **The platform's own Alloy signs in**              | `late` is built with no edit. Its metrics, logs, audit log, a trace and a rule of each ruler arrive as `late`                                                  |
| **A renewal, with no restart**                     | The run's project asks for tokens of 10 minutes. Every signal goes on past the end of the first one. A day's renewal of a 48-hour token is not seen            |
| **Another tenant is refused, with 503**            | The run signs tokens with `late`'s own key, for each row of scenario 2, on each path                                                                           |
| **A refused writer loses nothing, and is named**   | `late`'s key is taken out at the ingest for less than Loki's retries last, then brought back: the lines between arrive. Out for longer, the alert names `late` |
| **Passwords and tokens side by side**              | The steps `ingest` and `host-sends` pass as they are, with the token route in place                                                                            |
| **A cluster moves from its password to its token** | `late` starts with a password. Its file is deleted, and no line is missing across the switch                                                                   |
| **A running project goes through the update**      | Not on this stage. It is looked at on the release candidate                                                                                                    |

## Shown at acceptance

1. A project before and after `cluster add prod`: the output, no credential, and `mon`'s keys.
2. Each info line of scenario 6, a key that is not valid, and `autark8s check` failing and passing again.
3. A v0.2 project through the update, with and without the age key, and a cluster then moved to its token.
4. The `full` stage's result: the second cluster's signals, the refusals, the renewal and the alert.
5. The tenant runbook and the release note.
