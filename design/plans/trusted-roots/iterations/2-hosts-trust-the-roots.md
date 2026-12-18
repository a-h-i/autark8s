# Iteration 2: hosts trust the roots

Status: approved 2026-12-18 (by the lead, in the maintainer's place)

The lines this serves: [design.md](../design.md), "2. Hosts trust the roots", and [outline.md](../outline.md). Size: ordinary. One pull request, stacked on iteration 1's, which brings the setting and its check.

## Read first

- [design/hosts.md](../../../hosts.md), the role table and what a host run sets up.
- [docs/project/hosts.md](../../../../docs/project/hosts.md) and the collection's README, for the inventory's variables.
- `autark8s-tools/lib/inventory` (its header) and `tests/host-vm/run` and `verify` (their headers).

## Files

| File                                            | Responsible for                                                                                                                                                                           |
| ----------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `autark8s-tools/lib/inventory`                  | reading the files `trust.roots` names, keeping their `CERTIFICATE` blocks, refusing a file that holds any other block or is missing, and giving the text as one group var                 |
| a new role `trust_roots` in the host collection | one file of its own among the trust store's anchors holding that text, or no file when the text is empty; the store rebuilt when the file changed; Alloy restarted when the store changed |
| `playbooks/host.yml`                            | the role, first in the list                                                                                                                                                               |
| `tests/host-vm`                                 | a host that trusts the stand-ins' certificate through the setting                                                                                                                         |
| docs and the release note                       | below                                                                                                                                                                                     |

## Steps

1. **The inventory.** The group var holds the certificates of every listed file, in the order listed. Tests beside the inventory's others: two files give both certificates; no `trust` key gives an empty var; a missing file and a file with a `PRIVATE KEY` block each fail the inventory with the file's name; text outside the blocks is dropped.
2. **The role, present.** With text, the role writes its file, rebuilds the store and reports a change; a second run reports none. Tests as the other roles have them, a local run against a temporary anchors folder: the file holds the text byte for byte; the second run changes nothing; check mode changes nothing and does not fail.
3. **The role, absent.** With empty text, the role removes its file if there is one and rebuilds the store; on a host that never had one it reports no change. Tests: a root named then dropped leaves no file; a host with no root set reports no change.
4. **Alloy.** A change of the store restarts Alloy, once, at the end of the run, and only when Alloy is installed. Test: the role notifies on a change and not without one.
5. **The playbook and its generated page.** The role runs first in `host.yml`; `docs/reference/playbooks/host.md` is regenerated.
6. **The host VM run.** The stand-ins' certificate is made before the host run and named by the fixture's `trust.roots`. `verify` then shows the host reaching a stand-in over HTTPS with certificate checking on, and the role's file in the store. The upgrade run lists the new role's tasks as the ones this commit changes, and nothing else new.
7. **The pages.** The role's row in `design/hosts.md`; hosts in the setting's section of `docs/project/topology.md`; what a host run sets up in `docs/project/hosts.md`; the collection's README, for the new variable.
8. **The release note,** one file: a host run puts the named roots in the host's trust store and restarts Alloy when they change.

## What could bite

- **Alloy reads the store once, when it starts.** A reload is not enough; the test of step 4 names the restart.
- **The inventory builds JSON from text.** A PEM has newlines and `+` and `/`; it goes in through the JSON encoder the script already uses for the ingest URL. Test: step 1's two-certificate case compares bytes.
- **The role runs before the package repositories are set up,** so it may use only what the installed system has. The store's own tool is part of it.
- **`update.yml` runs part of the Alloy role alone.** It must not need the new role.
- **A dry run** must not fail where the store's tool would have run.
- **SELinux** labels the anchors folder's files by path; a file moved in from elsewhere keeps its old label, so the role writes the file in place. `verify` reads the file's label.
- **An adopter's group var of the same name** overrides the inventory's, as with the others. The README says so.

## Where it will be described

`design/hosts.md`, `docs/project/hosts.md`, `docs/project/topology.md`, the collection's README, the generated playbook page. The plan's `design.md` and README lose what this iteration built.

## Out of scope

Nodes, pods, the component, and a host-side caller other than Alloy: none sits behind a private root today.

## Decisions this plan makes

1. **The role is first in the host playbook,** before the package repositories, so an adopter's mirror behind a private root works. The cost is none: it needs nothing the later roles set up.
2. **One file in the store, owned by the role,** whose name starts with `autark8s-`.
3. **The inventory reads the files and passes text,** not paths: the role then needs no access to the project.
4. **The host VM's fixture names a root in every run,** so no run of it shows a host without one; the role's own tests cover that.
