# Troubleshooting

Pages for finding out what is wrong, whatever led to it. Each one says what healthy looks like, the commands that show it, and the causes seen so far. The runbooks in [docs/runbooks/](../runbooks/README.md) say how to build things; these say how to look at them.

Every command is read only unless the page says otherwise.

## Hosts

Run `autark8s`, `curl` against mirrors, and `ssh root@<ip>` commands from your workstation; run bare shell commands as root on the host they name. `<host>` is the host's name, `<ip>` its main IPv4 address and `<uplink>` its physical NIC.

| Page                                               | When                                                                                                                                |
| -------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| [host-install.md](host-install.md)                 | The install playbook refuses, or the install fails                                                                                  |
| [host-boot-and-unlock.md](host-boot-and-unlock.md) | A host doesn't come back after a reboot, or its unlock doesn't work                                                                 |
| [host-storage.md](host-storage.md)                 | A volume group, LUKS volume, mirror or libvirt pool is missing, an array is degraded (`ArrayDegraded`), or the storage plan refuses |
| [host-drives-slow.md](host-drives-slow.md)         | A host's drives are saturated (`DriveSaturated`), or the VMs on them write slowly                                                   |
| [host-updates.md](host-updates.md)                 | A host has security updates waiting or needs a reboot, or its daily look for them fails                                             |
| [host-network.md](host-network.md)                 | A host's bridges, VLAN port, routes or firewall aren't as expected                                                                  |
| [host-selinux.md](host-selinux.md)                 | A host service works with SELinux permissive and fails enforcing, often with no denial logged                                       |

## Clusters and workloads

Run these commands from your workstation, with `eval "$(autark8s cluster kubeconfig <cluster>)"` where the page asks for it. While no control plane answers, that command keeps trying for more than five minutes: you can end it with Ctrl-C.

| Page                                                               | When                                                                                                           |
| ------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------- |
| [api-unreachable.md](api-unreachable.md)                           | `kubectl` or `talosctl` at a cluster's API name times out, gets `EOF`, or is refused                           |
| [control-plane-failed.md](control-plane-failed.md)                 | A control plane is down, or its etcd doesn't run: three questions that lead to the right runbook               |
| [control-plane-vm-stopped.md](control-plane-vm-stopped.md)         | A control plane's VM is `shut off`: whether to start it, and how to check that etcd is whole                   |
| [cross-vswitch-connectivity.md](cross-vswitch-connectivity.md)     | VMs can't reach each other across the vSwitch, or can't reach the internet                                     |
| [public-address-not-answering.md](public-address-not-answering.md) | A cluster's public address times out or resets from outside                                                    |
| [pod-cant-reach.md](pod-cant-reach.md)                             | A pod's connection to a pod, a Service or a host outside times out or is refused                               |
| [pods-short-of-resources.md](pods-short-of-resources.md)           | A pod isn't scheduled, pods are evicted, or a container is OOM-killed                                          |
| [ci-jobs-slow-or-queued.md](ci-jobs-slow-or-queued.md)             | A CI job waits long before it starts, or runs much longer than usual                                           |
| [image-automation.md](image-automation.md)                         | A new image is in the registry but isn't deployed, or `apps` stops applying on a cluster with image automation |

Keep a page short. Add a cause when one is found and understood, with the command that showed it.
