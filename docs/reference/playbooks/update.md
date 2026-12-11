# The update playbook

Updates every package on a host.

This page is generated from `playbooks/update.yml` in the host collection and the task files it runs: their header comments, task names and modules.

## Reading the diagrams

Each diagram runs top to bottom. A dotted arrow branches to where a host's run can end. A box is a block or an included task file. An arrow's label is when the next step runs.

```mermaid
flowchart LR
  k1["A step"]:::step
  k2[["Runs on your machine"]]:::operator
  k3[/"Only shows something"/]:::inform
  k4>"Halts unless the run has --yes"]:::halt
  k5{{"Refuses: the host's run stops with an error"}}:::refuse
  k6(["Stops: ends the host's run, or the role, without an error"]):::stop
```

## Update a host's packages

```mermaid
flowchart TB
  n1["Update every package"]:::step
```
