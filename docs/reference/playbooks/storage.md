# The storage playbook

The host's packages and the storage role: the dry run (`--check` prints the plan and changes nothing) and storage-only runs.

This page is generated from `playbooks/storage.yml` in the host collection and the task files it runs: their header comments, task names and modules.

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

## The roles in order

```mermaid
flowchart TB
  r1["autark8s_repo"]:::step
  r2["storage"]:::step
  r1 --> r2
```

## autark8s_repo

From `roles/autark8s_repo/tasks/main.yml`.

The install's kickstart writes the same key and repository file, and installs the same package.

```mermaid
flowchart TB
  subgraph p1 ["Find what a dry run can show"]
    subgraph p2 ["Find what a run would install"]
      n3["Look for autark8s-host, which requires every package a host needs"]:::step
      n4["Read what autark8s-host requires"]:::step
      n5["Look for each package it requires"]:::step
      n6[/"Say that a run would install only autark8s-host"/]:::inform
      n7[/"Say which packages a run would install"/]:::inform
      n8(["End the dry run of a host without a package its roles use"]):::stop
    end
  end
  n9["Install the autark8s package signing key"]:::step
  n10["Add the autark8s package repository"]:::step
  n11["Enable EPEL, which has some of a host's packages"]:::step
  n12["Install every package a host needs"]:::step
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

## storage

From `roles/storage/tasks/main.yml`.

Makes the host's drives match its `storage` block: observe, plan, refuse or show, apply, wire the boot.

```mermaid
flowchart TB
  n1{{"Refuse encrypted volume groups without the host's passphrase"}}:::refuse
  subgraph p2 ["Refuse a keyfile a failed run left short"]
    n3["Read the size of each encrypted volume group's keyfile"]:::step
    n4{{"Refuse a keyfile that isn't 64 bytes"}}:::refuse
  end
  n5["Describe the host's declared storage for the planner"]:::step
  n6["Start libvirt's QEMU socket, which the observation asks for the host's VMs"]:::step
  subgraph p7 ["Assemble arrays and open LUKS volumes the host file names"]
    n8["Assemble the arrays found on the drives"]:::step
    subgraph p9 ["Observe the drives before opening anything"]
      n10["Wait for udev to finish probing devices"]:::step
      n11["Run the observation commands"]:::step
      n12["Collect the first observation"]:::step
      n13["Run the follow-up commands"]:::step
      n14["Collect the follow-ups"]:::step
      n15["Run the follow-up commands that the first ones call for"]:::step
      n16["Collect the whole observation"]:::step
      n17["Name each VM block disk's device as lsblk does"]:::step
      n18["Add the VM disks to the observation"]:::step
    end
    n19["Find the LUKS volumes the run keeps"]:::step
    n20["Look for each LUKS volume's keyfile"]:::step
    n21{{"Refuse to open a LUKS volume without its keyfile or the passphrase"}}:::refuse
    n22["Create the keyfiles' folder"]:::step
    subgraph p23 ["Open each LUKS volume the run keeps, and give it its keyfile"]
      n24["Open the closed LUKS volume with its keyfile"]:::step
      n25["Open the closed LUKS volume without a keyfile with the passphrase"]:::step
      n26{{"Stop when the passphrase didn't open the LUKS volume"}}:::refuse
      subgraph p27 ["Create the keyfile of …"]
        n28["Write …"]:::step
      end
      n29["Keep the keyfile root's alone"]:::step
      subgraph p30 ["Give the LUKS volume its keyfile as a key, as after a reinstall"]
        n31["Try the keyfile on the LUKS volume"]:::step
        n32["Add the keyfile with the passphrase"]:::step
        n33{{"Stop when the keyfile wasn't added"}}:::refuse
      end
    end
    n34["Activate the volume groups"]:::step
  end
  n35["Observe the drives"]:::step
  n36["Plan the changes"]:::step
  n37[["Save the observation for test fixtures"]]:::operator
  n38[/"Show the plan"/]:::inform
  n39{{"Refuse before any change"}}:::refuse
  n40["Apply each action in order"]:::step
  n41["Observe the drives again"]:::step
  n42["Have udev probe again what sits on the host file's drives"]:::step
  subgraph p43 ["Wire the volumes into the boot"]
    n44["Read what the boot wiring needs"]:::step
    n45{{"Fail when the drives still differ from the host file"}}:::refuse
    n46["Create the keyfiles' folder"]:::step
    n47["Keep each keyfile root's alone"]:::step
    subgraph p48 ["Make the host's passphrase a key of each encrypted volume group"]
      n49["Try the host's passphrase on …"]:::step
      n50{{"Stop when the LUKS volume couldn't be read"}}:::refuse
      n51["Make the host's passphrase a key of …"]:::step
      n52{{"Stop when the passphrase wasn't added"}}:::refuse
    end
    n53["Open each encrypted volume group at boot with its keyfile, after root"]:::step
    n54["Assemble each array the role makes under its name at boot"]:::step
    n55["Read /etc/mdadm.conf on a host whose root is on an array"]:::step
    n56{{"Refuse an mdadm.conf that doesn't name the root's array"}}:::refuse
    n57["Leave md out of the initramfs, so the arrays assemble after root and open by keyfile"]:::step
    n58["Remove the initramfs setting where md stays in it"]:::step
    n59["Put the SSH unlock of an encrypted root in the initramfs"]:::step
    n60["Keep the initramfs's network profile off the booted system"]:::step
    n61["Read what the initramfs holds"]:::step
    n62["Rebuild the initramfs when what it holds of md or of the SSH unlock is not what is wanted"]:::step
    n63["Report array events to the journal while there are arrays"]:::step
    n64["Read the root's LUKS UUID from its device"]:::step
    n65{{"Refuse a root LUKS UUID that blkid doesn't confirm"}}:::refuse
    n66["Read the kernels' arguments"]:::step
    n67["Make the initramfs open only the root's LUKS volume"]:::step
    n68["Make the initramfs assemble only the root's array"]:::step
    n69["Create libvirt's drop-in folders"]:::step
    n70["Start libvirt only after the volume groups' devices are there"]:::step
    n71["Remove libvirt's start order without volume groups"]:::step
    n72["List the files in /etc/luks"]:::step
    n73[/"Report files in /etc/luks that no volume group uses"/]:::inform
  end
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 -->|"not a dry run"| n6
  n6 -->|"not a dry run"| n8
  n8 --> n10
  n10 --> n11
  n11 --> n12
  n12 --> n13
  n13 --> n14
  n14 --> n15
  n15 --> n16
  n16 --> n17
  n17 --> n18
  n18 --> n19
  n19 --> n20
  n20 --> n21
  n21 --> n22
  n22 --> n24
  n24 --> n25
  n25 --> n26
  n26 --> n28
  n28 --> n29
  n29 --> n31
  n31 --> n32
  n32 --> n33
  n33 --> n34
  n34 --> n35
  n35 --> n36
  n36 --> n37
  n37 --> n38
  n38 --> n39
  n39 -->|"not a dry run"| n40
  n40 -->|"not a dry run"| n41
  n41 --> n42
  n42 -->|"not a dry run"| n44
  n44 --> n45
  n45 --> n46
  n46 --> n47
  n47 --> n49
  n49 --> n50
  n50 --> n51
  n51 --> n52
  n52 --> n53
  n53 --> n54
  n54 --> n55
  n55 --> n56
  n56 --> n57
  n57 --> n58
  n58 --> n59
  n59 --> n60
  n60 --> n61
  n61 --> n62
  n62 --> n63
  n63 --> n64
  n64 --> n65
  n65 --> n66
  n66 --> n67
  n67 --> n68
  n68 --> n69
  n69 --> n70
  n70 --> n71
  n71 --> n72
  n72 --> n73
```
