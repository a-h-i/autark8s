Status: approved 2026-12-27

# A cluster's signals by command

Iteration 2 of [the plan](../design.md#2-a-clusters-signals-by-command).

- **★ marks the critical path:** four scenarios to read one by one. They hold what the outcome is, and what a person's files or running clusters could lose.
- **"The list"** is `telemetry.signals` in a cluster's topology file. **"Runs no Alloy"** means that nothing of Alloy is in the manifests Flux applies to the cluster.
- **What holds for every change here:** the command shows what it would change and asks. When I say no, or run it outside a terminal without `--apply`, nothing is written.

## Scenarios

### A. Changing what a cluster sends

**1 ★ I stop sending a signal**

- **Given** a project with an ingest, and a cluster `ci` that sends metrics, logs and audit to it
- **When** I run `autark8s cluster signal remove ci audit` and say yes
- **Then** `ci` sends metrics and logs and no audit log, `autark8s check` passes with no sync of mine, and no other cluster changes
- **And** the command says to commit and push

**2 ★ I start sending signals**

- **Given** the same project
- **When** I run `autark8s cluster signal add` as below and say yes
- **Then** the cluster follows in that one run, and `autark8s check` passes

| The cluster lists                     | I add             | The cluster then                                                         |
| ------------------------------------- | ----------------- | ------------------------------------------------------------------------ |
| metrics, logs and audit               | `traces`          | also takes its pods' traces and sends them                               |
| nothing: the list is missing or empty | `metrics logs`    | runs Alloy and sends those two                                           |
| metrics, logs and audit               | `metrics`         | is as it was; the command says that it sends metrics already, and passes |
| metrics, logs and audit               | `traces profiles` | is as it was: `profiles` is refused, and `traces` is not added either    |

**3 ★ I take the last signal out**

- **Given** a project with an ingest, and a cluster that sends to it
- **When** I remove every signal the cluster lists, and say yes
- **Then** it runs no Alloy, its list is `[]`, no later sync asks me what it sends, and its credential file is still in the project
- **And** before I say yes, the command says that the cluster will run no Alloy, and that its alert rules are no longer synced; for the ingest's own cluster, the hosts' alert rules too
- **And** adding a signal brings its Alloy back

**4 The project or the cluster is not ready to send**

- **Given** a cluster for which one of the things below is so
- **When** I add a signal to it and say yes
- **Then** its list has the signal, it runs no Alloy, and the command passes and names what is missing
- **And** once that is there, the cluster sends the signal with no other edit of its list

| What is so                                                 | The command names                            |
| ---------------------------------------------------------- | -------------------------------------------- |
| the project states no ingest                               | `autark8s observability set`                 |
| the cluster is not the ingest's and has no credential file | the file, and how to make it, as a sync does |

### B. What is refused

**5 The command stops where it would break something, or do nothing**

- **Given** a cluster or a project for which one of the things below is so
- **When** I run the command beside it
- **Then** it fails before it asks, changes no file, and names what is below

| What is so                                                                  | I run                    | It names                                                    |
| --------------------------------------------------------------------------- | ------------------------ | ----------------------------------------------------------- |
| the cluster has an addition of its own to Alloy, such as its metrics filter | `remove` of the last one | the addition, to take out first                             |
| the cluster has a filter of its own for its traces                          | `remove <it> traces`     | the filter, to take out first: Alloy does not start with it |
| the cluster lists Alloy itself                                              | `add` or `remove`        | that the list decides nothing there, and how to let it      |
| the project has not moved to a stated ingest                                | `add`, `remove`, `list`  | what it found, and `autark8s update`                        |
| the project has no such cluster, or there is no such signal                 | `add` or `remove`        | the name, and for a signal the four there are               |

- **And** the second row holds for a sync too, after `traces` is taken out of the list by hand

**6 `infra:alloy:traces` names the command**

- **Given** a project on this release
- **When** I run `autark8s cluster component add ci infra:alloy:traces`
- **Then** it fails, changes no file, and names `autark8s cluster signal add ci traces`

### C. Seeing it

**7 I see what each cluster sends, and why one sends nothing**

- **Given** a project with an ingest and clusters of every kind below
- **When** I run `autark8s cluster signal list`, or name one cluster
- **Then** it shows every cluster, or that one, as below, and changes nothing

| The cluster                              | It shows                                             |
| ---------------------------------------- | ---------------------------------------------------- |
| sends metrics and logs                   | those two                                            |
| has an empty list                        | none, as stated                                      |
| has no list                              | none, and that it states no signals                  |
| lists signals and has no credential file | the signals, and that none is sent without that file |
| lists Alloy itself                       | that its own files decide                            |

- **And** in a project with no ingest, it shows each list, and says once that nothing is sent

### D. Those who edit the list by hand

**8 ★ My file stays mine**

- **Given** a topology file I wrote by hand, with comments, blank lines, nodes laid out over several lines, and signals in an order of my own, on one line or one to a line
- **When** I add or remove a signal by command
- **Then** only the list differs: the signals that stay keep their order and a new one comes last; every other line is as I wrote it
- **And** a file without the list gets it, and no other line changes

**9 A hand edit still does the same**

- **Given** two copies of a project
- **When** I change a cluster's list with the command in one, and by hand and with `autark8s cluster sync <cluster> --files-only` in the other
- **Then** Flux applies the same to the cluster from both

## Not covered, and why

- **What each signal collects, the writer, the credential and the address:** iteration 1's, and its tests hold them.
- **What a sync does beside Alloy:** the command brings all the cluster's files in line, so an earlier hand edit of its topology comes along. It gives the warnings a sync gives, such as for TopoLVM. The builder's tests hold that.
- **The cluster's VMs and DNS records:** the command changes files only.
- **Several clusters in one command, and drop rules within a signal:** nobody asked.
- **A malformed `telemetry`:** refused as today.
- **The words of each message:** the builder's. A scenario fixes what a message must name.
- **The pages** (topology, observability, tenant runbook, release note): review reads them against these scenarios.

## What no test can show

- **That a running Alloy stops sending a signal it sent, and that Flux takes Alloy off a cluster.** The tests end at the manifests. The dev platform's `init` stage ends with a running Alloy: the build adds a removal of one signal there, then of the last, and looks at Alloy's config and its pods.
- **That the ingest receives nothing more of the signal:** that stage has no ingest that answers. Looked at in the maintainer's own project, after the release.
- **That the messages are clear:** read at acceptance.

## Shown at acceptance

- `autark8s cluster signal remove ci audit` on a copy of the `forgejo` fixture: what it prints, the difference in the files, and the cluster's build with no audit log.
- The refusal of the last signal on the same cluster, which has a metrics filter of its own.
- `autark8s cluster signal list` on that project.
- The live run above.
