# Decisions

## Scope

### A host that no longer answers is covered

- **Decided (Ahmed, 2026-12-23):** the recovery covers a control plane whose host is dead, not only a VM lost on a host that runs.
- **Why:** it is the likeliest real disaster, and [#378](https://github.com/a-h-i/autark8s/issues/378) says such a host fails every plan of its clusters, so the pages as run lead the reader into a dead end.
- **Rejected:** saying "not run" on the entry page. The reader would have no path at all.

### A dead host gets a page with today's commands first, then `cluster forget-host`

- **Decided (Ahmed, 2026-12-23):** first a page, "the host is gone for good", with the commands used in the discovery runs, leading into the recovery pages; then a guarded command, `autark8s cluster forget-host <cluster> <host>`, and the page is edited to use it.
- **Why:** the discovery runs showed a path with today's commands, by hand, and an adopter with a dead server needs it now. Its one dangerous step, `cluster tofu <cluster> -- state rm 'module.host["<dead>"]'`, is typed by hand with no check of the name, of what is forgotten, or of whether the host is really off.
- **Rejected:** the command first, because adopters would have no path until it ships. The page alone, because the step stays unguarded.
- **Rejected:** `cluster sync` skipping a host that does not answer. `talos_machine` depends on the VM ids of every host (`tofu/modules/talos-cluster/main.tf:11,35`), and a cluster changed around a host that is still alive is how two control planes with one address happen. Reopen when clusters must change while a host is away for days.

### Three control planes with quorum lost is run

- **Decided (Ahmed, 2026-12-23):** the case gets a run on the dev platform and a page, in this plan, after the dead host.
- **Rejected:** publishing it as "not run" with a link to Talos's page ([#1028](https://github.com/a-h-i/autark8s/issues/1028) asks for the page).
- **Result:** run by hand on the dev platform; it gets no page of its own, see "A recovery page is for a case, not a number of control planes".

### Scheduled snapshots are a later stage of this plan

- **Decided (Ahmed, 2026-12-23):** [#1029](https://github.com/a-h-i/autark8s/issues/1029) is built in this plan, after the pages are proven and fit for their reader.
- **Why:** the snapshot cases rest on a file someone remembered to take; the pages come first because they are needed with or without it.
- **Until then:** the entry page and the page that takes a snapshot say plainly that nothing takes one for you.

### This work does not hold v0.2.0

- **Decided (Ahmed, 2026-12-23):** pages and tests go out with patch releases, as updates to the site's documentation.

### v0.2.0 ships the pages as tagged; their fixes are v0.2.1

- **Decided (Ahmed, 2026-12-23):** the four pages new in v0.2.0 go out as they are, and the fixes that keep a reader from harm follow within days as v0.2.1.
- **Why:** the tag was cut before the reviews; the reader at risk is one in an outage on a release that is days old.
- **Rejected:** keeping the recovery pages off the website until fixed, and fixing before publishing: both need a commit after the tag.

### The two wrong-cluster faults of the CLI are fixed together, after the primary work

- **Decided (Ahmed, 2026-12-23):** [#1061](https://github.com/a-h-i/autark8s/issues/1061) (a failed `cluster kubeconfig` leaves `KUBECONFIG` as it was, and a failed `cluster talosconfig` leaves `TALOSCONFIG` empty, so neither stops the next command; `cluster kubeconfig` fails when the first control plane is down) and [#1065](https://github.com/a-h-i/autark8s/issues/1065) (two projects with a cluster of one name share its runtime folder) are built together, after the pages and their proofs.
- **Decided:** no page gets a workaround for #1065 before its fix ships. The `export KUBECONFIG=/dev/null` lines the pages carry for #1061 stay until its fix.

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

  | Was                                       | Is                                                           |
  | ----------------------------------------- | ------------------------------------------------------------ |
  | `runbooks/restore-a-lost-control-plane`   | `runbooks/recover-the-only-control-plane-with-a-snapshot`    |
  | `runbooks/rebuild-a-lost-control-plane`   | `runbooks/recover-the-only-control-plane-without-a-snapshot` |
  | `runbooks/restore-etcd-from-a-snapshot`   | `runbooks/restore-etcd-on-the-only-control-plane`            |
  | `runbooks/replace-a-lost-control-plane`   | `runbooks/replace-one-of-three-control-planes`               |
  | `procedures/recover-etcd-from-a-snapshot` | `procedures/start-etcd-from-a-snapshot`                      |
  | new                                       | `procedures/take-an-etcd-snapshot`                           |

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

### A command that asks is answered on the page

- **Decided (Ahmed, 2026-12-23):** `cluster sync` in a terminal shows its plan, asks, and applies on yes. On a step that makes the change the page says to read the plan and answer yes when it is what the step expects, with no separate `--apply`. On a step where applying is the mistake it says to answer no.
- **Why:** a yes applies the plan the reader just read; `--apply` makes a new one unseen.
- **Rejected:** "answer no" at every prompt, then `--apply`. And the text of v0.2.0, which never mentions the prompt.
- **Cost:** a stage cannot answer a prompt, so it runs the plain command and then `--apply`: the same code after the prompt, not the same keystrokes.

### A page's test provenance lives with the tests

- **Decided (lead, 2026-12-23):** what a stage ran is said in [dev-platform-tests.md](../../../docs/contributing/dev-platform-tests.md). A page keeps one line where a limit changes what the reader does ("on another host: done once, by hand").
- **Why:** the runbook guide asks for pages written from a real run, not for the run's record in the reader's first screen.

## Proof

### "Proven" means run as written, judged, and seen failing

- **Decided (lead, 2026-12-23):** a stage that reaches the page's result by other commands, or waits where the page does not, does not prove the page.
- **Why:** the audit found stages that hid a missing wait (`cluster kubeconfig`), ran a step the page lacks (removing `Failed` pods) and passed whichever way a step turned out ([#995](https://github.com/a-h-i/autark8s/issues/995)).
