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
- **Holds:** a worker pool; `infra:alloy:write-remote` with a generated credential; the root's provider lock file; the hosts' `alloy_ingest_password`, generated when the project has none; `host unlock` waiting until the system's own SSH answers, as `host reboot` does; a warning from `host install` and `host add --read-hardware` when the server reports no hardware virtualization; the quickstart without the steps these replace.
- **Shown by:** the same run, with the shorter page.
- **Watch:** the observability cluster takes `write-local`, never both. With several hosts, which one gets the worker. The virtualization check warns and never refuses: Linux hides `vmx` when the BIOS left it unlocked and the kernel was built without KVM for Intel (`arch/x86/kernel/cpu/feat_ctl.c`, 6.12), as a rescue system's may be. `--apply` answers it, like the install's other warnings.

## 3. The quickstart is run again before each release

- **Outcome:** a quickstart that stops working is seen before the tag.
- **Holds:** an end-to-end stage that starts from `init` and `cluster add`, not from a fixture project, and its line in the release runbook.
- **Shown by:** the stage passing, and failing when a step is broken on purpose.
- **Watch:** the fixture of the `cluster` stage has a worker and a writer already, which is why it never met either bug. With a cluster at hand, cordon its worker and see what a bootstrap leaves behind when its wait for the Flux Operator times out, or is stopped with Ctrl-C, and whether the next one recovers.

## 4. The ingest learns the generated passwords

Designed when it is reached.

- **Outcome:** a person who builds the observability cluster doesn't hash passwords by hand.
- **Open:**
  - Which cluster runs the ingest: a project names it freely, and the CLI doesn't track where `app:lgtm` and other starter apps are.
  - What to do when the ingest is not on a cluster of autark8s, where the CLI has no file to write.
  - How to keep the lines of writers outside the project in `ingest-htpasswd`.
- **Watch:** a new writer also needs its alerts and its place in Grafana's tenant list, so hashes alone don't finish the job.
