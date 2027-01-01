# The wipe playbook

Erases every drive of each host the limit names, from whatever Linux it runs, and powers it off: `--limit` &lt;host&gt;[,&lt;host&gt;...].

This page is generated from `playbooks/wipe.yml` in the host collection and the task files it runs: their header comments, task names and modules.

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

## install

From `roles/install/tasks/wipe_run.yml`.

The install's observation and jump with the wipe's own guard; then, in the installer, every drive erased, and the power off.
Every task is per host: a host that is refused or fails leaves the others to go on. A drive that fails leaves its server on.

```mermaid
flowchart TB
  n1{{"Refuse a run that names no host"}}:::refuse
  subgraph p2 ["Observe, judge and wipe the host"]
    subgraph p3 ["Trust one host key for this run"]
      n4[["Create this run's known_hosts file"]]:::operator
      n5[["Read the host's key from the operator's known_hosts"]]:::operator
      n6["Keep the lines known_hosts holds for the host"]:::step
      n7[["Trust the key known_hosts holds for the host, or else the running system's key, for this run only"]]:::operator
      n8["Check every connection of this run against that key, or trust the running system's key on first use"]:::step
      n9[["Check that the server answers with the key known_hosts holds for it"]]:::operator
      n10{{"Refuse a server that answers with another key"}}:::refuse
    end
    subgraph p11 ["Observe the server"]
      n12["Describe the host as its host file declares it"]:::step
      n13["Observe the server, read only"]:::step
    end
    n14["Judge the server"]:::step
    subgraph p15 ["Write the kickstart"]
      n16["Read the admins' keys"]:::step
      n17["Check this run can write the kickstart for the host"]:::step
      n18["Write the installer's kernel arguments"]:::step
      n19["Write the kickstart without the passphrase"]:::step
    end
    n20[/"Show what the wipe erases"/]:::inform
    n21{{"Refuse before any change"}}:::refuse
    subgraph p22 ["Read the installer's checksums"]
      n23[["Read the installer's checksums from the tree, on the workstation"]]:::operator
      n24{{"Refuse a tree the workstation cannot read"}}:::refuse
      n25["Take the installer's checksums from the tree"]:::step
      n26{{"Refuse a tree that lists no checksum for the installer"}}:::refuse
    end
    n27[/"Stop the preview here"/]:::inform
    subgraph p28 ["Jump into the installer"]
      n29{{"Refuse to jump without this run's guard verdict"}}:::refuse
      subgraph p30 ["Prepare the jump"]
        n31["Install the tools the server lacks"]:::step
        n32[["Prepare the jump in a folder in the server's memory"]]:::operator
      end
      subgraph p33 ["If a task fails"]
        n34["Remove the kickstart from the server"]:::step
        n35{{"Say the server is as it was"}}:::refuse
      end
      subgraph p36 ["Jump into the installer"]
        n37[["Write the installer's host key to a file of its own"]]:::operator
        n38[["Jump into the installer and see what answers"]]:::operator
      end
      subgraph p39 ["If a task fails"]
        n40["Remove the kickstart from the server"]:::step
        n41{{"Say the jump's step failed"}}:::refuse
      end
      n42{{"Say what the jump came to"}}:::refuse
      n43[["Trust only the installer's host key from here on"]]:::operator
      n44["Check every connection against the key it must answer with"]:::step
    end
    subgraph p45 ["Erase the drives"]
      n46[["Follow the wipe"]]:::operator
      n47{{"Refuse to power off a server that is not wiped"}}:::refuse
      n48["Word the warning of a drive that only the host file names"]:::step
      n49[["Power the server off"]]:::operator
      n50[["Wait until the server no longer answers"]]:::operator
      n51{{"Refuse to call a server off that still answers"}}:::refuse
      n52[/"Say what was erased"/]:::inform
    end
  end
  subgraph p53 ["Always, at the end"]
    n54[["Remove this run's known_hosts files"]]:::operator
  end
  n1 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n10
  n10 --> n12
  n12 --> n13
  n13 --> n14
  n14 --> n16
  n16 --> n17
  n17 --> n18
  n18 --> n19
  n19 --> n20
  n20 --> n21
  n21 --> n23
  n23 --> n24
  n24 --> n25
  n25 --> n26
  n26 -->|"dry run"| n27
  n27 -->|"not a dry run"| n29
  n29 --> n31
  n31 --> n32
  n32 -.->|"a task fails"| n34
  n34 --> n35
  n32 --> n37
  n37 --> n38
  n38 -.->|"a task fails"| n40
  n40 --> n41
  n38 --> n42
  n42 --> n43
  n43 --> n44
  n44 -->|"not a dry run"| n46
  n46 --> n47
  n47 --> n48
  n48 --> n49
  n49 --> n50
  n50 --> n51
  n51 --> n52
  n52 --> n54
```
