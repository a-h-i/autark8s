# Decisions

## Checks and commands

### The facade is the interface for commands

- **Decided (the maintainer, 2026-12-31):** the rules live in `topology` and run in its existing validation. A command never names a check and never calls the runner.
- **Rejected:** checks that a command can call by name. A command would then have to know which checks matter to it.

### An outside tool's answer is a method of the facade

- **Decided (the maintainer, 2026-12-31):** when a command first needs one, it is a method of the facade, with its code in a package below. None is built now.

## Topology rules

### Two clusters with exclusive VMs on one host are refused

- **Decided (the maintainer, 2027-01-01):** one of the clusters must use shared cores there.
- **Why:** OpenTofu gives cores out per cluster, so both get [the same ones](findings.md#topology), and a count of vCPUs does not see it.
- **Rejected:** giving cores out across clusters in the module. A change in one cluster could then move the cores of another's running VMs.

### Two hosts with one `libvirt_uri` are refused

- **Decided (the maintainer, 2027-01-01).**
- **Why:** the plan sends the VMs of both hosts to one server. Nothing but tests shares one.

## Downloads

### A download has a time limit, retries a little and ends in a clear error

- **Decided (the maintainer, 2026-12-31):** and the help and the docs say what needs the network.
- **Rejected:** a retry of ours around `cosign`, `flux`, `kubeconform` or `tofu`. Each has its own already, so three of ours would make nine attempts. OpenTofu's modules are the exception: it makes one attempt.

### The limits are constants

- **Decided (the maintainer, 2027-01-01):** 10 s an attempt, 3 attempts and 45 s in all for GitHub, 1 minute for the signature, 2 minutes for the release's files. What each rests on is in [findings.md](findings.md#downloads); the minute for the signature is a guess.

### Schemas, modules and providers are stopped after 60 s in which nothing arrives

- **Decided (the maintainer, 2027-01-01):** a function watches the folder the tool writes to.
- **Rejected:** a plain limit of 10 minutes on the whole download, which needs no watcher. It would cut off a slow line that still moves, and leave a dead one waiting for 10 minutes.
