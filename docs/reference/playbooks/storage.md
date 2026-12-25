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
    n22["Open each closed LUKS volume with its keyfile"]:::step
    n23["Open each closed LUKS volume without a keyfile with the passphrase"]:::step
    n24["Create the keyfiles' folder"]:::step
    subgraph p25 ["Create the keyfile of each LUKS volume the run keeps"]
      n26["Write …"]:::step
    end
    n27["Keep each keyfile root's alone"]:::step
    n28["Add each kept volume's keyfile with the passphrase, as after a reinstall"]:::step
    n29["Activate the volume groups"]:::step
  end
  n30["Observe the drives"]:::step
  n31["Plan the changes"]:::step
  n32[["Save the observation for test fixtures"]]:::operator
  n33[/"Show the plan"/]:::inform
  n34{{"Refuse before any change"}}:::refuse
  n35["Apply each action in order"]:::step
  n36["Observe the drives again"]:::step
  n37["Have udev probe again what sits on the host file's drives"]:::step
  subgraph p38 ["Wire the volumes into the boot"]
    n39["Read what the boot wiring needs"]:::step
    n40{{"Fail when the drives still differ from the host file"}}:::refuse
    n41["Create the keyfiles' folder"]:::step
    n42["Keep each keyfile root's alone"]:::step
    n43["Make the host's passphrase a key of each encrypted volume group"]:::step
    n44["Open each encrypted volume group at boot with its keyfile, after root"]:::step
    n45["Assemble each array the role makes under its name at boot"]:::step
    n46["Read /etc/mdadm.conf on a host whose root is on an array"]:::step
    n47{{"Refuse an mdadm.conf that doesn't name the root's array"}}:::refuse
    n48["Leave md out of the initramfs, so the arrays assemble after root and open by keyfile"]:::step
    n49["Remove the initramfs setting where md stays in it"]:::step
    n50["Put the SSH unlock of an encrypted root in the initramfs"]:::step
    n51["Keep the initramfs's network profile off the booted system"]:::step
    n52["Read what the initramfs holds"]:::step
    n53["Rebuild the initramfs when what it holds of md or of the SSH unlock is not what is wanted"]:::step
    n54["Report array events to the journal while there are arrays"]:::step
    n55["Read the root's LUKS UUID from its device"]:::step
    n56{{"Refuse a root LUKS UUID that blkid doesn't confirm"}}:::refuse
    n57["Read the kernels' arguments"]:::step
    n58["Make the initramfs open only the root's LUKS volume"]:::step
    n59["Make the initramfs assemble only the root's array"]:::step
    n60["Create libvirt's drop-in folders"]:::step
    n61["Start libvirt only after the volume groups' devices are there"]:::step
    n62["Remove libvirt's start order without volume groups"]:::step
    n63["List the files in /etc/luks"]:::step
    n64[/"Report files in /etc/luks that no volume group uses"/]:::inform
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
  n22 --> n23
  n23 --> n24
  n24 --> n26
  n26 --> n27
  n27 --> n28
  n28 --> n29
  n29 --> n30
  n30 --> n31
  n31 --> n32
  n32 --> n33
  n33 --> n34
  n34 -->|"not a dry run"| n35
  n35 -->|"not a dry run"| n36
  n36 --> n37
  n37 -->|"not a dry run"| n39
  n39 --> n40
  n40 --> n41
  n41 --> n42
  n42 --> n43
  n43 --> n44
  n44 --> n45
  n45 --> n46
  n46 --> n47
  n47 --> n48
  n48 --> n49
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
```
