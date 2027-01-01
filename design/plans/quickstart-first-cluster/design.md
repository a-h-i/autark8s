# Design

Status: approved 2026-12-22

The [outline](outline.md) says what is wanted.

## 2. `cluster add` writes a cluster that syncs

- **Outcome:** a cluster made by `cluster add` and bootstrapped without further edits has every Flux layer Ready.
- **Holds:** a worker pool in what `cluster add` writes; the quickstart, [the runbook](../../../docs/runbooks/create-a-cluster.md) and the `init` stage without the step it replaces.
- **Shown by:** the `init` stage, which no longer adds a worker itself.
- **Watch:** with several hosts, which one gets the worker.

## 3. The quickstart is run again before each release

- **Outcome:** a quickstart that stops working is seen before the tag.
- **There already:** [the `init` stage](../../../docs/contributing/dev-platform-tests.md#the-init-stage), which starts from `init`, `host add` and `cluster add`, and fails when a step is broken on purpose.
- **Holds:** its line in [the release runbook](../../../docs/contributing/cut-a-release.md).
- **Shown by:** a release that ran it.
- **Watch:** with a cluster at hand, cordon its worker and see what a bootstrap leaves behind when its wait for the Flux Operator times out, or is stopped with Ctrl-C, and whether the next one recovers.

## A warning when a server can't run VMs

A change of its own, which holds neither iteration: `host install` and `host add --read-hardware` warn when the server reports no hardware virtualization. It never refuses: Linux hides `vmx` when the BIOS left it unlocked and the kernel was built without KVM for Intel (`arch/x86/kernel/cpu/feat_ctl.c`, 6.12), as a rescue system's may be. `--apply` answers it, like the install's other warnings.
