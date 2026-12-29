Status: draft

# The runners and BuildKit in a user namespace: scenarios

For [#1915](https://github.com/a-h-i/autark8s/issues/1915), from [the design](../design.md). The cluster is `ci`: a node for the runners, a node for the services, and the two runner sets of the starters.

The maintainer decided the design on 2026-12-29. Scenarios 1 to 3 were rewritten to that decision and wait for a yes.

**★ marks the critical scenarios,** to be read one by one: 1, 2, 3 and 5.

## The update

**1. ★ I merge before I sync**

- **Given** `ci` runs v0.2 and takes jobs
- **When** I merge the update to v0.3 and don't sync
- **Then** new jobs wait at GitHub and don't fail, for up to the 24 hours GitHub lets a job wait
- **And** a job that already has a runner goes on, unless it needs BuildKit, which is down: then it fails
- **And** the pods' events name `user-namespaces`, and the release note and the troubleshooting page say what to run

_How sure:_ that the new pods don't start was seen in a trial. That jobs wait, and what running jobs do, is read in the source and in GitHub's documentation. The live run decides, and the note follows it.

**2. ★ The sync alone puts it right**

- **Given** I merged first, and jobs are waiting
- **When** I run `autark8s cluster sync ci` and it succeeds
- **Then** I do nothing more: the runners and BuildKit start, and the waiting jobs run
- **And** no node rebooted

_How sure:_ read in the source, not run.

**3. ★ I update as the note says**

- **Given** I am on the update branch and have not merged it
- **When** I sync `ci`, commit what it wrote and then merge
- **Then** jobs start and pass after the sync, on the runners I had, and after the merge, on the new ones
- **And** no node rebooted
- **And** BuildKit restarted once, at the merge, and a build made before the update is still cached

**4. My patches mean what they meant**

- **Given** I changed the sizes in the starters, gave `dind` another registry mirror and added an init container of my own
- **When** I update
- **Then** each of my changes is on the same container or volume as before
- **And** `update` asked me to change no file

## The jobs

**5. ★ What ran before still runs**

- **Given** the updated cluster
- **When** a GitHub workflow uses `container:`, a service container, `docker compose`, `docker/setup-buildx-action`, an image build on the shared BuildKit, or `docker run --privileged`
- **Then** each job passes as it did before the update

**6. Root in a job is nobody special on the node**

- **Given** the updated cluster
- **When** a job container or a build step runs as root
- **Then** on the node its processes belong to an ordinary, unprivileged user

**7. An image with an ID above 65535**

- **Given** an image with a file or a user whose ID is above 65535
- **When** a job uses it
- **Then** it fails, and the capability page names this limit and the two ways out: rebuild the image, or give each pod a larger range

**8. I need the old form back**

- **Given** a job of mine can't run in a user namespace
- **When** I add the patch from the capability page to one runner set
- **Then** that set runs as in v0.2, and the other set and BuildKit stay in theirs

## New clusters, and clusters without CI

**9. A new cluster**

- **Given** a new project with a `runners` pool and the CI components
- **When** I sync and bootstrap the cluster as the runbook says
- **Then** the runners and BuildKit come up in user namespaces, with no extra step

**10. A cluster without a `runners` pool**

- **When** I update and sync it
- **Then** this change alters nothing on its nodes

## For the platform's developers

**11. Talos changes its default handler**

- **Given** a pull request that bumps Talos to a version whose default containerd handler differs from the one ours repeats
- **When** its checks run
- **Then** one fails and names the difference

## How each is shown

| Scenarios        | By                                                                                                           |
| ---------------- | ------------------------------------------------------------------------------------------------------------ |
| 1, 2, 3, 5, 6, 8 | the live run on barn with real GitHub jobs, the update both ways round ([the proof](../design.md#the-proof)) |
| 4                | rendered: the `kustomize` check on the fixture project, and the update journey                               |
| 7                | the live run, with an image made for it                                                                      |
| 9                | the live run, by adding the CI components to a cluster made with the change                                  |
| 10, 11           | tests: the OpenTofu test of the machine configs, and the test of the handler on a changed copy               |

No separate acceptance tests are proposed: what could be misread here shows only on a cluster with GitHub, so the live run is the acceptance.

**Not covered:** kind and QEMU, which are tried and reported but not promised. A job that runs during the sync: what happens to it is measured, and the note then says whether to sync while no job runs. A cluster that runs BuildKit or the runners without a pool called `runners`: the note covers it.
