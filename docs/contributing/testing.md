# How autark8s is tested

How the platform is tested, where the tests run, and what they can't prove, for anyone changing it. How to write a test or a check is in [test-writing-guide.md](test-writing-guide.md).

## 1. The approach

- **Most tests need no cluster, host or real secret.** The checks and the unit, script and module tests run on fixtures, so anyone can run them, and CI does on every change. Two fixture projects stand in for an adopter's: [forgejo](../../fixture-projects/forgejo/), with three clusters on four hosts, is what most checks and the rendering tests run on; [small](../../fixture-projects/small/), with two hosts and one cluster, is what the end-to-end test runs against the dev platform, and every check runs on it too (`mise run check-fixture`). Configs render from throwaway secrets.
- **The rest run against something real, made for the test or set aside for it:**
  - the VM tests start throwaway QEMU VMs, and need KVM;
  - the DNS drivers' live tests reach a sandbox zone at each provider, with that account's credentials;
  - the ADI bridge's live test makes a kind cluster;
  - the [kind tests](#the-kind-tests) make one for each component;
  - [completion-container](../../mise-tasks/tests/manage-projects/completion-container) makes a project, and presses Tab in bash, zsh and fish with the real mise in rootless podman;
  - [kubeconfig-containers](../../mise-tasks/tests/manage-clusters/kubeconfig-containers) starts three Talos control planes and the API proxy in rootless podman, removes the first one by name, and runs `cluster kubeconfig`;
  - [snapshot-containers](../../mise-tasks/tests/manage-clusters/snapshot-containers) starts a control plane and an S3 server in rootless podman, and holds `cluster snapshot verify` and `decrypt` to real files: one of `cluster snapshot take`, and two that the released `talos-backup` uploads, for a post-quantum age key and a classic one;
  - [upgrade-containers](../../mise-tasks/tests/manage-clusters/upgrade-containers) starts three control planes and a worker in rootless podman, bootstraps Kubernetes and runs `cluster upgrade` across a minor and then by a patch to the fixture's version, after dry runs with one etcd frozen and with a worker without its CNI config, whose faults the command must name. It holds the step lines the pinned `talosctl` prints for both upgrades to [the recording](../../cli/internal/upgrade/testdata/talosctl-upgrade-k8s.yaml) the CLI's tests replay;
  - the end-to-end test (`mise run e2e`) runs a project's commands against the dev platform's services on a workstation or the test rig; its `host` stage (`tests/e2e/run host`) installs both hosts on two dev platform servers, `cluster` runs the small cluster through Flux, `volumes` adds a data disk and TopoLVM, `worker` removes a worker that has one, and `full` has certificates, the shared Gateway and the observability stack; [dev-platform-tests.md](dev-platform-tests.md) has every stage, such as moving, restoring and rebuilding a control plane;
  - the dev platform's live tests ([dev-platform/tests/](../../dev-platform/tests/)) change the machine's network and trust store and call `sudo`, so they run on [the test rig](live-proofs.md#3-the-machines), or on a workstation of your own.
- **A check holds files to a rule; a test runs code and judges what it does.** The checks of a project's files are in [cli/internal/check/home/check.d/](../../cli/internal/check/home/check.d/): `autark8s check` runs them, and every project runs them too. The checks of this repo's own files are file tasks in [mise-tasks/check/](../../mise-tasks/check/). `mise run check` runs both, with the linters: every task tagged `check`. Each check's header says what it holds and why.
- **Each behaviour is tested once, at the lowest layer that shows it:**
  - logic, in unit tests: Go for the CLI, the dev platform and ADI, pytest for the host collection's filter and action plugins;
  - scripts and Ansible tasks, in bats with the real binaries `mise.toml` pins (and the checkout's `autark8s` CLI) on `PATH` and stubs for external tools ([mise-tasks/tests/](../../mise-tasks/tests/), with shared helpers and fixtures in [tests/scripts/](../../tests/scripts/));
  - OpenTofu modules, in `tofu test` with the providers mocked;
  - the `install`, `host` and `wipe` playbooks, for real, against throwaway QEMU VMs ([tests/host-vm/](../../tests/host-vm/));
  - the DNS drivers and the ADI bridge, in live tests against a sandbox zone or a kind cluster;
  - the dev platform's daemons, in live tests on the workstation.
- **Code that can destroy data decides in a pure function.** The storage planner and the install guard take raw command output and give back a plan or a refusal. Every plan in their tests is checked against an invariant worked out from the raw output alone: what must not be touched. The invariant catches a plan that no single test expected.
- **Real output becomes a fixture.** A capture from a real host, or a real tool's output, is the fixture before the code is written. A design taken from documentation misses what real systems do.
- **Mocks and stubs pin a shape.** A fact that only a real run showed goes back into the test that pins it, so the next change can't lose it.

## 2. Where they run

- **While working:** the part that covers the change. [AGENTS.md](../../AGENTS.md#how-to-work) has the commands.
- **Before each push:** the git pre-push hook runs the checks and tests on the tip of each pushed branch, in a temporary worktree of that commit, and leaves the tests of package publishing, and `snapshot-containers` and `upgrade-containers`, which start a cluster on every change of the CLI, to CI, and `unit:cli-race` to its night ([workstation-setup.md](workstation-setup.md)). What a change does not affect is replayed. The first push after others merged also runs what their changes affect, once on each machine.
- **Every test run of a user shares one systemd slice:** the hook, `mise run check`, `test` and `pre-push`, and `scripts/run-tests`. It gives way to other work and has a soft limit on memory, and what a run leaves running is stopped when it ends, where systemd can ([workstation-setup.md](workstation-setup.md#the-tests-slice)). One task by itself, such as `mise run check:format`, runs outside it.
- **In CI, on every pull request and on `main`:** the same set, plus the heavier workflows: the VM tests, the package checks, the live driver tests, the repo's image scan (`images.yaml`), the Go module scan (`scan-go.yaml`) and CodeQL. A heavy workflow runs only when a path it watches changes; its `on.push.paths` lists them. A pull request reports one required result, `ci / gate`, which also passes for a workflow that was skipped.
- **`check` runs in parts, side by side,** each in a job with a task cache of its own: `hosts`, `others`, `units` with the static checks, and `journey` ([scripts/check-part](../../scripts/check-part)). A new folder of script tests runs in `others`.
- **The package checks (`pkg-check.yaml`)** are selected by `packaging/checks` rather than `on.push.paths`. They run on a pull request for the packages it changes, unless it goes into a release branch, and on `main` only before a publish ([packaging/README.md](../../packaging/README.md#release-a-package)).
- **The tests of package publishing** (`publish-deb`, `publish-rpm`, `verify-rpm-repo`) run scripts in a container, so no pass is stored. On a pull request, unless it goes into a release branch, and on a push to `main` they run only when something they test has changed, in jobs of their own (`publish-deb-test.yaml`, `publish-rpm-test.yaml`), and not in `check`. A pull request that changes `ci.yaml` or `scripts/changed-workflows` starts these tests and every other job that `ci.yaml` picks by its paths; a change to `ci.yaml` starts every package check too. Into a release branch, neither these tests nor a package check starts. Every night, at a release and with `mise run test` they run like every script test.
- **A passed check or lint is replayed** like a script test: the checks of `mise-tasks/check/` that list their sources, `lint:go`, `lint:shell`, `lint:workflows` and `lint:schemas` (`mise-tasks/lint/`) and `check-fixture`. Each runs again when a file it reads, `mise.lock` or a tool's version changes. `check-platform`, `check:format`, `check:dashboard-assets`, `check:mise-env`, `check:task-sources` and `check:tool-pins` run every time. `lint:embedded-check-tools`, `lint:skip-capabilities` and `lint:skip-reasons` store no pass in the task cache, so they run on every fresh checkout; in the same checkout, mise skips them while their `sources` are unchanged. Each night on `main` they all run with no stored result; a release does not run them.
- **Only what a change affects:** `mise run --affected --tag check` asks each check by itself, where `--affected check` would always run them all.
- **Some checks of this repo's own files:** `mise run check:<name>` runs one, `mise run 'check:{format,web-docs}'` several, and `MISE_TASK_SKIP=check:<name> mise run check` all but one.
- **A passed script test is replayed,** where it is a [file task](test-writing-guide.md#test-files-as-tasks) and nothing it reads has changed: on a workstation, in the hook, and in CI, where `actions/cache` keeps the results and a pull request reads what its base branch stored. `tests:develop-platform:traced` is not cached, because its tests run `strace` themselves. Each night on `main`, and in the release workflow before anything is published, every script test runs with no stored result (`gh workflow run check.yaml --ref <branch>` by hand).
- **The adopter's update,** from the oldest supported release to the change, as the part `journey` of `check` in CI, and by hand. A pass is replayed until a file it reads changes or a release is published. Each night on `main`, and in the release workflow, it runs with no stored result: [update-journey.md](update-journey.md).
- **A passed unit test is replayed** the same way: one task for each area (`mise-tasks/unit/`), Go's modules and the host plugins, with its line coverage. An area below its minimum in [scripts/coverage-minimums](../../scripts/coverage-minimums) fails, and the job summary of `check` has a table of every area.
- **The CLI's integration tests** are suites of their own ([what goes in one](test-writing-guide.md#unit-or-integration-in-the-cli)): cluster signals and the ingest (`cli/tests/ingest/`, the task `integration:signals-ingest`), `autark8s host remove` (`cli/tests/hostremove/`, `integration:host-remove`) and `autark8s update` (`cli/tests/update/`, `integration:update`). They are replayed the same way, and in CI each is a job of its own in `check`. Their line coverage of the CLI's packages has no minimum, and no unit test figure counts them.
- **Every Go test of the CLI also runs under Go's race detector each night,** in the task `unit:cli-race`, a job of its own in `check`. No pull request waits for it. A race is in the night's issue, with its packages and the detector's report.
- **A pull request has one comment about coverage,** edited on each push, with two reports:
  - **Unit tests:** every area's figure, from its unit tests alone, against the branch it is merged into, with the packages that changed and each area's packages folded. For Go, a line counts when any unit test of the module ran it, one of another package too.
  - **The CLI's integration tests:** each suite in `cli/tests/` with a task in `mise-tasks/integration/`, run alone, and every suite together, where a line is covered when any suite ran it. A suite's figure counts the CLI's packages (`go test -coverpkg`) except the programs (`main` packages) and the test helpers that the suite doesn't use, so totals differ between suites. The CLI's unit figure counts those too. A line is covered only when it ran in the test's own process, not in an `autark8s` that a test built and started.

  It is red for an area below its minimum or without figures, and yellow for a drop of more than 0.5 points, or the third figure of the area's line in [scripts/coverage-minimums](../../scripts/coverage-minimums). The `coverage-comment` job of `ci` writes it ([scripts/coverage-report](../../scripts/coverage-report)) from the LCOV files that `check` stores, and that branch's are those of its own `check` run, or of the nearest earlier commit that has them ([scripts/coverage-base](../../scripts/coverage-base)). A rerun of an older push posts nothing ([scripts/coverage-post](../../scripts/coverage-post)). A fork's pull request has it in that job's summary alone.

- **On a schedule:** the host upgrade from the last release, nightly; the jump into the newest AlmaLinux installer (`install-vm.yaml`, its `jump` scenario only), nightly; the scans of images (`images.yaml` and `scan-cluster-images`, which is schedule-only) and Go modules (`scan-go.yaml`), daily; the `macos` job, daily; and CodeQL, weekly. No pull request waits for them. A scheduled run that does not pass opens an issue, and the next one that passes closes it (`scheduled-run-issue.yaml`).
- **On macOS:** the `macos` job ([its workflow](../../.github/workflows/macos.yaml)) does on a Mac what an adopter does there: the CLI built for macOS, on a sample project with the tools it pins, runs `doctor`, `check`, decrypting to the RAM disk, a dry run of each host playbook as far as a connection that reaches no host, and Tab completion in zsh. It also runs the Go tests of the CLI's packages with code for macOS, which the workflow lists. It runs daily on `main` and by hand, and a release waits for it ([release-flow.md](release-flow.md#3-the-gate)). Pull requests only check that the CLI builds and vets for macOS (`lint:go`).
- **Contributor scripts on a Mac are best effort:** no job runs this repository's tasks, checks or script tests there, and a fault is fixed when somebody reports it.
- **On a release tag:** the gate in [release-flow.md](release-flow.md#3-the-gate).

### The kind tests

A component's kind test runs it from our own manifests in a throwaway cluster, with a sample project's config, and has it do its job once. It catches what no check that reads files can, such as a new version that refuses our config while every pod is healthy.

- **One task for each component,** in [mise-tasks/kind/](../../mise-tasks/kind/): `mise run kind:mimir`. It needs docker, takes minutes, and removes its cluster and containers when it ends.
- **What each cluster has:** Cilium with the platform's values, the platform's network policies, and Flux's source and helm controllers ([tests/kind/lib.sh](../../tests/kind/lib.sh)).
- **A pass is stored,** so a change runs only the components whose sources it touches.
- **In CI** one job of `check` runs them all, on pull requests, on `main` and at night ([scripts/kind-tests](../../scripts/kind-tests)). The pre-push hook and `mise run test` leave them out.
- **Three run side by side,** then each test tagged `alone` by itself.
- **Pods reserve next to nothing** ([tests/kind/requests-policy.yaml](../../tests/kind/requests-policy.yaml)), so one node holds a component as a cluster sizes it.
- **Every component in `kubernetes/` has one or is left out** for a reason, in [tests/kind/left-out](../../tests/kind/left-out): the `kind-components` check.

## 3. What the tests can't show

Nothing in CI reaches a real host or cluster: a change to what one runs is trusted only after a real run, as [live-proofs.md](live-proofs.md) says.

- **What a mocked provider or a stubbed tool does.** A mock or a stub shows the shape of a change, not what the real provider, kernel or tool does with it: a libvirt attribute's canonical form, a firewall rule against real packets. The real thing runs only in the live and VM tests above.
- **What a kind test leaves out:** an upgrade with data in place, a certificate authority outside the cluster, what kind forces: its own node image instead of Talos, and four of Cilium's settings; and whether the pods' reservations fit a cluster's nodes. Mimir's test makes its own Secrets, so a key missing from a project's secret file passes. It leaves out the gateway objects, the certificates and the other stores, and builds the manifests itself in place of Flux's wiring in `kubernetes/cluster`.
- **What a kubeconfig from a lost control plane's cluster can do.** `kubeconfig-containers` shows that real Talos takes `127.0.0.1` as the control plane that took the connection, that `cluster kubeconfig` gets a kubeconfig through the proxy's config with the first one gone, and that the request without `--nodes 127.0.0.1` fails. Only [`tests/e2e/run lost3`](dev-platform-tests.md#the-lost3-stage) shows:
  - that the kubeconfig works, as `kubectl get nodes` answers;
  - that etcd keeps quorum and the lost control plane can be replaced;
  - Talos on a VM, with its firewall and the platform's machine config, not `talosctl gen config`'s;
  - the proxy as a host runs it, with its package and SELinux, its failover between hosts, and real DNS.
- **`talos-backup` inside a cluster.** `snapshot-containers` runs it beside one control plane. It shows no job, network policy or Talos ServiceAccount, no snapshot of several control planes, and no Cilium settings in a snapshot.
- **What an upgrade does to a real cluster.** `upgrade-containers` shows every component on the new version, on `talosctl gen config`'s flannel and kube-proxy. It shows no workload, pod or Service network, no Cilium, no interrupted or refused upgrade, and no `cluster sync`. [`tests/e2e/run upgrade`](dev-platform-tests.md#the-upgrade-stage) runs on VMs, by hand.
- **The manifests on a cluster.** The checks build and validate every overlay a fixture cluster lists, and run none of them in CI but those the [kind tests](#the-kind-tests) install. By hand, `tests/e2e/run cluster` applies the small cluster's platform manifests through Flux on Talos VMs, and the ADI bridge's live test applies its own in kind.
- **A wipe of real drives.** The VM test reads a wiped disk from outside. What a real SSD keeps in spare cells, a hard disk's hours, and a server that doesn't power off are shown nowhere.
- **A real server's install.** The install VM test is the only real run of the install's jump, install and reboot. A server's firmware, its rescue system and its network are proven only on a real server.
  - The BIOS scenarios install on virtio drives, so no install that runs on BIOS has an NVMe drive. A host installed with UEFI on NVMe drives is started with BIOS.
  - Whether a real server's UEFI finds `EFI/BOOT/BOOTX64.EFI`, which a host installed with BIOS relies on at its first start with UEFI, and Secure Boot.
  - An install over a running host is shown on a UEFI mirror only.
  - A test mirror has two drives, and an unencrypted root is installed nowhere.
  - A member of `/boot`'s array that the install adds back is shown on BIOS, where the test takes it out while the packages install. A member of the root's or the EFI partition's array, and an install that refuses, are run on stubs only.
  - Stubs and scenarios cover the install's refusals and a run on several hosts.
- **A real host's setup.** The host VM test runs the network and storage roles on one host file, with QEMU's drives and network card. It doesn't show a second kernel or a boot after a package update. Only a real host shows:
  - a change to a drive in use on SATA. `tests/host-vm/run in-use` shows one on NVMe, in CI;
  - whether `sgdisk` keeps GRUB's boot code ([host-boot-and-unlock.md](../troubleshooting/host-boot-and-unlock.md));
  - adding a kept volume group's PV to the LVM devices file when it is missing there;
  - the boot order with an unencrypted volume group.
- **An interrupted `pvmove`.** Only a stub has run the step that finishes one. In a VM, LVM finishes a move whose data is all copied as soon as the role activates the volume groups, so the step needs a move still copying when the role reads the drives.
- **A drive replacement.** The host VM test takes a drive out with `host replace-drive`, cuts the power while the root is copied back, and starts the host from each drive, on BIOS and on UEFI. It fills the drive that was taken out, not one with a new id. No test runs [the steps by hand](../procedures/replace-a-mirrored-drive-by-hand.md), a host that `installimage` installed, a used drive with a volume group of its own, places that can't be read or a drive that never answers: those ran by hand in VMs. No run covers a real drive that answers slowly, or SATA on UEFI.
- **A mirrored host in other states.** No test or run covers:
  - a UEFI host on real firmware after its install;
  - a volume group's array with a drive absent at boot. It waits 90 seconds in `crypttab`, past mdadm's 30-second last resort; one VM run showed this, and no test does. The install VM test boots a mirrored system from each of its drives alone;
  - a kernel update on a mirrored host;
  - a system array of three or more drives;
  - a drive the provider swapped for a new id.
- **The planner's mirrored states against real tool output.** Its unit tests build the tools' output in the test, and one capture comes from a real host, just installed. No real output backs a system drive present and blank, a failing drive that still answers ([host-storage.md](../troubleshooting/host-storage.md)), or a recovering array.
- **Shell completion outside Linux with an activated shell and a local CLI.** `completion-container` symlinks a locally built CLI into mise's install path inside a Linux container, so it does not cover macOS, shims, a real release downloaded by mise, or a `--checkout` dev project. The `macos` job presses Tab in zsh with a CLI on `PATH`, not one mise installed ([the-project-model.md](../../design/the-project-model.md#mise-delivers-it)).
- **The host playbooks past their first connection, from a Mac.** The `macos` job's dry runs end where they would reach the host.
- **Anything a contributor runs on a Mac:** the tasks, this repository's checks and the script tests.
- **What the trace of a cached test can't see:** what a container reads through its daemon, a repository folder mounted into a container at another path, a file it only finds present and never opens, and what the environment, the network or the time change. On macOS the list of files is used and not checked. The nightly run covers these.

## 4. Traps across files

- **`gitleaks` and `sops-encrypted` depend on each other.** `gitleaks` skips `*.sops.yaml` but not the `.sops.yaml` creation rules file (`cli/internal/project/starter/gitleaks.toml`, which this repo's `.gitleaks.toml` extends). Skipping those files is safe only because `sops-encrypted` fails on any value SOPS should have encrypted. Don't loosen one without the other.
- **A change that narrows the core network policies,** or turns on enforcement, must reach a cluster after every allow it needs. Every check passes either way ([bootstrap.md](../../design/bootstrap.md)).
- **A change to the fixture project's topology** fails the module tests that name its old shape: they plan the fixture's clusters. Update those runs in the same change.
