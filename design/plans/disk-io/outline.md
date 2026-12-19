# Disk IO: outline

Agreed with Ahmed on 2026-12-18, and narrowed on 2026-12-19 after the spike in [findings.md](findings.md). The reasons for each choice are in [decisions.md](decisions.md).

## Why

- A CI VM on an HDD mirror saturated the drives and starved the other VMs on them, a control plane's system disk included, which carries etcd ([#753](https://github.com/a-h-i/autark8s/issues/753)).
- The adopter found it with `iostat` by hand. The platform showed nothing, and had no advice to give but tmpfs for the runners.

## What changes

- **Seeing:** an adopter sees, per host, which VM loads the drives and how saturated they are, and is alerted when the drives stay saturated.
- **Guidance:** the docs say what to do about it with what the platform has: where to place VMs, and tmpfs for runners.

We'd know by: the alert fires on a host whose drives stay saturated, and the dashboard names the VM that writes.

## Demo moment

A VM writes flat out beside another on the same drives of a dev platform host. The alert fires, the dashboard shows the writer and the drives' queue, and the troubleshooting page leads from the alert to the way out.

## First version

One iteration: the dashboard, the alert and the guidance.

## Not doing

- **Sharing a host's drives between VMs by weight:** weights do not hold on the hosts' storage stack.
- **Caps** on a VM's disk IO: they hold a VM back while the drives are idle.
- **Scratch disks** that skip flushes: they starve the VMs beside them.
- **Libvirt's disk options in general.**
- **Telling SMR drives from CMR ones:** its own issue, [#757](https://github.com/a-h-i/autark8s/issues/757).
- **Other storage stacks under TopoLVM:** a study of its own, after this.

It would be a failure if the alert fired through every mirror rebuild, or if the dashboard could not tell which VM writes.

## Assuming

- The dev platform can show two VMs contending for a host's drives without real HDDs.
