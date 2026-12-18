# Disk IO: outline

Agreed with Ahmed on 2026-12-18. The reasons for each choice are in [decisions.md](decisions.md).

## Why

- A CI VM on an HDD mirror saturated the drives and starved the other VMs on them, a control plane's system disk included, which carries etcd ([#753](https://github.com/a-h-i/autark8s/issues/753)).
- The adopter found it with `iostat` by hand. The platform showed nothing, and had no setting to offer but tmpfs for the runners.

## What changes

1. **Seeing:** an adopter sees, per host, which VM loads the drives and how saturated they are.
2. **Sharing:** a busy VM no longer starves its neighbours on the same drives.
3. **Scratch disks:** a data disk that holds nothing worth keeping can trade safety for speed.

We'd know by:

- the dashboard names the busy VM;
- a control plane's write latency holds while a runner on the same drives writes flat out;
- a CI job on a scratch disk finishes sooner.

## Demo moment

A runner VM writes flat out beside a control plane on the same drives.

- The dashboard shows the runner as the source.
- With weights set, the control plane's write latency stays flat.
- With the runner's data disk marked `scratch`, the job is faster.

## First version

Three slices, in this order:

1. **Seeing:** per-VM disk load and drive saturation on a hosts dashboard, and an alert on sustained saturation. On for every host, with no setting.
2. **Sharing:** a weight on the node, which shares the host's drives under contention as `cpu_shares` shares the cores.
3. **Scratch disks:** `scratch: true` on a data disk. Its storage class carries `-scratch` in its name and its labels, and `any-disk` never picks it.

Each procedure the work adds, such as moving a disk to or from `scratch`, is written from a live run on the dev platform.

## Not doing

- **Caps** on a VM's disk IO: they hold a VM back while the drives are idle.
- **Libvirt's disk options in general.**
- **Scratch system disks:** a node whose system disk was damaged by a host crash can look healthy.
- **Telling SMR drives from CMR ones:** its own issue, [#757](https://github.com/a-h-i/autark8s/issues/757).

It would be a failure if a volume sat on a scratch disk whose class didn't say so, or if weights didn't hold on LUKS over mdadm.

## Choices that are costly to reverse

- **The cache is set by intent, the share by a number.**
- **The weight is set on the node only,** with no pool default.
- **`scratch: true` sits on the data disk,** and `-scratch` in the class name.
- **A changed `scratch` replaces the disk:** the dry run shows the deleted volume.

## Assuming

- The weight's name is settled once the first spike below says weights work.
- The dev platform can show contention between two VMs without real HDDs.

## Open questions, each for a spike

- Do weights hold through LUKS and mdadm, and do they need the BFQ scheduler on the host's drives? If they don't hold, sharing comes back to Ahmed: caps are not the fallback.
- Does a scratch disk (`cache=unsafe`) remove the cost of flushes on this stack?
- Can the provider replace a volume on a changed `scratch` without recreating the VM?
- Which metrics the libvirt exporter and the node exporter already give, per VM disk and per drive?
