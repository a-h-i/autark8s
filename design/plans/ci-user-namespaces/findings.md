# Findings

Versions: Talos v1.15.0, containerd v2.3.9, Kubernetes v1.37.4, ARC 0.15.1, Flux 2.10.2 with kustomize-controller v1.10.3.

## Run in a trial on the dev platform

The pods came from the rendered scale set, with the runner's process replaced by a sleep. No GitHub job was run.

- **The form in [the design](design.md#what-changes) works** for the Docker calls a runner makes: a job container with the workspace, a service, compose, an image build, `docker run --privileged`, buildx with its container driver, and the memory limit of the pod. The full set ran on a variant that also made `/sys` writable in the handler's own base spec. On the form proposed here, `docker run --privileged` and the memory limit were run.
- **Each part is needed.** Without the kernel setting the pod does not start. Without the handler `dockerd` can't write its cgroup and restarts in a loop. Without the privileged init container `docker run --privileged` fails.
- **BuildKit** needs the kernel setting and `hostUsers: false`. It kept its cache volume through the change and back.
- **Both Talos documents applied without a reboot.**

## Rendered, 2026-12-29

`kustomize build` of the `ci` apps of `examples/reference` and `fixture-projects/forgejo`, with the platform's manifests before and after the change:

- **The two differ only in the lines of this change,** for both runner sets and BuildKit.
- **Patches by position keep their meaning:** an added environment variable on `initContainers/2`, and an init container added at the end, at 3 or at 0.
- **`replace` of `initContainers/2/securityContext/privileged` still builds,** though the key is gone, and so does a merge patch that replaces the list of init containers.

## Read in the source

- **A sync from the unmerged update branch works for v0.2 to v0.3,** read from v0.2.0 to `main` at `b9dd4253`:
  - `cluster sync` looks at no branch. It takes the modules' digest from the working tree, and the state is in the project's S3 store, not in git.
  - It changes three things outside the project's files: the DNS at the providers, the state, and the VMs with their machine configs. The DNS it wants is the same in v0.2.5 and v0.3, and `update` refuses a cluster that still has its v0.1 DNS.
  - The modules of v0.2.5 and `main` differ only in a README. What v0.2.1 to v0.2.5 changed in them needs nothing from the cluster's manifests.
  - What else is new in sync, such as the made passwords, the ingest's list and the issuers, is files. They are committed on the branch and reach the cluster at the merge.
  - No note in `docs/releases/unreleased/` asks for the merge before a sync.
- **ARC on a change of the pod** (0.15.1, `ephemeralrunnerset_controller.go`, `ephemeralrunner_controller.go`): it deletes idle and pending runners and leaves running ones. It waits for a pod whose runner has no status yet, with no time limit seen, and doesn't mark it failed.
- **GitHub cancels a job that waits 24 hours** for a self-hosted runner ([limits](https://docs.github.com/en/actions/reference/limits)).
- **The kubelet refuses a pod with `hostUsers: false`** whose handler is not there or can't do user namespaces, and names the handler (`pkg/kubelet/userns/userns_manager.go`). It asks containerd for its handlers every 5 seconds (`updateRuntimeUp` in `pkg/kubelet/kubelet.go`), so it should see a new one without a restart.
- **`procMount: Unmasked` needs `hostUsers: false`,** and `hostPID` and `hostIPC` are refused with it (`pkg/apis/core/validation/validation.go`).
- **User namespaces and `procMount` are on by default from Kubernetes v1.33** and final in v1.36 (`pkg/features/kube_features.go`).
- **The position of the privileged init container doesn't matter:** the kubelet looks at every container of the pod (`HasPrivilegedContainer`), and containerd then makes `/sys` writable (`internal/cri/server/podsandbox/sandbox_run.go`).
- **`SysctlConfig` and `CRICustomizationConfig`** exist in Talos v1.14.0, v1.14.4 and v1.15.0, and provider 0.12.0 is built with v1.14.0. A change of the second restarts containerd by itself.
- **Talos's default handler** is the same in `hack/cri-plugin.part` of v1.14.4 and v1.15.0, and in the v1.15.0 image at `/etc/cri/conf.d/00-base.part`.
- **`autark8s check` runs `cluster sync --check`** for every cluster (`check.d/cluster-files.sh`), and `cluster sync` writes its files before it applies the plan (`cli/autark8s/cmd/cluster/sync.go`).

## Not checked

- A real job through ARC and GitHub.
- A sync from an unmerged update branch, on a cluster.
- What who merged first sees: that new jobs wait and don't fail, and that a sync alone starts the pods, follows from the source and was not run.
- The old runner pods on a synced node.
- Whether a running job survives the restart of containerd in the sync.
- kind, QEMU, and jobs that use a GPU or FUSE.
- The speed of builds, volumes and the network.
- Talos v1.14 nodes with the change.
