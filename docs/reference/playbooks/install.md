# The install playbook

Erases and installs each host the limit names, from whatever Linux it runs: `--limit` &lt;host&gt;[,&lt;host&gt;...].

This page is generated from `playbooks/install.yml` in the host collection and the task files it runs: their header comments, task names and modules.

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

From `roles/install/tasks/install_run.yml`.

A read-only observation, the guard and the plan; then, outside `--check`, the jump into the installer, the install and the proof.
Every task is per host: a host that is refused, halts or fails leaves the others to go on.

```mermaid
flowchart TB
  n1{{"Refuse a run that names no host"}}:::refuse
  subgraph p2 ["Observe, judge and install the host"]
    n3[["Create this run's known_hosts file"]]:::operator
    n4[["Read the host's key from the operator's known_hosts"]]:::operator
    n5["Keep the lines known_hosts holds for the host"]:::step
    n6[["Trust the key known_hosts holds for the host, or else the running system's key, for this run only"]]:::operator
    n7["Check every connection of this run against that key, or trust the running system's key on first use"]:::step
    n8[["Check that the server answers with the key known_hosts holds for it"]]:::operator
    n9{{"Refuse a server that answers with another key"}}:::refuse
    n10["Check luks_passphrase against the rules for a passphrase"]:::step
    n11["Describe the host as its host file declares it"]:::step
    n12["Observe the server, read only"]:::step
    n13["Judge the server"]:::step
    subgraph p14 ["Write the kickstart, as the plan shows it"]
      n15["Read the admins' keys"]:::step
      n16["Check this install can write the kickstart for the host"]:::step
      n17["Write the installer's kernel arguments"]:::step
      n18["Write the kickstart without the passphrase"]:::step
    end
    n19[/"Show the plan"/]:::inform
    n20{{"Refuse before any change"}}:::refuse
    n21[["Read the installer's checksums from the tree, on the workstation"]]:::operator
    n22{{"Refuse a tree the workstation cannot read"}}:::refuse
    n23["Take the installer's checksums from the tree"]:::step
    n24{{"Refuse a tree that lists no checksum for the installer"}}:::refuse
    n25[/"Stop the dry run here"/]:::inform
    n26>"Halt for a warning unless the run was told yes"]:::halt
    subgraph p27 ["Jump into the installer"]
      n28{{"Refuse to jump without this run's guard verdict"}}:::refuse
      subgraph p29 ["Prepare the jump"]
        n30["Install the tools the server lacks"]:::step
        n31[["Prepare the jump in a folder in the server's memory"]]:::operator
      end
      subgraph p32 ["If a task fails"]
        n33["Remove the kickstart from the server"]:::step
        n34{{"Say the server is as it was"}}:::refuse
      end
      subgraph p35 ["Jump into the installer"]
        n36[["Write the installer's host key to a file of its own"]]:::operator
        n37[["Jump into the installer and see what answers"]]:::operator
      end
      subgraph p38 ["If a task fails"]
        n39["Remove the kickstart from the server"]:::step
        n40{{"Say the jump's step failed"}}:::refuse
      end
      n41{{"Say what the jump came to"}}:::refuse
      n42[["Trust only the installer's host key from here on"]]:::operator
      n43["Check every connection against the key it must answer with"]:::step
    end
    subgraph p44 ["Follow the install"]
      n45[["Create the file this run streams the installer's logs into"]]:::operator
      n46[["Stream the installer's logs, starting the stream again whenever it ends"]]:::operator
      subgraph p47 ["Wait for the install"]
        subgraph p48 ["Wait for the install to end"]
          n49[["Wait for …"]]:::operator
        end
      end
      subgraph p50 ["If a task fails"]
        n51["Note that the install did not end in time"]:::step
      end
      n52[["Read how the install ended"]]:::operator
      n53[["Read the new system's host key"]]:::operator
      subgraph p54 ["Stop the stream"]
        n55[["Stop streaming the installer's logs"]]:::operator
      end
      n56[["Read the last lines the installer streamed"]]:::operator
      n57{{"Refuse to reboot a failed install"}}:::refuse
      n58{{"Refuse to reboot an installer that stopped answering"}}:::refuse
      n59{{"Refuse to reboot without the new system's host key"}}:::refuse
      n60[["Let the installer reboot"]]:::operator
      n61[["Trust only the new system's host key from here on"]]:::operator
    end
    subgraph p62 ["Prove the installed system answers"]
      n63["Wait for the installed system"]:::step
      n64["Read what answers"]:::step
      n65[["Write the new host key to known_hosts"]]:::operator
      n66[/"Say what comes next"/]:::inform
    end
  end
  subgraph p67 ["Always, at the end"]
    n68["Stop the stream of the installer's logs"]:::step
    n69[["Remove this run's known_hosts file and what it streamed"]]:::operator
  end
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n10
  n10 --> n11
  n11 --> n12
  n12 --> n13
  n13 --> n15
  n15 --> n16
  n16 --> n17
  n17 --> n18
  n18 --> n19
  n19 --> n20
  n20 --> n21
  n21 --> n22
  n22 --> n23
  n23 --> n24
  n24 -->|"dry run"| n25
  n25 -->|"not a dry run"| n26
  n26 -->|"not a dry run"| n28
  n28 --> n30
  n30 --> n31
  n31 -.->|"a task fails"| n33
  n33 --> n34
  n31 --> n36
  n36 --> n37
  n37 -.->|"a task fails"| n39
  n39 --> n40
  n37 --> n41
  n41 --> n42
  n42 --> n43
  n43 -->|"not a dry run"| n45
  n45 --> n46
  n46 --> n49
  n49 -.->|"a task fails"| n51
  n49 --> n52
  n51 --> n52
  n52 --> n53
  n53 --> n55
  n55 --> n56
  n56 --> n57
  n57 --> n58
  n58 --> n59
  n59 --> n60
  n60 --> n61
  n61 -->|"not a dry run"| n63
  n63 --> n64
  n64 --> n65
  n65 --> n66
  n66 --> n68
  n68 --> n69
```
