Status: approved 2026-12-26

Amended 2026-12-26 for opt-in signals, as the maintainer decided.

# A cluster's Alloy follows the stated ingest

Iteration 1 of [the plan](../design.md#1-a-clusters-alloy-follows-the-stated-ingest).

- **★ marks the critical path:** six scenarios to read one by one. They hold what the outcome is, and what an adopter's running clusters could lose.
- **(O1) to (O9)** mark a scenario that rests on [a point the design leaves open](#left-open-by-the-design). It is written as recommended there.
- **"The ingest"** is what `observability.ingest` in `autark8s.yaml` states. **"Runs no Alloy"** means that nothing of Alloy is in the manifests Flux applies to the cluster.

## Scenarios

### A. A new project, with no ingest

**1 ★ A new cluster is Ready without Alloy**

- **Given** a project from `autark8s init` that states no ingest, with an installed host
- **When** I run `autark8s cluster add demo`, add a worker and the state bucket's credentials, and run `autark8s cluster sync demo` and `autark8s cluster bootstrap demo`
- **Then** `autark8s check` passes, all five Flux layers are Ready, the cluster runs no Alloy, and no command asked me for a writer or a credential for the cluster
- **And** `cluster add` wrote `telemetry.signals: [metrics, logs, audit]` into the topology file of `demo`: what it sends once the project has an ingest

### B. Stating, changing and dropping the ingest

**2 ★ I state the project's ingest (O1, O2)**

- **Given** a project with no ingest, whose clusters `mon` and `ci` list metrics, logs and audit and run no Alloy, and `ci` has its credential file
- **When** I run `autark8s observability set` as below, and say yes to the change it shows
- **Then** every cluster's files follow in that one run, `autark8s check` passes, and the command ends with what is left for me to do

| I run `observability set`            | The clusters send to   | `mon` runs                                            | `ci` runs                    | Left for me, at least                      |
| ------------------------------------ | ---------------------- | ----------------------------------------------------- | ---------------------------- | ------------------------------------------ |
| `--cluster mon`                      | `https://mon.<zone>`   | Alloy with the local writer                           | Alloy with the remote writer | the hosts to configure, the LGTM for `mon` |
| `--cluster later`, not yet a cluster | `https://later.<zone>` | no Alloy: it has no credential, and the file is named | Alloy with the remote writer | the hosts, the cluster `later` to add      |
| `--url https://telemetry.other.com`  | that address           | the same                                              | Alloy with the remote writer | the hosts                                  |

- **And** each Alloy sends metrics, logs and audit
- **And** a cluster `quiet`, which has a credential file and no `telemetry.signals`, still runs no Alloy, and what is left for me names it and that it states no signals; a sync of `quiet` says so too
- **And** when I say no, or run it outside a terminal without `--apply`, nothing is written

**3 I change the ingest (O3)**

- **Given** a project whose ingest is its cluster `mon`, and whose cluster `ci` sends to it
- **When** I run `autark8s observability set` as below
- **Then** the change it shows names the old and the new address, and every cluster's files follow

| I run `observability set`                    | What changes                                                                                                                                           |
| -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `--cluster mon --url https://o11y.other.com` | The address alone: `mon` keeps the local writer, `ci` the remote one                                                                                   |
| `--cluster ci`                               | `ci` gets the local writer; `mon` gets the remote one once it has a credential, and runs no Alloy until then; the command names the LGTM left on `mon` |
| `--cluster mon`, after the first row         | The address is `https://mon.<zone>` again                                                                                                              |

**4 ★ I drop the ingest (O1, O4)**

- **Given** a project with an ingest, whose clusters have nothing of their own that needs Alloy, some with a credential file
- **When** I run `autark8s observability unset` and say yes
- **Then** the project states no ingest, no cluster runs Alloy, what Flux applies holds no credential for one, and `autark8s check` passes
- **And** the credential files are still in the project, so that stating the ingest again brings each cluster back as it was
- **And** the command says that the hosts are not changed by this: one that sends goes on

**5 ★ What needs Alloy, or the ingest, is not broken by dropping it (O5)**

- **Given** a project with an ingest, and one cluster with any one of the things below
- **When** I run `autark8s observability unset`
- **Then** it stops before it changes any file, and names the cluster and what I must take out first

| The cluster has                                             | Why it stops                                                      |
| ----------------------------------------------------------- | ----------------------------------------------------------------- |
| an addition of its own to Alloy, such as its metrics filter | The cluster would no longer build                                 |
| Alloy listed by hand                                        | The project would count as one that has not moved, and be refused |
| the LGTM stack                                              | Its listener and certificate would have no name                   |

- **And** the first row holds for every command that would take that cluster's Alloy away: a sync after `signals: []` or after the key is taken out, and an `observability set` that leaves it without a credential

**6 A hand edit does the same**

- **Given** a project with several clusters
- **When** I write, change or remove `observability.ingest` in `autark8s.yaml` myself
- **Then** `autark8s check` fails and names each cluster whose files are behind, and once I have run `autark8s cluster sync <cluster> --files-only` for each, every file is what the command would have written

### C. One cluster's Alloy

**7 A cluster sends the signals it lists (O6)**

- **Given** a project with an ingest, and a cluster that sends to it
- **When** I write `telemetry.signals` in its topology file and sync the cluster
- **Then** it sends what the list says, and no other cluster changes

| The list                                             | The cluster                                                                  |
| ---------------------------------------------------- | ---------------------------------------------------------------------------- |
| is missing                                           | sends nothing and runs no Alloy, and the sync says that it states no signals |
| `[metrics, logs, audit]`, as `cluster add` writes it | sends those three                                                            |
| `[metrics, logs]`                                    | sends those two                                                              |
| `[metrics, logs, audit, traces]`                     | also takes its pods' traces and sends them                                   |
| `[]`                                                 | runs no Alloy, the ingest's own cluster too                                  |
| has a name that is no signal                         | is refused by `check` and the sync, which names it; no file changes          |

**8 A cluster without a credential waits for it (O1)**

- **Given** a project with an ingest, and a cluster that lists its signals, is not the ingest's and has no credential file, such as one just made by `autark8s cluster add`
- **When** I sync the cluster
- **Then** it runs no Alloy, its Flux layers are Ready, and the sync names the file it lacks
- **And** once I have made that file with `autark8s secret new` and synced again, the cluster runs Alloy with that credential, with no other edit of mine

**9 A cluster that lists Alloy itself is left alone**

- **Given** a project with an ingest, and a cluster whose own kustomization lists Alloy, with a writer of its own
- **When** I sync the cluster, or state another ingest
- **Then** its Alloy, signals and writer stay as I wrote them, and the command says that it derives none for this cluster
- **And** once I take my entries out, list its signals in its topology file and sync, the cluster gets what the ingest and those signals say

### D. Updating a v0.2 project

**10 ★ The update states what the project does today, and no cluster changes (O7)**

- **Given** a v0.2 project of a shape below, with my own comments in its files
- **When** I run `autark8s update`
- **Then** the project states its ingest as below, my comments are kept, each cluster and the shared settings build the same manifests as before from the same platform release, and the hosts send to the same address
- **And** `autark8s check` passes, and a sync of each cluster changes nothing

| The v0.2 project                                                   | States afterwards                                                                                        |
| ------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------- |
| The cluster `observability` has the local writer                   | `ingest: { cluster: observability }`                                                                     |
| The cluster `obs` has the local writer                             | `ingest: { cluster: obs, url: https://observability.<zone> }`                                            |
| One local writer, and a `base_remote_url`                          | that cluster, with the old address as `url` where it is not the cluster's                                |
| No local writer, whether or not anything answers                   | `ingest: { url: <the address it sends to> }`                                                             |
| Any cluster whose Alloy the update moves                           | also that cluster's `telemetry.signals`: the ones it has today, be they the three, fewer, or with traces |
| A cluster with no Alloy entries, with or without a credential file | nothing for that cluster: its topology file is as it was, and it still runs no Alloy                     |
| A cluster with a metrics filter of its own                         | the filter stays in the cluster's own kustomization                                                      |
| A v0.1 project, updated in one go                                  | the same as one updated by way of the latest release                                                     |

**11 A cluster the update can't describe keeps its entries (O7)**

- **Given** a v0.2 project where one cluster has a writer of its own, both writers, no writer, or a writer other than the one its ingest and credential would give it
- **When** I run `autark8s update`
- **Then** that cluster's files keep its Alloy entries and it builds the same manifests, the other clusters are moved, and the update names the cluster, what it found, and how to let it follow the ingest, its signals to list included, as the update writes none for it

**12 Two clusters could be the ingest**

- **Given** a v0.2 project where two clusters have the local writer
- **When** I run `autark8s update`
- **Then** it stops, names both and says that I must state the ingest; once I have, `autark8s update --continue` goes on, keeps what I wrote, and leaves the other of the two as scenario 11 says

### E. What is refused

**13 ★ A project that has not moved is stopped, and nothing of it changes (O8)**

- **Given** a project on this release that has any one of: a `base_remote_url` and no ingest; a cluster that lists Alloy itself and no ingest; both a `base_remote_url` and an ingest
- **When** I run `autark8s check`, `cluster sync` (also with `--files-only` or `--check`), `cluster add`, `observability set` or `observability unset`
- **Then** it fails, names what it found and where, and says both to run `autark8s update` and what to do by hand; every file is as it was, the address the clusters send to included
- **And** the steps by hand are enough: after them and a sync of each cluster, `autark8s check` passes

**14 A component no longer gives a cluster its writer (O6)**

- **Given** a project with an ingest or without
- **When** I run `autark8s cluster component add` with a component below
- **Then** it fails, changes no file, and names what to use instead

| The component                                         | It names                                           |
| ----------------------------------------------------- | -------------------------------------------------- |
| `infra:alloy:write-local`, `infra:alloy:write-remote` | `autark8s observability set`                       |
| `infra:alloy:traces`                                  | `telemetry.signals` in the cluster's topology file |
| `app:lgtm`, on a cluster that is not the ingest's     | `autark8s observability set --cluster <it>`        |

- **And** `app:lgtm` is added as before on the ingest's own cluster

## Not covered, and why

- **The `cluster signal` commands, a host without a monitoring password, and credentials made by a command:** iterations 2, 3 and 4. A host still needs its password here.
- **A malformed `ingest`:** neither `cluster` nor `url`, an unknown key, or a `url` that breaks the rules `base_remote_url` has today. The builder's table of cases. One thing must hold in it: no malformed value is read as "no ingest", as that would take Alloy away.
- **A credential file with empty or wrong values:** the file being there is what counts. The runbook's `401` check finds the rest.
- **Whether anything answers at the ingest's address, and the LGTM stack itself:** no file says so, and setting the stack up does not change.
- **Taking Alloy off a host:** out of the plan's scope.
- **The pages** (quickstart, settings, topology, observability, tenant runbook): review reads them against these scenarios.
- **The words of each message:** the builder's. A scenario fixes what a message must name.

## Left open by the design

The maintainer approved each recommendation below with the scenarios, and [the design](../design.md) now has them.

- **O1. Who lists the credential in what Flux applies** (2, 4, 8). Today `component add` for the remote writer does, and it now refuses. `generated/` can't: tried, kustomize refuses a file outside the folder it builds. Left listed on a cluster without Alloy, the Secret has no namespace: tried, the build has the Secret in `alloy` and no such Namespace, and no check that reads manifests fails. That Flux then fails is expected, not tried.
  - **Recommended:** `cluster sync` writes the entry in the cluster's own kustomization while it derives the remote writer, and takes it out otherwise, as it does for the DNS bridge's secrets. The file stays.
- **O2. How `check` "says" that the ingest's cluster is missing** (2). It must refuse nothing, but the documented `check` prints only `PASS` or `FAIL`, with text for a failure.
  - **Recommended:** `observability set` and `cluster sync` say it, and `check` passes in silence. A note on a passing check is a new kind of output, for one case.
- **O3. `set --cluster` when a `url` is stated** (3). The design doesn't say whether the `url` stays.
  - **Recommended:** `set` states the whole ingest, so a `url` not given goes. The old and the new address are shown before the yes, since every host and cluster sends there.
- **O4. The hosts after `unset`** (4). The design lists "the hosts to configure", and in this iteration hosts with no ingest send to `https://observability.<zone>`. Configuring them after `unset` would turn a host that sent to an outside address towards another one.
  - **Recommended:** until iteration 3, `unset` says that hosts go on sending and does not ask to configure them.
- **O5. "Names them first": stop, or go on?** (5). A cluster's own additions don't build without Alloy, and `check` fails on LGTM with no address ([both in the findings](../findings.md)). A cluster that lists Alloy itself becomes a mark of a project that has not moved, so `unset` would lock the project out of its own commands.
  - **Recommended:** stop before any file changes, for all three. **The cost:** to drop an ingest, a person first takes LGTM out.
- **O6. What the refusal of `infra:alloy:traces` names** (7, 14). The design has it name the command that replaces it, `cluster signal add`, which arrives in iteration 2.
  - **Recommended:** name the list in the topology file now, and the command from iteration 2.
- **O7. A platform writer the ingest would not give** (10, 11). The design moves each cluster with one platform writer "in the bytes `cluster sync` would write". For a remote writer with no credential file, or the second of two local writers, those bytes hold another writer or no Alloy, and the manifests would change.
  - **Recommended:** such a cluster keeps its entries. A cluster with no writer, the one of #639, is kept too: it goes on crash-looping, so the update must say that taking its Alloy entries out and syncing mends it.
- **O8. The fix by hand** (13). The design has a refusal name it and doesn't say what it is.
  - **Recommended:** state `observability.ingest` in `autark8s.yaml` and remove `base_remote_url`; with no ingest, remove each cluster's Alloy entries and its credential's entry. The first sync then moves `observability-vars.yaml` as the update does: with the old and the new file both listed, the settings have the ConfigMap twice.
- **O9. The v0.2 project the comparison runs on** (10). The iteration moves the fixtures with the update, and after that no v0.2 project is left in the repository to run "the update on the fixtures" on.
  - **Recommended:** the test keeps small v0.2 inputs of its own, one per row of scenario 10, with the metrics filter and the traces of the `forgejo` fixture among them.

## How each is shown

| Scenarios                      | Level                                                                             | Command                                                                                | Can it run today?                       |
| ------------------------------ | --------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | --------------------------------------- |
| 1, and 8 live                  | The dev platform, from `init`, then `observability set --url` and a credential    | None                                                                                   | **No** (P1)                             |
| 1 to 9, 14 on files            | A script test that runs the commands on a project and builds its clusters         | `mise run test mise-tasks/tests/manage-clusters/cluster-add`, and a new file beside it | Yes: the existing file passed           |
| 2 to 6, 9, 13, 14              | A Go test that runs the command on a project folder and compares every file       | `mise run unit:cli`                                                                    | Yes: it passed, in 40 seconds           |
| 7: what each signal builds     | The platform's Alloy overlays                                                     | `mise run test mise-tasks/tests/manage-clusters/alloy-overlays`                        | Yes: it passed                          |
| 6, 7, 13: what `check` refuses | The check, on a fixture that passes and one that fails for each case              | `mise run test mise-tasks/tests/manage-projects/check`                                 | Yes; not run here                       |
| 10 to 12                       | A Go test of the update's steps                                                   | `mise run unit:cli`                                                                    | Yes                                     |
| 10: the same manifests         | A script test that builds every cluster and the settings before and after, sorted | `mise run test <a new file under mise-tasks/tests/manage-projects>`                    | **Not on the fixtures** (P2)            |
| 10: `obs`, and v0.1 in one go  | The update journey                                                                | `mise run update-journey`                                                              | Yes, but its last run here stopped (P3) |
| All with an ingest             | The fixtures, once they state it                                                  | `scripts/check-fixture`, and with `--fixture small`                                    | Yes; not run here                       |

- **P1. No command runs a project from `init` on the dev platform.** Every stage of `tests/e2e/run` copies `fixture-projects/small`, which has a writer and its credential. The parts exist in its `cluster` stage; the whole was not tried.
  - **Recommended:** a stage that starts from `init`, in this iteration's pull request. It is the outline's own measure of success, and also the only proof that Flux takes `observability-vars` with both values empty, which nobody has tried.
- **P2. The comparison needs v0.2 inputs of its own** (O9). The journey doesn't replace it: it compares an updated project's files with a new project's, so a change made to both passes.
- **P3. The journey stopped on GitHub's request limit** (403, 2026-12-26), not on a difference. The first cut's author saw it pass on this branch. It also needs a new `tests/update-journey/make/` script, as the last one adds the components scenario 14 refuses.
- **P4. A live `autark8s update` waits for a release candidate.** Scenarios 10 to 12 are proven on files, which is all the update changes.

- **P5. A level between the files and the dev platform, in CI: a kind cluster.** Today no test applies a cluster's manifests, so 1 and 8 are shown only by the live run. [The ADI bridge's live run](../../../../adi/bridge/live/run) makes a kind cluster with Flux's controllers, Cilium in default deny and HelmReleases to Ready, in about twelve minutes and with docker; a run of that shape holds 1 and 8.
  - **Not the Talos nodes in rootless podman:** Cilium can't run in them, as the kernel refuses eBPF in a rootless container ([findings](../findings.md#a-cluster-in-rootless-containers)), and a cluster's controllers layer holds Cilium. They stay for tests that need Talos and the Kubernetes API alone.
  - **Alloy's own start is not promised in kind either:** its DaemonSet runs in the node's network namespace and reads the node's paths. That a cluster is Ready without Alloy, and stays Ready while a writer waits for its credential, needs neither.

**Shown at acceptance:** the live run of 1 and 8, the comparison of 10 with the journey's report, and the output of `observability set`, `observability unset` and one refusal as an adopter reads them.

## Where the acceptance tests live

- **Recommended:** `cli/autark8s/cmd/observability_acceptance_test.go`, beside the other `*_acceptance_test.go`, for 2, 4, 5 and 13, and a script test `mise-tasks/tests/manage-projects/ingest-update-acceptance` for the comparison of 10. Scenario 1 is the live run. The builder's own tests cover the rest, and review reads those against this page.
- **Nothing enforces that the builder leaves them alone.** There is no `CODEOWNERS`, and no hook, permission or check for such files was found. The name is a convention.
- **Until something does:** this page and the tests are committed before the build starts, and the reviewer runs `git diff <that commit> -- <these files>` and expects nothing.
