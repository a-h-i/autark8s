# Decisions

## Scope

### A host that no longer answers is covered

- **Decided (Ahmed, 2026-12-23):** the recovery covers a control plane whose host is dead, not only a VM lost on a host that runs.
- **Why:** it is the likeliest real disaster, and [#378](https://github.com/a-h-i/autark8s/issues/378) says such a host fails every plan of its clusters, so the pages as run lead the reader into a dead end.
- **Rejected:** saying "not run" on the entry page. The reader would have no path at all.

### A dead host is removed with a command: `host remove`

- **Decided (Ahmed, 2026-12-27):** a command takes a dead host out of the project, and the page is built on it. It replaces the decision of 2026-12-23, a page with today's commands first.
- **Why:** the one dangerous step was `cluster tofu <cluster> -- state rm 'module.host["<dead>"]'`, typed by hand on a bad day, with no check of the name or of what is forgotten.
- **`host remove`, not `cluster forget-host`:** the CLI's commands are a thing and a verb, and `host add` has no counterpart. One run covers every cluster on the host.
- **It edits the topology itself.** Only where each VM goes is the operator's choice: `--move <cluster>/<vm>=<host>`, or `--destroy <cluster>/<vm>` when there is no room, since the VM and its data are gone anyway.
- **What it costs:** an adopter has no path until the command ships.
- **Rejected:** one new host for all VMs, because a live host may not have room for them all; an option on `cluster sync`, because it puts a rare and dangerous step in the command run every day.

### Three control planes with quorum lost is run

- **Decided (Ahmed, 2026-12-23):** the case gets a run on the dev platform and a page, in this plan, after the dead host.
- **Rejected:** publishing it as "not run" with a link to Talos's page ([#1028](https://github.com/a-h-i/autark8s/issues/1028) asks for the page).
- **Result:** run by hand on the dev platform; it gets no page of its own, see "A recovery page is for a case, not a number of control planes".

### The CLI's work is tracked in #1158, not in this plan

- **Decided (Ahmed, 2026-12-23):** this plan ends when the pages are proven and fit for their reader. What the CLI should do for an adopter's cluster over its life is [#1158](https://github.com/a-h-i/autark8s/issues/1158), and these left the plan for it:
  - the guarded way to take a dead host out, which came back on 2026-12-27 as `host remove`;
  - scheduled snapshots ([#1029](https://github.com/a-h-i/autark8s/issues/1029));
  - `cluster sync` refusing the mistakes the pages warn about, and the pages' checks as one command;
  - the two wrong-cluster faults, [#1061](https://github.com/a-h-i/autark8s/issues/1061) and [#1065](https://github.com/a-h-i/autark8s/issues/1065).
- **Why:** an adopter needs the pages now, and each of these is a design of its own that the pages will then shrink around. With them inside, the plan never closes.
- **What it costs:** a stop a page carries by hand stays by hand until #1158 delivers. The entry page and the page that takes a snapshot say plainly that nothing takes one for you.
- **What the pages do meanwhile:** the `export KUBECONFIG=/dev/null` lines they carry for #1061 stay until its fix, and no page gets a workaround for #1065.
- **Handed over:** the findings of this plan's runs and the three discovery reports are comments on #1158.

### This work does not hold v0.2.0

- **Decided (Ahmed, 2026-12-23):** pages and tests go out with patch releases, as updates to the site's documentation.

### v0.2.0 ships the pages as tagged; their fixes are v0.2.1

- **Decided (Ahmed, 2026-12-23):** the four pages new in v0.2.0 go out as they are, and the fixes that keep a reader from harm follow within days as v0.2.1.
- **Why:** the tag was cut before the reviews; the reader at risk is one in an outage on a release that is days old.
- **Rejected:** keeping the recovery pages off the website until fixed, and fixing before publishing: both need a commit after the tag.

## Pages

### One runbook per recovery case, shared steps in a procedure

- **Decided (Ahmed, before 2026-12-23, as the worker of #1054 recorded it; confirmed 2026-12-23):** each case keeps its own runbook, and what two of them share is a procedure.
- **Rejected:** merging the two snapshot restores into one page, which the reader review proposed. The review itself says renaming gives most of the gain.

### A recovery page is for a case, not a number of control planes

- **Decided (Ahmed, 2026-12-23):** the reader picks a page by what is left, never by how many control planes the cluster has.

  | What is left                                                                   | Page                                    | Data                                                    |
  | ------------------------------------------------------------------------------ | --------------------------------------- | ------------------------------------------------------- |
  | Most control planes run: etcd has quorum                                       | replace the lost one                    | nothing lost, no snapshot needed                        |
  | The stopped control planes still have their VMs and disks                      | start them; no recovery                 | nothing lost                                            |
  | A control plane's VM runs, etcd has no quorum, and the others cannot come back | restore etcd on a running control plane | what the survivor holds; its last writes may be missing |
  | No control plane, a snapshot                                                   | recover from the snapshot               | lost after the snapshot                                 |
  | No control plane, no snapshot                                                  | rebuild                                 | lost when it was only in etcd                           |

- **Start before you restore.** The entry page asks whether the lost control planes can be started again before it sends anyone to the etcd restore: in the run, starting both VMs brought the cluster back with nothing wiped.
- **A lost control plane never comes back after the survivor is recovered.** The etcd restore says to keep the lost ones off, or wiped, before the survivor is recovered. In the run two came back afterwards and formed the old cluster behind the same API name: a write was lost, every node was `Ready`, and sync said nothing changed.
- **Why:** the discovery run found the same core steps whatever the number: wipe etcd's data, wait for `Preparing`, `bootstrap --recover-from` on one control plane. Two of three lost with one survivor is the etcd restore with a `cluster sync` that makes the lost ones again. All three lost is the only-control-plane case, with one of the three recovered and the others joining. A reader with three control planes does not open a page named for "the only" one.
- **Where the paths differ,** and the widened pages must say so:
  - **The snapshot.** Today's etcd restore takes it from a healthy cluster. Without quorum the run checked `etcd status` for "no leader", since `service etcd` still said healthy for a while, and took the snapshot before any restart; after a restart only a copy of etcd's `db` file worked, with `--recover-skip-hash-check`. A survivor whose own data is broken needs an earlier snapshot, as on today's page.
  - **Cilium.** Today's page restarts it; the run without quorum did not need to.
  - **Sync.** Today's page answers no to sync's question. With lost control planes on live hosts, the run answered yes, to make them again. With their hosts dead, sync cannot plan: the run recovered first, then took both hosts out as on the dead-host page, and ended with one control plane.
- **What the data claim rests on:** in the run, an object made seconds before the loss survived. Whether a survivor that lagged can miss the last writes was not checked.
- **Not proven:** the discovery runs used the worker's own commands on the dev platform, not a page's, and no stage has run the widened pages. Each widened page needs a stage before it says it covers the case: the etcd restore with two of three lost, the recovery from a snapshot with three lost, and the rebuild with three lost.
- **Rejected:** a new runbook for "two of three lost, one survives", which repeats the etcd restore's steps. And keeping "the only control plane" in the names with the entry page sending "all three lost" there.

### The pages are renamed, and taking a snapshot becomes a procedure

- **Decided (Ahmed, 2026-12-23):** "restore", "rebuild" and "replace a lost control plane" are too alike to choose between in an outage: the pages get names that answer the entry page's questions. "When to take a snapshot" leaves the page that wipes etcd and becomes a procedure of its own.

### The names

- **Decided (Ahmed, 2026-12-23):** a verb, then the case in the entry page's words.

  | Was                                       | Is                                                        |
  | ----------------------------------------- | --------------------------------------------------------- |
  | `runbooks/restore-a-lost-control-plane`   | `runbooks/recover-every-control-plane-with-a-snapshot`    |
  | `runbooks/rebuild-a-lost-control-plane`   | `runbooks/recover-every-control-plane-without-a-snapshot` |
  | `runbooks/restore-etcd-from-a-snapshot`   | `runbooks/restore-etcd-on-the-only-control-plane`         |
  | `runbooks/replace-a-lost-control-plane`   | `runbooks/replace-one-of-three-control-planes`            |
  | `procedures/recover-etcd-from-a-snapshot` | `procedures/start-etcd-from-a-snapshot`                   |
  | new                                       | `procedures/take-an-etcd-snapshot`                        |

- **Why:** the reader knows how many control planes, what is gone and whether there is a snapshot; the names say those, and keep the runbooks' pattern of a verb and a goal.
- **Changed since:** the four runbook names lost their number of control planes, see "The names say the case" below.
- **Redirects:** only the two pages v0.2.0 published need one, by `was:` in `web-docs/nav.yaml`. The three that no release holds take their names before one does.
- **Rejected:** names for the problem (`control-plane-vm-gone-with-a-snapshot`), which read like troubleshooting pages; and the fewest changes, where "a lost VM" leaves out the number of control planes.

### The names say the case, and etcd and quorum get a concept page

- **Decided (Ahmed, 2026-12-23):** the four runbooks are named for what is left, in place of the names in the table above:
  - `runbooks/replace-a-control-plane-while-etcd-has-quorum`
  - `runbooks/restore-etcd-after-quorum-is-lost`
  - `runbooks/recover-every-control-plane-with-a-snapshot`
  - `runbooks/recover-every-control-plane-without-a-snapshot`
- **Decided with it:** a page `concepts/etcd-and-quorum` says in plain words what etcd is, what quorum is, how many control planes a cluster can lose, and what a snapshot is.
- **Why:** quorum is the condition that tells the first two pages apart, and "while most still run" only avoided the word. Seven pages under `docs/` use the word today, and no concept page explains it.
- **A reader in an outage never has to open the concept page.** The entry page asks about etcd and not about VMs, with a check the reader can run: does `talosctl -n <ip> etcd status`, on a control plane that runs, name a leader? A running VM does not answer it: the only control plane can run while its etcd cannot start, which is none of one. A runbook links the concept once without depending on it.
- **A name is ahead of its text.** The two recoveries take their names now; their text says "every control plane" only when a stage has run three.
- **Redirects:** `replace-a-lost-control-plane` and `restore-etcd-from-a-snapshot` are published, and each gets a `was:` in `web-docs/nav.yaml`.
- **Rejected:** `replace-a-control-plane-while-most-still-run`, which is not what decides the case.

### The frame of a recovery page

- **Decided (Ahmed, 2026-12-23):** the editor's frame is applied to every page of this plan: an entry page of questions in order, a runbook that opens with goal, trigger, don't, you lose and time, a first step that only checks, a gate above a step that can't be undone, one decision per block. The rules go into the runbook guide.
- **The goal stays first.** Rejected: the trigger before the goal on recovery pages. The title and the trigger's words already say whose page it is, and an exception would make these pages open unlike the other runbooks.
- **"Host", not "server",** as on every other page, and not explained again in each runbook.
- **"Ask for help" leads to the repository's GitHub Discussions.** Rejected: a public issue. Ahmed sets up what is needed there.
- **Changed since:** a stop no longer leads there, see "A stop says how to stop safely" below.

### A stop says how to stop safely

- **Decided (Ahmed, 2026-12-28, [#1335](https://github.com/a-h-i/autark8s/issues/1335)):** a stop says what to leave alone and keep, then which page of ours comes next, or that there are no steps for the case yet. It never leads to GitHub Discussions. The entry page alone keeps a link, for a reader who has answered all its questions.
- **Decided with it:** the runbook guide gives reasons in place of its limits on links and sentences. What prevents damage stays a rule, and so do the five opening bullets.
- **Why:** a reader in an outage needs to know now what not to touch. The limit of one link on the first screen also clashed with the stop's own link.

### A command that asks is answered on the page

- **Decided (Ahmed, 2026-12-23):** `cluster sync` in a terminal shows its plan, asks, and applies on yes. On a step that makes the change the page says to read the plan and answer yes when it is what the step expects, with no separate `--apply`. On a step where applying is the mistake it says to answer no.
- **Why:** a yes applies the plan the reader just read; `--apply` makes a new one unseen.
- **Rejected:** "answer no" at every prompt, then `--apply`. And the text of v0.2.0, which never mentions the prompt.
- **Cost:** a stage cannot answer a prompt, so it runs the plain command and then `--apply`: the same code after the prompt, not the same keystrokes.

### The replace page stops when the project may have changed

- **Decided (Ahmed, 2026-12-24):** the replace page goes on only when the project is what was last applied to the cluster.
- **Why:** a sync applies the whole project, and the expected changes don't show that no other change is waiting.
- **Cost:** a reader with any commit or edit since their last apply, or who noted no commit, is left on two control planes and asks for help. It ends when autark8s can show what changed since the last apply ([#1158](https://github.com/a-h-i/autark8s/issues/1158)).

### A failed apply on the replace page is a stop

- **Decided (Ahmed, 2026-12-24):** no second sync after a failed apply.
- **Why:** nobody has seen a plain sync's retry plan, so there is nothing to judge one against. A recorded one would bring the retry back.

### A page's test provenance lives with the tests

- **Decided (lead, 2026-12-23):** what a stage ran is said in [dev-platform-tests.md](../../../docs/contributing/dev-platform-tests.md). A page keeps one line where a limit changes what the reader does ("on another host: done once, by hand").
- **Why:** the runbook guide asks for pages written from a real run, not for the run's record in the reader's first screen.

## Proof

### "Proven" means run as written, judged, and seen failing

- **Decided (lead, 2026-12-23):** a stage that reaches the page's result by other commands, or waits where the page does not, does not prove the page.
- **Why:** the audit found stages that hid a missing wait (`cluster kubeconfig`), ran a step the page lacks (removing `Failed` pods) and passed whichever way a step turned out ([#995](https://github.com/a-h-i/autark8s/issues/995)).
