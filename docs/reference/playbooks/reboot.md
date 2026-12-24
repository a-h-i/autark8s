# The reboot playbook

Reboots a host, unlocks its root with `autark8s host unlock` when its storage says the system is encrypted, and waits until it answers again.
A reboot that can't be confirmed ends the run, before any further host goes down.
A dry run (`--check`) lists the VMs that would stop and whether the host would be unlocked, and changes nothing.

This page is generated from `playbooks/reboot.yml` in the host collection and the task files it runs: their header comments, task names and modules.

## Reading the diagrams

Each diagram runs top to bottom, in the order the tasks run. A check ends the host's run where it stands when it fires; otherwise the run goes on down. An arrow's label is when the next step runs, and a dotted arrow is taken only when a task fails. A box is a block or an included task file. A circle marks where the run starts, when the first step has a condition to show.

```mermaid
flowchart TB
  k1["A step"]:::step
  k2[["Runs on your machine"]]:::operator
  k3[/"Only shows something"/]:::inform
  k4>"Halts here unless the run is told yes (autark8s_yes)"]:::halt
  k5{{"Refuses here: the host's run stops with an error"}}:::refuse
  k6(["Stops here: the host's run, or the role, ends without an error"]):::stop
  k1 ~~~ k4
  k2 ~~~ k5
  k3 ~~~ k6
```

## Reboot a host and unlock it

```mermaid
flowchart TB
  n1["List the VMs that run"]:::step
  n3[/"Show the VMs that would stop, and whether the host is unlocked"/]:::inform
  subgraph p4 ["Reboot, unlock when encrypted, and wait"]
    n5["Reboot the host, and wait until it answers from another boot"]:::step
    n6["See whether a host with an unconfirmed reboot answers now"]:::step
    n7{{"Refuse to go on after a reboot that could not be confirmed"}}:::refuse
    n8[["Unlock the encrypted root"]]:::operator
    n9["Drop the connection to the host"]:::step
    n10["Wait until the booted host answers"]:::step
  end
  s2(("Start")):::step
  s2 -->|"dry run"| n1
  n1 -->|"dry run"| n3
  n3 -->|"not a dry run"| n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n10
```
