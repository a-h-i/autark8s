# Disk IO: decisions

## Scope

### Two outcomes, and seeing comes first

- **Decided (Ahmed, 2026-12-18):** the work covers both isolation (a busy VM can't starve the others on its drives) and throughput (a disposable disk may skip flushes). Per-VM disk load and drive saturation become visible before any setting is added.
- **Why:** the adopter needed both. Nobody can pick a limit, or tell whether it worked, without seeing the load.
- **Rejected:** exposing libvirt's disk options in general. It has no test for done, and some pairs of options make a VM that won't start.

### Every VM disk, not only data disks

- **Decided (Ahmed, 2026-12-18):** the settings reach system disks and data disks.
- **Why:** in the adopter's host the starved disk was a control plane's system disk, which carries etcd.

## Settings

### Intent for the cache, numbers for limits

- **Decided (Ahmed, 2026-12-18):** a disk that may be lost is declared as such, and the platform picks the cache mode. Limits are given as numbers.
- **Why:** losing a disk on a host crash is a promise about the data. A limit is a number whatever it is called, and the platform can't know the drives.
- **Rejected:** libvirt's own names (`cache: unsafe`, `io_tune`): they leak into every project and allow invalid pairs. Classes for limits (`io_class: low`): the platform would have to pick the numbers.

### Weights, not caps, on the node

- **Decided (Ahmed, 2026-12-18):** a VM's share of its host's drives is a weight, set on the node and nowhere else. No caps.
- **Why:** a cap holds a VM back while the drives are idle, and its number has to be guessed. A weight acts only under contention, as `cpu_shares` does. It is set on the node because it is a fact about the host the node sits on, and a pool can span hosts.
- **Rejected:** a pool default with a node override: the node alone is enough.

### Only data disks may skip flushes

- **Decided (Ahmed, 2026-12-18):** the trade of safety for speed applies to data disks only. A system disk always keeps its flushes.
- **Why:** a node that looks healthy after a host crash but has a damaged system disk is the worst failure here. The adopter's heavy writes were on a data disk.
- **Rejected:** the whole node, system disk included: every node of the pool would need a rebuild after a host crash.

### `scratch`, on the data disk

- **Decided (Ahmed, 2026-12-18):** a data disk that may skip flushes carries `scratch: true` in `data_disks.<name>`. Its storage class carries `-scratch` in its name.
- **Why:** it sits where the risk is, and nothing on the pool reads as "these nodes are disposable". `scratch` says what the disk is for, and a reader assumes less than the disk gives.
- **Rejected:** `durable: false`: a negative, and an awkward class name. `volatile`: suggests the disk empties at every restart. A flag on the node pool: only data disks are at risk.

### A changed `scratch` replaces the disk

- **Decided (Ahmed, 2026-12-18):** `scratch` is part of a data disk's identity. Changing it deletes the disk's volume and creates a new one, and the dry run shows it.
- **Why:** changed in place, volumes bound to the safe class would sit on a disk that can lose acknowledged writes, and nothing would show it. A removed data disk already shows as a deleted volume in the dry run.
- **Rejected:** allowing the change in place with a warning in the docs: the promise breaks silently. Allowing only scratch to safe: the topology can't tell the direction.

## Documents

### Procedures come from live runs

- **Decided (Ahmed, 2026-12-18):** each procedure this work adds, such as moving a disk to or from `scratch`, is written from a live run on the dev platform.
