# Step 10, third stage: the small project's cluster runs on the dev platform

Status: approved 2026-12-19, steps 2 to 7 after the maintainer confirms what step 1 finds

The lines this serves: [README.md](../README.md), step 10. Size: large. One pull request.

## Outcome

`tests/e2e/run cluster` brings up the small fixture's cluster on the two hosts the `host` stage installs, with the adopter's commands, through to Flux applying this checkout's platform manifests from the namespace's Git service. A change to the CLI's cluster commands, the OpenTofu modules or `kubernetes/` is then proven on a real cluster before it merges, and `--keep` leaves the cluster for a proof of one's own.

## Read first

- [findings.md](../findings.md), "A cluster on two dev platform hosts": the path by hand at rc.4, its timings and faults.
- `tests/e2e/run`, `tests/e2e/lib.sh`, `tests/scripts/e2e-run.bats`: the `services` and `host` stages this one follows.
- [docs/contributing/dev-platform-tests.md](../../../../docs/contributing/dev-platform-tests.md), [live-proofs.md](../../../../docs/contributing/live-proofs.md).
- The runbooks an adopter follows for a new cluster, in [docs/runbooks/](../../../../docs/runbooks/README.md).

## Steps

1. **Run the path by hand first,** on the test rig, from `main`, on a host kept by `tests/e2e/run host --keep`, and report to the lead before building. It must answer:
   - **Where Flux runs.** The fixture's cluster is one control plane (2 vCPU, 6144 MiB) and no worker; nothing on `main` lets pods schedule on a control plane. Try a Talos patch in the copy that allows it, and say whether Cilium, Flux, cert-manager and Alloy fit, with the memory in use. The alternative is a larger host with a worker.
   - **Where the platform's manifests come from.** The fixture pins a platform version that is not published, and a published one would not test this checkout. Try: build the artifact from the tree, push it to the namespace's registry service, and point the copy's cluster at it. Say what happens to the signature check, and what the smallest honest stand-in is.
   - **The API name and DNS:** `api_hostname` under the namespace's suffix, the record written through the project's DNS provider setting with the RFC 2136 driver, and nodes resolving through the namespace's DNS.
   - **Trust:** the nodes and the pods trust the user's root through `trust.roots`, with no flag that turns checking off anywhere.
   - Each command, how long it took, and each place the runbooks do not say what is needed.
2. **The stage.** The host stage installs two hosts of 8 and 16 GiB in parallel on a private vSwitch on VLAN 4000. The second runs the worker with 4 vCPU and 8192 MiB. The copy pins the checkout by digest with the project root in `certSecretRef`. `tests/e2e/run cluster` does `services` and `host` first, then the adopter's commands to Flux syncing. It prints the time each step took.
3. **Judgements,** each of which can fail, with a `--break` that shows it: the nodes are Ready; every Flux layer is Ready from the namespace's Git service; a commit pushed to the repository is applied; the API server trusts the namespace's OIDC issuer; a pod reaches the namespace's S3 service through the bundle `autark8s-trust-roots`, and does not without it.
4. **Cleanup and `--keep`,** as the `host` stage: every exit, an interrupt included, removes the cluster's VMs with the server, the namespace and the copy.
5. **The refusals** before anything is made: memory, disk, the dev platform's version.
6. **The pages:** `dev-platform-tests.md` (the stage, what it proves and not, its time), `live-proofs.md` (the rows for a change to a cluster), the plan's README row.
7. **The live proof,** under "Proven live:": a full run with its timings, each `--break`, an interrupted run that leaves nothing, and a `--keep` run.

## What could bite

- **The fixture's layout is the maintainer's.** Step 1 proposes; nothing in `fixture-projects/small/` changes shape (a worker, a larger host, a scheduling patch, the pinned version) before he confirms. The stage may change its own copy freely.
- **A stand-in for the signature check** must be named in the script and on the page, and must not weaken what an adopter's cluster checks.
- **Images come from public registries** through the host's NAT; a slow pull is time, not a fault. The Talos image comes from `factory.talos.dev`.
- **Memory:** the hosts need 24 GiB plus workstation headroom; the test rig runs other sessions' work.
- **Known faults with issues:** #414 (the libvirt provider and known hosts; the `host` stage's URI parameters stand in), #771 (OpenBao's first start; the fixture takes no OpenBao unless step 1 says otherwise).

## Where it will be described

`docs/contributing/dev-platform-tests.md`. This file goes when the stage merges.

## Out of scope

Optional parts beyond what the judgements need; upgrades; running in CI; changes to `dev-platform/`, the CLI, the modules or `kubernetes/` (a fault found there is evidence for an issue).
