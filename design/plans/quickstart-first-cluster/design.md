# Design

Status: approved 2026-12-22

The [outline](outline.md) says what is wanted. The page is fixed first, because a release's docs are built from its tag; the CLI's defaults follow in a patch, and take the added steps off the page again.

## 1. The v0.2 quickstart works as written

- **Outcome:** the page's own commands lead to a synced cluster with the CLI of v0.2.0, which has 1b's fix.
- **Holds:** the worker pool as a step; Alloy's writer and its credential as a step; "More than one server"; the real memory minimum.
- **Shown by:** the page followed on the dev platform, once with one server and once with two.
- **Watch:** no command changes here, only what `init` prints; the one CLI fix the page needs is 1b. A step the run needs and the page lacks is a finding, not something to work around.

## 1b. `cluster add` pins the release by digest

- **Outcome:** a new cluster passes the page's check and can be bootstrapped.
- **Holds:** the platform's Kubernetes release pinned by its verified digest, as the modules are.
- **Shown by:** `cluster add` against a published candidate.
- **Watch:** a mirror still needs `--digest`.

## 2. `cluster add` writes a cluster that syncs

- **Outcome:** a cluster made by `cluster add` and bootstrapped without further edits has every Flux layer Ready.
- **Holds:** a worker pool; the root's provider lock file; the quickstart without the steps these replace. Alloy's writer is derived from the project's ingest, as [the observability design](../../observability/observability.md#what-decides-a-clusters-alloy) describes.
- **Shown by:** the same run, with the shorter page.
- **Watch:** with several hosts, which one gets the worker.

## 3. The quickstart is run again before each release

- **Outcome:** a quickstart that stops working is seen before the tag.
- **Holds:** an end-to-end stage that starts from `init` and `cluster add`, not from a fixture project, and its line in the release runbook.
- **Shown by:** the stage passing, and failing when a step is broken on purpose.
- **Watch:** the fixture of the `cluster` stage has a worker and a writer already, which is why it never met either bug. With a cluster at hand, cordon its worker and see what a bootstrap leaves behind when its wait for the Flux Operator times out, or is stopped with Ctrl-C, and whether the next one recovers.

## Patches of their own

Each changes what adopters run, so each comes after v0.2.0 with its own scope and proof. None holds the iterations above.

- **`host add` generates the hosts' `alloy_ingest_password`** when the project has none, once the project states an ingest.
- **`host unlock` waits** until the system's own SSH answers, as `host reboot` does.
- **`host install` and `host add --read-hardware` warn** when the server reports no hardware virtualization. It never refuses: Linux hides `vmx` when the BIOS left it unlocked and the kernel was built without KVM for Intel (`arch/x86/kernel/cpu/feat_ctl.c`, 6.12), as a rescue system's may be. `--apply` answers it, like the install's other warnings.
- **The ingest learns the generated passwords.** Open: a project names the cluster of the ingest freely and the CLI doesn't track where starter apps such as `app:lgtm` are; the ingest may not be on a cluster of autark8s; `ingest-htpasswd` may hold writers outside the project. A new writer also needs its alerts and its place in Grafana's tenant list.
