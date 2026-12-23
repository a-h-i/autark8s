# Design

Status: approved 2026-12-23

What is agreed and still to be built, for the outcomes in [outline.md](outline.md). Each page's state and each open item is in [tracking.md](tracking.md).

## Deliverables

| Deliverable                                              | Is                                                                                                                                                                                                                                                                                      |
| -------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The entry page                                           | `docs/troubleshooting/control-plane-failed.md`: a short "don't", then questions in order that end at one page each                                                                                                                                                                      |
| The move runbook                                         | `docs/runbooks/move-a-control-plane.md`, for one control plane and for three                                                                                                                                                                                                            |
| A runbook per recovery case                              | Today: etcd's data lost with the VM intact; the only control plane's VM lost, with a snapshot; the same without one; one of three lost. To come: the host is dead. Quorum lost is covered by widening the etcd restore and the two recoveries, which stop being about one control plane |
| Two procedures                                           | Recovering etcd from a snapshot (exists); taking a snapshot (to write, out of the restore page)                                                                                                                                                                                         |
| A stage per page                                         | `tests/e2e/run <stage>` runs the page's commands as written and judges each result, with a `--break` per judgement                                                                                                                                                                      |
| The record of what was run                               | `docs/contributing/dev-platform-tests.md`, one section per stage                                                                                                                                                                                                                        |
| Later: scheduled snapshots                               | [#1029](https://github.com/a-h-i/autark8s/issues/1029)                                                                                                                                                                                                                                  |
| Later: sync's guard rails, and the checks as one command | The two mistakes the pages warn about are refused by `cluster sync`; the pages' check blocks become one command                                                                                                                                                                         |

## The shape of a page for this reader

The editor settles this as a frame, on the entry page and one runbook first, and Ahmed approves it before it is applied to the rest.

- **The first screen** answers four things in this order: is this my page, what must I not do, what will I lose, how long does it take.
- **The entry page** asks in order: does the server answer; does etcd name a leader, by a check the reader runs on a control plane that runs; if not, can the stopped control planes be started again; does any control plane still run; is there a snapshot. Each answer names one page, and none depends on how many control planes the cluster has. A case with no steps says so in a line, with what not to do.
- **A warning stands above the command it guards,** and says what to do instead.
- **A dry run and its apply are never in one block.** Where `cluster sync` asks, the page says to answer no.
- **Every value a command needs** can be read with the API down, and the page says where: `topology/clusters/<cluster>.yaml`.
- **Links** before the first step are those needed to act. A reason or a design link comes after the steps or goes.
- **What a test ran** is in `dev-platform-tests.md`. A page keeps a line only where a limit changes what the reader does.
- **The rules stay the repo's:** [runbook-writing-guide.md](../../../docs/contributing/runbook-writing-guide.md) and [documentation-guide.md](../../../docs/contributing/documentation-guide.md). A page whose steps were not run stays off the website, so an unrun case is a passage in the entry page and not a published runbook.

## Iterations

Each is one pull request unless it says otherwise, reviewable alone. An iteration gets its scenarios, and its detailed plan in `iterations/`, when the one before it is accepted.

| #   | Outcome                                                                                                                                                                            | State                                                                     |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| 1   | No page can lead a reader into harm: the confirmed blockers are fixed, and the fix for the replace page is run with the first control plane lost                                   | in progress, from `main`, for v0.2.1: [its plan](iterations/1-no-harm.md) |
| 0   | What is built lands: the only control plane lost with a snapshot ([#1054](https://github.com/a-h-i/autark8s/pull/1054)), and without one (a second pull request)                   | in progress                                                               |
| 2   | The pages are fit for their reader: the frame, the entry page, the new names, the snapshot procedure, the concept page for etcd and quorum, then each runbook                      | planned; frame first, for approval                                        |
| 3   | A dead host has a path: 3a a page with today's commands, its stage that loses a host, and the kubelet restart on the snapshot page; 3c `cluster forget-host`, and the page uses it | discovery done; 3a next                                                   |
| 3b  | The pages are for a case, not a number: the etcd restore covers a survivor without quorum, the two recoveries cover every control plane lost, each with a stage                    | discovery done; pages and stages to come                                  |
| 4   | Each page is proven as written: the judgements that pass either way, the waits the stages hide, the steps run by hand                                                              | planned                                                                   |
| 5   | A cluster's etcd is snapshotted without a person remembering                                                                                                                       | later                                                                     |
| 6   | `cluster sync` refuses the two mistakes; the checks are one command; a shell cannot reach the wrong cluster (#1061, #1065)                                                         | later                                                                     |

- **1 first, before 0 lands:** v0.2.0 publishes the four pages on `main` as they are, so their fixes are cut from `main` and the two pull requests of iteration 0 rebase onto them.
- **1 before 2:** a harmful step is fixed in the page as it is, in days; the new shape takes longer and should not hold it.
- **3 runs beside 1 and 2:** its discovery needs the machine and no page.
- **4 follows 2:** a stage is tied to its page's commands, and proving a page that is about to be rewritten is done twice.
- **Fit for the reader** is shown at the end of 2 and again at the end of 4: an agent with only the published pages recovers a broken cluster on the dev platform, for each case.

## Who builds what

| Lane                | Does                                                                                                                  | Model                                       | Uses the machine |
| ------------------- | --------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- | ---------------- |
| Lead                | Intake, the plan's files, answers to workers, the handover to Ahmed                                                   | the session's                               | no               |
| Recovery worker     | Iteration 0, to its end                                                                                               | sonnet                                      | yes              |
| Editor              | The frame, the entry page, the names, every page's wording. Changes no command and no step's order without the prover | opus                                        | no               |
| Prover              | The stages, the fixes that need a run, the live walks                                                                 | sonnet; opus for a change to `cluster sync` | yes              |
| Dead-host discovery | Iteration 3's first half: a spike on the dev platform, ending in options                                              | opus                                        | yes              |
| Reviewer            | Each pull request before it reaches Ahmed, from another model family than its author where one is installed           | opus, codex                                 | no               |

- **Two machines run the stages:** the workstation `barn` and the test rig `gobag` ([live-proofs.md](../../../docs/contributing/live-proofs.md#3-the-machines)). Each takes several runs at once, as its free memory allows; a run keeps to its own namespace.
- **The editor and the prover never edit one page at once.** The editor owns a page's text; a step that must change goes to the prover first, and comes back as a fact.
- **Ahmed reviews** one pull request at a time, with one more waiting, until he sets another number.
