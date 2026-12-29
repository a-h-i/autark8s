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
    n14["Check luks_passphrase against the rules for a passphrase"]:::step
    n15["Judge the server"]:::step
    subgraph p16 ["Write the kickstart, as the plan shows it"]
      n17["Read the admins' keys"]:::step
      n18["Check this run can write the kickstart for the host"]:::step
      n19["Write the installer's kernel arguments"]:::step
      n20["Write the kickstart without the passphrase"]:::step
    end
    n21[/"Show the plan"/]:::inform
    n22{{"Refuse before any change"}}:::refuse
    subgraph p23 ["Read the installer's checksums"]
      n24[["Read the installer's checksums from the tree, on the workstation"]]:::operator
      n25{{"Refuse a tree the workstation cannot read"}}:::refuse
      n26["Take the installer's checksums from the tree"]:::step
      n27{{"Refuse a tree that lists no checksum for the installer"}}:::refuse
    end
    n28[/"Stop the dry run here"/]:::inform
    n29>"Halt for a warning unless the run was told yes"]:::halt
    subgraph p30 ["Jump into the installer"]
      n31{{"Refuse to jump without this run's guard verdict"}}:::refuse
      subgraph p32 ["Prepare the jump"]
        n33["Install the tools the server lacks"]:::step
        n34[["Prepare the jump in a folder in the server's memory"]]:::operator
      end
      subgraph p35 ["If a task fails"]
        n36["Remove the kickstart from the server"]:::step
        n37{{"Say the server is as it was"}}:::refuse
      end
      subgraph p38 ["Jump into the installer"]
        n39[["Write the installer's host key to a file of its own"]]:::operator
        n40[["Jump into the installer and see what answers"]]:::operator
      end
      subgraph p41 ["If a task fails"]
        n42["Remove the kickstart from the server"]:::step
        n43{{"Say the jump's step failed"}}:::refuse
      end
      n44{{"Say what the jump came to"}}:::refuse
      n45[["Trust only the installer's host key from here on"]]:::operator
      n46["Check every connection against the key it must answer with"]:::step
    end
    subgraph p47 ["Follow the install"]
      n48[["Create the file this run streams the installer's logs into"]]:::operator
      n49[["Stream the installer's logs, starting the stream again whenever it ends"]]:::operator
      subgraph p50 ["Wait for the install"]
        subgraph p51 ["Wait for the install to end"]
          n52[["Wait for …"]]:::operator
        end
      end
      subgraph p53 ["If a task fails"]
        n54["Note that the install did not end in time"]:::step
      end
      n55[["Read how the install ended"]]:::operator
      n56[["Read the new system's host key"]]:::operator
      subgraph p57 ["Stop the stream"]
        n58[["Stop streaming the installer's logs"]]:::operator
      end
      n59[["Read the last lines the installer streamed"]]:::operator
      n60{{"Refuse to reboot a failed install"}}:::refuse
      n61[/"Say what the install repaired"/]:::inform
      n62{{"Refuse to reboot an installer that stopped answering"}}:::refuse
      n63{{"Refuse to reboot without the new system's host key"}}:::refuse
      n64[["Let the installer reboot"]]:::operator
      n65[["Trust only the new system's host key from here on"]]:::operator
    end
    subgraph p66 ["Prove the installed system answers"]
      n67["Wait for the installed system"]:::step
      n68["Read what answers"]:::step
      n69[["Write the new host key to known_hosts"]]:::operator
      n70[/"Say what comes next"/]:::inform
    end
  end
  subgraph p71 ["Always, at the end"]
    n72["Stop the stream of the installer's logs"]:::step
    n73[["Remove this run's known_hosts file and what it streamed"]]:::operator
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
  n14 --> n15
  n15 --> n17
  n17 --> n18
  n18 --> n19
  n19 --> n20
  n20 --> n21
  n21 --> n22
  n22 --> n24
  n24 --> n25
  n25 --> n26
  n26 --> n27
  n27 -->|"dry run"| n28
  n28 -->|"not a dry run"| n29
  n29 -->|"not a dry run"| n31
  n31 --> n33
  n33 --> n34
  n34 -.->|"a task fails"| n36
  n36 --> n37
  n34 --> n39
  n39 --> n40
  n40 -.->|"a task fails"| n42
  n42 --> n43
  n40 --> n44
  n44 --> n45
  n45 --> n46
  n46 -->|"not a dry run"| n48
  n48 --> n49
  n49 --> n52
  n52 -.->|"a task fails"| n54
  n52 --> n55
  n54 --> n55
  n55 --> n56
  n56 --> n58
  n58 --> n59
  n59 --> n60
  n60 --> n61
  n61 --> n62
  n62 --> n63
  n63 --> n64
  n64 --> n65
  n65 -->|"not a dry run"| n67
  n67 --> n68
  n68 --> n69
  n69 --> n70
  n70 --> n72
  n72 --> n73
```
