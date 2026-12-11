# The reboot playbook

Reboots a host, unlocks its encrypted root with autark8s-unlock, and waits until it answers again.
A dry run (`--check`) does nothing.

This page is generated from `playbooks/reboot.yml` in the host collection and the task files it runs: their header comments, task names and modules.

## Reading the diagrams

Each diagram runs top to bottom, in the order the tasks run. A check ends the host's run where it stands when it fires; otherwise the run goes on down. An arrow's label is when the next step runs, and a dotted arrow is taken only when a task fails. A box is a block or an included task file.

```mermaid
flowchart TB
  k1["A step"]:::step
  k2[["Runs on your machine"]]:::operator
  k3[/"Only shows something"/]:::inform
  k4>"Halts here unless the run has --yes"]:::halt
  k5{{"Refuses here: the host's run stops with an error"}}:::refuse
  k6(["Stops here: the host's run, or the role, ends without an error"]):::stop
  k1 ~~~ k4
  k2 ~~~ k5
  k3 ~~~ k6
```

## Reboot a host and unlock it

```mermaid
flowchart TB
  subgraph p1 ["Reboot, unlock and wait"]
    n2["Reboot the host"]:::step
    n3[["Wait for its SSH to go down"]]:::operator
    n4[["Wait for the initramfs's SSH"]]:::operator
    n5[["Unlock the encrypted root"]]:::operator
    n6["Wait until the booted host answers"]:::step
  end
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
```
