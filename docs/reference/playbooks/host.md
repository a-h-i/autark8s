# The host playbook

Sets up a host from its topology: the project's trusted roots, base, its resolvers, SSH, storage, the BIOS boot loader,
libvirt, bridges and VLANs, the firewall, the API proxy, diagnosis, the libvirt and SMART exporters, the daily look
whether the host is due for updates or a reboot, and Alloy.
A dry run (`--check`) shows the storage plan first, complete on a host that lacks packages the other roles use.

This page is generated from `playbooks/host.yml` in the host collection and the task files it runs: their header comments, task names and modules.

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

## The roles in order

```mermaid
flowchart TB
  r1["autark8s_repo (dry run)"]:::step
  r2["storage (dry run)"]:::step
  r3["trust_roots"]:::step
  r4["autark8s_repo"]:::step
  r5["base"]:::step
  r6["resolvers"]:::step
  r7["ssh"]:::step
  r8["storage (not a dry run)"]:::step
  r9["boot_loaders"]:::step
  r10["libvirt"]:::step
  r11["network"]:::step
  r12["nftables"]:::step
  r13["api_proxy"]:::step
  r14["diagnostics"]:::step
  r15["libvirt_exporter"]:::step
  r16["smartctl_exporter"]:::step
  r17["host_updates"]:::step
  r18["selinux"]:::step
  r19["alloy"]:::step
  r20["storage (not a dry run)"]:::step
  r1 --> r2 --> r3 --> r4 --> r5 --> r6 --> r7 --> r8 --> r9 --> r10 --> r11 --> r12 --> r13 --> r14 --> r15 --> r16 --> r17 --> r18 --> r19 --> r20
```

## autark8s_repo

In this playbook twice: in a dry run, and in every run.

From `roles/autark8s_repo/tasks/main.yml`.

The install's kickstart writes the same key and repository file, and installs the same package.

```mermaid
flowchart TB
  subgraph p1 ["Find what a dry run can show"]
    subgraph p2 ["Find what a run would install"]
      n3["Look for autark8s-host, which requires every package a host needs"]:::step
      n5["Read what autark8s-host requires"]:::step
      n6["Look for each package it requires"]:::step
      n7["Record what packages a dry run would install"]:::step
      n8[/"Say that a run would install only autark8s-host"/]:::inform
      n9[/"Say which packages a run would install"/]:::inform
      n10[/"Say which packages a run would install before ending the dry run"/]:::inform
      n11(["End the dry run of a host without a package its roles use"]):::stop
    end
  end
  n12["Install the autark8s package signing key"]:::step
  n13["Add the autark8s package repository"]:::step
  n14["Enable EPEL, which has some of a host's packages"]:::step
  n15["Install every package a host needs"]:::step
  s4(("Start")):::step
  s4 -->|"dry run"| n3
  n3 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n10
  n10 --> n11
  n11 --> n12
  n12 --> n13
  n13 --> n14
  n14 --> n15
```

## storage

In this playbook twice: in a dry run, and when not a dry run.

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
    n9["Wait for the arrays' devices, which LVM looks for"]:::step
    n10["Activate the volume groups"]:::step
    subgraph p11 ["Observe the drives before opening anything"]
      n12["Wait for udev to finish probing devices"]:::step
      n13["Run the observation commands"]:::step
      n14["Collect the first observation"]:::step
      n15["Run the follow-up commands"]:::step
      n16["Collect the follow-ups"]:::step
      n17["Run the follow-up commands that the first ones call for"]:::step
      n18["Collect the whole observation"]:::step
      n19["Name each VM block disk's device as lsblk does"]:::step
      n20["Add the VM disks to the observation"]:::step
    end
    n21["Find the LUKS volumes the run keeps"]:::step
    n22["Look for each LUKS volume's keyfile"]:::step
    n23{{"Refuse to open a LUKS volume without its keyfile or the passphrase"}}:::refuse
    n24["Create the keyfiles' folder"]:::step
    subgraph p25 ["Open each LUKS volume the run keeps, and give it its keyfile"]
      subgraph p26 ["Find the LUKS volume of …"]
        n27["Read the drives to find a planned device"]:::step
        n28["Read what the planned device holds"]:::step
        n29["Find the planned device"]:::step
        n30{{"Refuse to go on without the planned device"}}:::refuse
        n31["Name the device"]:::step
      end
      n32["Open the closed LUKS volume with its keyfile"]:::step
      n33["Open the closed LUKS volume without a keyfile with the passphrase"]:::step
      n34{{"Stop when the passphrase didn't open the LUKS volume"}}:::refuse
      subgraph p35 ["Create the keyfile of …"]
        n36["Write …"]:::step
      end
      n37["Keep the keyfile root's alone"]:::step
      subgraph p38 ["Give the LUKS volume its keyfile as a key, as when the keyfile was lost"]
        n39["Try the keyfile on the LUKS volume"]:::step
        n40["Add the keyfile with the passphrase"]:::step
        n41{{"Stop when the keyfile wasn't added"}}:::refuse
      end
      n42["Have the drives observed again after opening the LUKS volume or adding a key"]:::step
    end
    n43["Activate the volume groups on what was opened"]:::step
  end
  n44["Observe the drives"]:::step
  n45["Plan the changes"]:::step
  n46[["Save the observation for test fixtures"]]:::operator
  n47[/"Show the plan"/]:::inform
  n48{{"Refuse before any change"}}:::refuse
  n49["Apply each action in order"]:::step
  n50["Observe the drives again"]:::step
  n51["Have udev probe again what sits on the host file's drives"]:::step
  subgraph p52 ["Wire the volumes into the boot"]
    n53["Read what the boot wiring needs"]:::step
    n54{{"Fail when the drives still differ from the host file"}}:::refuse
    n55["Create the keyfiles' folder"]:::step
    n56["Keep each keyfile root's alone"]:::step
    subgraph p57 ["Make the host's passphrase a key of each encrypted volume group"]
      n58["Find the LUKS volume of …"]:::step
      n59["Try the host's passphrase on …"]:::step
      n60{{"Stop when the LUKS volume couldn't be read"}}:::refuse
      n61["Make the host's passphrase a key of …"]:::step
      n62{{"Stop when the passphrase wasn't added"}}:::refuse
    end
    n63["Open each encrypted volume group at boot with its keyfile, after root"]:::step
    n64["Assemble each array the role makes under its name at boot"]:::step
    n65["Read /etc/mdadm.conf on a host whose root is on an array"]:::step
    n66{{"Refuse an mdadm.conf that doesn't name the root's array"}}:::refuse
    n67["Leave md out of the initramfs, so the arrays assemble after root and open by keyfile"]:::step
    n68["Remove the initramfs setting where md stays in it"]:::step
    n69["Put the SSH unlock of an encrypted root in the initramfs"]:::step
    n70["Keep the initramfs's network profile off the booted system"]:::step
    n71["Install the unit that keeps that profile on a boot with rd.bootif=0"]:::step
    n72["Have it run at such a boot"]:::step
    n73["Read what the initramfs holds"]:::step
    n74["Rebuild the initramfs when what it holds of md or of the SSH unlock is not what is wanted"]:::step
    n75["Report array events to the journal while there are arrays"]:::step
    n76["Read the root's LUKS UUID from its device"]:::step
    n77{{"Refuse a root LUKS UUID that blkid doesn't confirm"}}:::refuse
    n78["Read the kernels' arguments"]:::step
    n79["Make the initramfs open only the root's LUKS volume"]:::step
    n80["Make the initramfs assemble only the root's array"]:::step
    n81["Create libvirt's drop-in folders"]:::step
    n82["Start libvirt only after the volume groups' devices are there"]:::step
    n83["Remove libvirt's start order without volume groups"]:::step
    n84["List the files in /etc/luks"]:::step
    n85[/"Report files in /etc/luks that no volume group uses"/]:::inform
  end
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 -->|"not a dry run"| n6
  n6 -->|"not a dry run"| n8
  n8 --> n9
  n9 --> n10
  n10 --> n12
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
  n24 --> n27
  n27 --> n28
  n28 --> n29
  n29 --> n30
  n30 --> n31
  n31 --> n32
  n32 --> n33
  n33 --> n34
  n34 --> n36
  n36 --> n37
  n37 --> n39
  n39 --> n40
  n40 --> n41
  n41 --> n42
  n42 --> n43
  n43 --> n44
  n44 --> n45
  n45 --> n46
  n46 --> n47
  n47 --> n48
  n48 -->|"not a dry run"| n49
  n49 --> n50
  n50 --> n51
  n51 -->|"not a dry run"| n53
  n53 --> n54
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
  n65 --> n66
  n66 --> n67
  n67 --> n68
  n68 --> n69
  n69 --> n70
  n70 --> n71
  n71 --> n72
  n72 --> n73
  n73 --> n74
  n74 --> n75
  n75 --> n76
  n76 --> n77
  n77 --> n78
  n78 --> n79
  n79 --> n80
  n80 --> n81
  n81 --> n82
  n82 --> n83
  n83 --> n84
  n84 --> n85
```

## trust_roots

From `roles/trust_roots/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse a host without its trusted roots"}}:::refuse
  n2["Read the trusted roots file, the trust store and the record of its last rebuild"]:::step
  subgraph p3 ["Bring the trust store to the project's trusted roots"]
    n4["Remove the record of the last rebuild when the trust store needs a new one"]:::step
    n5["Write the project's trusted roots among the trust store's anchors"]:::step
    n6["Remove the trusted roots file when the project names no root"]:::step
    n7["Rebuild the trust store when its roots differ from the project's or no record matches them"]:::step
    n8["Record the roots the trust store was rebuilt with"]:::step
  end
  n1 --> n2
  n2 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
```

## base

From `roles/base/tasks/main.yml`.

```mermaid
flowchart TB
  n1["Remove firewalld, which nftables replaces"]:::step
  n2["Keep time with chrony"]:::step
  n3["Read the kernels' arguments"]:::step
  n4["Turn on pressure stall information, which the kernel ships off"]:::step
  n5["Look for the running kernel's pressure stall information"]:::step
  n6[/"Say the running kernel lacks pressure stall information until a reboot"/]:::inform
  n1 --> n2
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
```

## resolvers

From `roles/resolvers/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse a host without its resolvers"}}:::refuse
  n2["Have NetworkManager use the resolvers for every name, whatever a connection's profile lists"]:::step
  n1 --> n2
```

## ssh

From `roles/ssh/tasks/main.yml`.

```mermaid
flowchart TB
  n1["Allow root by key only, and no passwords"]:::step
  n2{{"Check an admin has an SSH key, as removing every key locks everyone out"}}:::refuse
  n3["Authorise exactly the admins' keys for root"]:::step
  n1 --> n2
  n2 --> n3
```

## boot_loaders

From `roles/boot_loaders/tasks/main.yml`.

Keeps the boot loaders of BIOS and UEFI at the installed packages, whichever the host runs with.
Only on a host that the install gave both: its system drives have a BIOS boot partition before the first megabyte.

```mermaid
flowchart TB
  n1["Compare the boot loaders with the installed packages"]:::step
  n2{{"Check that the system drives could be found"}}:::refuse
  subgraph p3 ["Keep the boot loaders of a host with both"]
    n4["Install the programs that check the boot loaders and repair the one of BIOS"]:::step
    n5["Install the unit that runs them at each boot"]:::step
    n6[/"Say what a dry run can't show before the boot loaders' unit is installed"/]:::inform
    n7["Run it at each boot"]:::step
    n8[/"Say which boot loaders are not current, and that --apply repairs them"/]:::inform
    n9["Put the files of UEFI's boot loader back from their packages"]:::step
    subgraph p10 ["Repair the boot loader of BIOS where it is not current, and check them all again"]
      n11["Run the unit"]:::step
    end
    subgraph p12 ["If a task fails"]
      n13["Read what the unit said"]:::step
      n14{{"Fail with what the unit said"}}:::refuse
    end
  end
  n1 --> n2
  n2 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 -->|"not a dry run"| n11
  n11 -.->|"a task fails"| n13
  n13 --> n14
```

## libvirt

From `roles/libvirt/tasks/main.yml`.

```mermaid
flowchart TB
  n1["Enable libvirt's modular daemons, and the read-only socket the libvirt exporter reads"]:::step
  n2["Shut VMs down cleanly when the host does"]:::step
  n3["Run libvirt-guests"]:::step
  n4["List the host's storage pools"]:::step
  n5["Define each storage pool"]:::step
  n6["Start each storage pool"]:::step
  n7["Autostart each storage pool"]:::step
  n1 --> n2
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
```

## network

From `roles/network/tasks/main.yml`.

The host bridges each cluster's VMs attach to, their VLAN ports on the uplink, and forwarding:
probe, refuse before any change, then the uplink's own profile, the kernels' command line for the remote unlock, the host-wide
settings, render, activate inside a NetworkManager checkpoint, remove what the topology dropped.

```mermaid
flowchart TB
  subgraph p1 ["Read the host's network"]
    n2["Read NetworkManager's devices"]:::step
    n3["Read NetworkManager's profiles"]:::step
    n4["Read NetworkManager's checkpoints"]:::step
    n5["Read the interfaces with their links and addresses"]:::step
    n6["Read the default route"]:::step
    n7["List the physical interfaces"]:::step
    n8["List the role's own profiles on disk"]:::step
    n9["Collect the probe"]:::step
  end
  subgraph p10 ["Refuse before any change"]
    n11["Describe the declared network"]:::step
    n12["Check the host"]:::step
    n13{{"Refuse before any change"}}:::refuse
    n14["Name the uplink"]:::step
  end
  subgraph p15 ["Have the uplink run on its saved profile"]
    n16["Read the running kernel's command line"]:::step
    n17["Read the saved profiles of network cards"]:::step
    n18["Find the uplink's saved profile"]:::step
    n19{{"Refuse a host without one saved profile that can take the uplink over"}}:::refuse
    n20[/"Say what a run would do to the uplink's profile"/]:::inform
    subgraph p21 ["Switch to the saved profile inside a checkpoint"]
      subgraph p22 ["Create a checkpoint"]
        n23["Create a checkpoint of every device that deletes new profiles and devices on rollback"]:::step
        n24["Note the checkpoint"]:::step
      end
      subgraph p25 ["Switch and verify, or roll back"]
        subgraph p26 ["Switch to the saved profile"]
          n27["Put the uplink's MAC in its saved profile"]:::step
          n28["Bring the saved profile up"]:::step
          n29["Close the SSH connection, so the next task needs a new session"]:::step
          n30["Open a new session"]:::step
          n31["Read the host's network again"]:::step
          n32["Describe it"]:::step
          n33{{"Verify that the uplink runs on its saved profile"}}:::refuse
        end
      end
      subgraph p34 ["If a task fails"]
        subgraph p35 ["Roll back and fail"]
          n36["Roll back to the checkpoint"]:::step
          n37{{"Fail after the rollback"}}:::refuse
        end
      end
      subgraph p38 ["Commit"]
        n39["Commit by destroying the checkpoint"]:::step
        n40{{"Fail when the checkpoint was gone"}}:::refuse
      end
    end
    n41["Name the uplink's saved profile as the VLAN ports' parent"]:::step
  end
  subgraph p42 ["Have the remote unlock find the uplink"]
    n43["Read the kernels' arguments"]:::step
    n44["Look for the files new kernels take their arguments from"]:::step
    n45["Read those files"]:::step
    n46["Work out the arguments"]:::step
    n47[/"Say what stays as it is"/]:::inform
    n48["Have the host's own generator read each new command line"]:::step
    n49{{"Refuse a command line that would not bring the uplink up in the initramfs"}}:::refuse
    n50[/"Say what a run would write"/]:::inform
    n51["Remove a command line for new kernels that holds nothing but the network"]:::step
    n52["Have the initramfs find the uplink by its MAC"]:::step
  end
  n53["Forward IPv4 between the uplink and the way-out bridges, and send no ICMP redirects"]:::step
  n54["Keep br_netfilter from loading, so bridged frames never cross the inet hooks"]:::step
  n55["Create virtqemud's drop-in folder"]:::step
  n56["Start virtqemud, and the VMs it autostarts, once the bridges are up"]:::step
  subgraph p57 ["Write the profiles"]
    n58["Write each bridge's profile"]:::step
    n59["Write each VLAN port's profile"]:::step
    n60["List the profiles this run wrote, and the ones whose files it changed"]:::step
  end
  subgraph p61 ["Activate the profiles inside a checkpoint"]
    n62["Decide from observed state and the profiles this run changed"]:::step
    n63[/"Show what differs and the steps that fix it"/]:::inform
    n64[/"Warn about leftover bridges kept for their ports"/]:::inform
    n65["Load the profiles, which changes no device"]:::step
    subgraph p66 ["Activate inside a checkpoint"]
      n67["Create a checkpoint"]:::step
      subgraph p68 ["Apply and verify, or roll back"]
        n69["Load the profiles"]:::step
        subgraph p70 ["Run each step"]
          n71["Strip the addresses of …"]:::step
          n72["Delete the leftover profile …"]:::step
          n73["Reapply …"]:::step
          n74{{"Refuse to bring up a bridge with ports attached when NetworkManager can't reapply it"}}:::refuse
          n75["Bring up …"]:::step
          n76["Bring up again the VLAN port that bringing up the bridge detached, of …"]:::step
        end
        subgraph p77 ["Verify from a new session"]
          n78["Close the SSH connection, so the next task needs a new session"]:::step
          n79["Open a new session"]:::step
          n80["Read the host's network again"]:::step
          n81["Compare it with the declared network"]:::step
          n82{{"Verify nothing differs and the default route is on the uplink"}}:::refuse
        end
      end
      subgraph p83 ["If a task fails"]
        n84["Roll back and fail"]:::step
      end
      n85["Commit"]:::step
    end
  end
  subgraph p86 ["Remove what the topology no longer declares"]
    n87["Remove the role's leftover files"]:::step
  end
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n11
  n11 --> n12
  n12 --> n13
  n13 --> n14
  n14 --> n16
  n16 --> n17
  n17 --> n18
  n18 --> n19
  n19 --> n20
  n20 --> n23
  n23 --> n24
  n24 --> n27
  n27 --> n28
  n28 --> n29
  n29 --> n30
  n30 --> n31
  n31 --> n32
  n32 --> n33
  n33 -.->|"a task fails"| n36
  n36 --> n37
  n33 --> n39
  n39 --> n40
  n40 --> n41
  n41 --> n43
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
  n56 --> n58
  n58 --> n59
  n59 --> n60
  n60 --> n62
  n62 --> n63
  n63 --> n64
  n64 --> n65
  n65 --> n67
  n67 --> n69
  n69 --> n71
  n71 --> n72
  n72 --> n73
  n73 --> n74
  n74 --> n75
  n75 --> n76
  n76 --> n78
  n78 --> n79
  n79 --> n80
  n80 --> n81
  n81 --> n82
  n82 -.->|"a task fails"| n84
  n82 --> n85
  n84 --> n85
  n85 --> n87
```

## nftables

From `roles/nftables/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse an earlier name that isn't one, or is this role's own"}}:::refuse
  subgraph p2 ["Put the uplink's card in its interface group"]
    n3["Write udev's rule for the uplink's card"]:::step
    n4["Read which interfaces are in the group"]:::step
    n5["Have udev apply the rule to the uplink's card"]:::step
    n6["Read the group with the uplink in it"]:::step
    n7["Take every other interface out of the group, once the uplink is in it"]:::step
    n8["Read the group again"]:::step
    n9{{"Refuse to load rules that would close the API ports and the nodes' way out"}}:::refuse
  end
  n10["Create the firewall's folder"]:::step
  n11["Write the firewall's table"]:::step
  n12["Install the firewall's unit"]:::step
  n13["Keep nftables.service off, since its reload flushes every table"]:::step
  n14[/"Say what a dry run can't show before the firewall's unit is installed"/]:::inform
  n15(["End the role in a dry run before the firewall's unit is installed"]):::stop
  n16["Run the firewall"]:::step
  subgraph p17 ["Have the loaded rules be the file's"]
    n18["Read which tables are loaded"]:::step
    n19["Read the loaded rules, and the tables of earlier names"]:::step
    n20["Read the rules the file loads, in a network namespace of their own"]:::step
    n21[/"Say what a dry run would load"/]:::inform
    n22["Load the file's rules"]:::step
  end
  subgraph p23 ["Remove what earlier names left"]
    n24["Find the firewall units of earlier names"]:::step
    n25["Stop and disable the firewall units of earlier names"]:::step
    n26["Remove the firewall units and the tables' files of earlier names"]:::step
    n27["Have systemd forget the removed units"]:::step
  end
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 -->|"not a dry run"| n9
  n9 --> n10
  n10 --> n11
  n11 --> n12
  n12 --> n13
  n13 --> n14
  n14 --> n15
  n15 --> n16
  n16 --> n18
  n18 --> n19
  n19 --> n20
  n20 --> n21
  n21 --> n22
  n22 --> n24
  n24 --> n25
  n25 --> n26
  n26 --> n27
```

## api_proxy

From `roles/api_proxy/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse a host without its clusters"}}:::refuse
  subgraph p2 ["Run the API proxy"]
    n3["Let HAProxy bind and connect to the API ports and its metrics port"]:::step
    n4["Write HAProxy's config"]:::step
    n5["Run the API proxy"]:::step
  end
  subgraph p6 ["Stop the API proxy"]
    n7["Stop the API proxy"]:::step
    n8["Remove HAProxy's config"]:::step
    n9["Read the local SELinux port labels"]:::step
    n10["Remove the API proxy's SELinux port labels"]:::step
  end
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n7
  n7 --> n8
  n8 --> n9
  n9 --> n10
```

## diagnostics

From `roles/diagnostics/tasks/main.yml`.

```mermaid
flowchart TB
  n1["Have atop sample every minute and keep two weeks of logs"]:::step
  n2["Run atop's logging, and its daily log rotation"]:::step
  n1 --> n2
```

## libvirt_exporter

From `roles/libvirt_exporter/tasks/main.yml`.

The exporter's binary comes from autark8s-libvirt-exporter, which the autark8s_repo role installs.

```mermaid
flowchart TB
  n1["Remove the unit settings that overrode upstream's unit"]:::step
  n2["Find upstream's RPM that earlier releases downloaded"]:::step
  n3["Remove upstream's downloaded RPM"]:::step
  n4["Write the libvirt exporter's unit, unprivileged and on localhost only"]:::step
  n5[/"Say what a dry run can't show before the libvirt exporter's unit is written"/]:::inform
  n6(["End the role in a dry run before the libvirt exporter's unit is written"]):::stop
  n7["Run the libvirt exporter"]:::step
  n8["Restart the libvirt exporter now if it changed"]:::step
  n1 --> n2
  n2 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
```

## smartctl_exporter

From `roles/smartctl_exporter/tasks/main.yml`.

The exporter's binary comes from autark8s-smartctl-exporter, which the autark8s_repo role installs.

```mermaid
flowchart TB
  n1["Remove the binary earlier releases copied to /usr/local/bin"]:::step
  n2["Find upstream's release that earlier releases downloaded and unpacked"]:::step
  n3["Remove upstream's downloaded release"]:::step
  n4["Write the smartctl exporter's unit"]:::step
  n5[/"Say what a dry run can't show before the smartctl exporter's unit is written"/]:::inform
  n6(["End the role in a dry run before the smartctl exporter's unit is written"]):::stop
  n7["Run the smartctl exporter"]:::step
  n8["Install the scripts that start SMART self-tests and log their results"]:::step
  n9["Write the self-test and report units"]:::step
  n10["Run the self-test and report timers"]:::step
  n11["Restart the smartctl exporter now if it changed"]:::step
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
```

## host_updates

From `roles/host_updates/tasks/main.yml`.

A daily look whether security updates wait and whether a reboot is due, as metrics in a file that Alloy reads. Installs no update.

```mermaid
flowchart TB
  n1["Install dnf needs-restarting"]:::step
  n2["Install the program that looks whether the host is due"]:::step
  n3["Write the units that run it"]:::step
  n4[/"Say what a dry run can't show before the host updates units are written"/]:::inform
  n5["Run the timer"]:::step
  n1 --> n2
  n2 --> n3
  n3 --> n4
  n4 --> n5
```

## selinux

From `roles/selinux/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse a host with SELinux disabled"}}:::refuse
  subgraph p2 ["Find the collectors that run outside their domain"]
    n3["Read each collector's unit"]:::step
    n4["Read the domain each running collector is in"]:::step
    n5["List the collectors that run outside their domain"]:::step
  end
  n6["Restart each collector that runs outside its domain, before enforcing"]:::step
  n7["Find the collectors that still run outside their domain"]:::step
  n8{{"Refuse to enforce while a restarted collector stays outside its domain"}}:::refuse
  n9["Enforce SELinux"]:::step
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n7
  n7 --> n8
  n8 --> n9
```

## alloy

From `roles/alloy/tasks/main.yml`.

```mermaid
flowchart TB
  n1{{"Refuse a host with an ingest and no password for it"}}:::refuse
  subgraph p2 ["Turn Alloy off in a project without an ingest"]
    n3["Look for Alloy's unit"]:::step
    n4["Stop and disable Alloy"]:::step
    n5["Read whether Alloy's unit is failed"]:::step
    n6["Clear the failure of Alloy's unit"]:::step
  end
  subgraph p7 ["Install Alloy at the version this role names"]
    subgraph p8 ["Keep the installed package from restarting Alloy on an upgrade"]
      n9["Look for the settings of Alloy's package"]:::step
      n10["Turn off the restart of Alloy's package"]:::step
    end
    n11["Add Grafana's RPM repository"]:::step
    n12[/"Say what a dry run can't show before Grafana's repository is added"/]:::inform
    n13(["End the role in a dry run before Grafana's repository is added"]):::stop
    n14["Install Alloy"]:::step
    n15[/"Say what a dry run can't show before Alloy is installed"/]:::inform
    n16(["End the role in a dry run before Alloy is installed"]):::stop
    n17["Keep a newly installed package from restarting Alloy on an upgrade"]:::step
  end
  subgraph p18 ["Send to the project's ingest"]
    n19["Let the alloy group read the audit log"]:::step
    n20["Let the alloy group into the audit log's directory"]:::step
    n21["Give Alloy the ingest password"]:::step
    n22["Write Alloy's config"]:::step
    n23["Run Alloy"]:::step
    subgraph p24 ["Restart Alloy for a trust store newer than it"]
      n25["Read when Alloy started"]:::step
      n26["Read when the trust store last changed"]:::step
      n27["Restart Alloy when it started at or before the trust store's last change"]:::step
    end
  end
  n1 --> n3
  n3 --> n4
  n4 --> n5
  n5 --> n6
  n6 --> n9
  n9 --> n10
  n10 --> n11
  n11 --> n12
  n12 --> n13
  n13 --> n14
  n14 --> n15
  n15 --> n16
  n16 --> n17
  n17 --> n19
  n19 --> n20
  n20 --> n21
  n21 --> n22
  n22 --> n23
  n23 --> n25
  n25 --> n26
  n26 --> n27
```

## storage

Runs only when not a dry run.

From `roles/storage/tasks/data_left.yml`.

Names each drive that can still hold a copy of what a removed array held.

```mermaid
flowchart TB
  n1[/"Warn about a drive that can still hold data"/]:::inform
```
