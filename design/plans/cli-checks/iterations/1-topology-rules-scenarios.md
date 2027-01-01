# Iteration 1: topology rules, scenarios

Status: draft

```text
Scenario: check names a topology fault that only OpenTofu found before
  Given a project with one of these faults:
    | a cluster has more exclusive vCPUs on a host than it has exclusive cores |
    | a host lists a core as both exclusive and shared                         |
    | a VM's system disk or data disk is in a pool its host does not have      |
    | a cluster has VMs on two hosts and is on no vSwitch                      |
    | two hosts have the same libvirt_uri                                      |
    | two clusters have exclusive VMs on one host                              |
  When the operator runs `autark8s check`
  Then it fails, and names the file, the fault and what is involved
```

**Gives an adopter:** the fault while they edit, and not at the plan. The last two are found nowhere today, and wait for questions [1 and 2](../questions.md).

```text
Scenario: cluster sync stops before it changes anything
  Given a cluster with one of these faults, on a host it uses
  When the operator runs `autark8s cluster sync` for it
  Then it is refused in the words of check, no file is written and nothing is asked
```

**Gives an adopter:** no half-made sync to clean up.

```text
Scenario: a fault elsewhere does not stop work on a host
  Given a fault on one host
  When the operator runs `autark8s host configure` for another host it does not touch
  Then the play runs, after one warning that points at `autark8s check`
```

**Gives an adopter:** a repair on one host does not wait for another.

```text
Scenario: a move between two hosts is still possible
  Given a cluster on no vSwitch that lists two hosts, with all its VMs on one
  When the operator runs `autark8s check`
  Then it passes
```

**Gives an adopter:** the runbooks that list a new host before using it keep working.

## Not covered

- That OpenTofu still refuses the first four by itself: its own tests hold that.
- A cluster without VMs: today's tests hold it, and the reviewer looks that they still pass.
- **Live:** none needed. The rules read files on the workstation, and the tests run the real command on real files.
