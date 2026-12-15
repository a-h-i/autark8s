# The update playbook

Updates every package on a host, and moves Alloy to the version the role names.

This page is generated from `playbooks/update.yml` in the host collection and the task files it runs: their header comments, task names and modules.

## Reading the diagrams

Each diagram runs top to bottom, in the order the tasks run. A check ends the host's run where it stands when it fires; otherwise the run goes on down. An arrow's label is when the next step runs, and a dotted arrow is taken only when a task fails. A box is a block or an included task file.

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

## The roles in order

```mermaid
flowchart TB
  r1["Update a host's packages"]:::step
  r2["alloy"]:::step
  r1 --> r2
```

## Update a host's packages

```mermaid
flowchart TB
  n1["Update every package"]:::step
```

## alloy

From `roles/alloy/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse a host without the ingest address or password"}}:::refuse
  n2["Add Grafana's RPM repository"]:::step
  n3[/"Say what a dry run can't show before Grafana's repository is added"/]:::inform
  n4(["End the role in a dry run before Grafana's repository is added"]):::stop
  n5["Install Alloy"]:::step
  n6[/"Say what a dry run can't show before Alloy is installed"/]:::inform
  n7(["End the role in a dry run before Alloy is installed"]):::stop
  n8["Let the alloy group read the audit log"]:::step
  n9["Let the alloy group into the audit log's directory"]:::step
  n10["Give Alloy the ingest password"]:::step
  n11["Write Alloy's config"]:::step
  n12["Run Alloy"]:::step
  n1 --> n2
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n10
  n10 --> n11
  n11 --> n12
```
