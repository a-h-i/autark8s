# The replace_drive playbook

Looks at the mirrored system of one host: `--limit` &lt;host&gt;. With replace_drive_old it takes that drive out of its arrays, and with
replace_drive_new it fills that drive from the good one; while a copy runs it ends, its report names the array in waiting, and the
next run goes on. replace_drive_again says that a run before this one has written the boot loader.
`autark8s host replace-drive` runs it. replace_drive_report is a file on the workstation that gets what the filter
replace_drive_plan returned; replace_drive_proof is what `host prove mirror` said of the drive that stays.
replace_drive_root is for tests: a folder that stands for the host.

This page is generated from `playbooks/replace_drive.yml` in the host collection and the task files it runs: their header comments, task names and modules.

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

## Replace a drive of the mirrored system

```mermaid
flowchart TB
  n1{{"Refuse a run that does not name one host"}}:::refuse
  n2["Read the drives and arrays"]:::step
  n3["Decide what is to be done"]:::step
  n4[["Keep what was decided for the person who runs this"]]:::operator
  n5{{"Refuse before any change"}}:::refuse
  n6["Take the drive out of its arrays"]:::step
  n7{{"Refuse to call it done while an array still has a part of the drive"}}:::refuse
  n8["Fill the new drive until it is done or a copy takes longer"]:::step
  n9[["Keep what is left for the person who runs this"]]:::operator
  n1 --> n2
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
```
