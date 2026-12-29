Status: draft

# The runners and BuildKit in a user namespace: scenarios

For [#1915](https://github.com/a-h-i/autark8s/issues/1915), from [the design](../design.md). The cluster is `ci`: a node for the runners, a node for the services, and the two runner sets of the starters.

**★ marks the critical scenarios,** to be read one by one: 1, 2 and 5.

## The update

**1. ★ I merge the update before I sync**

- **Given** `ci` runs v0.2 and takes jobs
- **When** I merge the update to v0.3 and don't sync
- **Then** jobs still start and pass, on the runners and the BuildKit I had
- **And** `flux get kustomizations` shows `infra-configs` as not ready and names `needs-cluster-sync`
- **And** the release note and the troubleshooting page say what that means: run `autark8s cluster sync ci`

**2. ★ I sync, and the rest follows by itself**

- **Given** the update is merged and the apps are held
- **When** I run `autark8s cluster sync ci` and it succeeds
- **Then** I do nothing more, and the next jobs run in the new pods
- **And** no node rebooted
- **And** BuildKit restarted once, and a build made before the update is still cached

**3. I sync first**

- **Given** I am on the update branch and have not merged it
- **When** I sync, commit what it wrote and then merge
- **Then** nothing is held, and jobs ran all the while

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

| Scenarios     | By                                                                                             |
| ------------- | ---------------------------------------------------------------------------------------------- |
| 1, 2, 5, 6, 8 | the live run on barn with real GitHub jobs ([the proof](../design.md#the-proof))               |
| 3             | the same run, on a second cluster start only if the first leaves a doubt                       |
| 4             | rendered: the `kustomize` check on the fixture project, and the update journey                 |
| 7             | the live run, with an image made for it                                                        |
| 9             | the live run, by adding the CI components to a cluster made with the change                    |
| 10, 11        | tests: the OpenTofu test of the machine configs, and the test of the handler on a changed copy |

No separate acceptance tests are proposed: what could be misread here shows only on a cluster with GitHub, so the live run is the acceptance.

**Not covered:** kind and QEMU, which are tried and reported but not promised. A job that runs during the sync: what happens to it is measured, and the note then says whether to sync while no job runs.
