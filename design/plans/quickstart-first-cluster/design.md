# Design

Status: approved 2026-12-22

The [outline](outline.md) says what is wanted. The page is fixed first, because a release's docs are built from its tag; the CLI's defaults follow in a patch, and take the added steps off the page again.

## 1. The v0.2 quickstart works as written

- **Outcome:** the page's own commands lead to a synced cluster with v0.2.0 as it is.
- **Holds:** the worker pool as a step; Alloy's writer and its credential as a step; "More than one server"; the real memory minimum.
- **Shown by:** the page followed on the dev platform, once with one server and once with two.
- **Watch:** nothing in the CLI changes here. A step the run needs and the page lacks is a finding, not something to work around.

## 2. `cluster add` writes a cluster that syncs

- **Outcome:** a cluster made by `cluster add` and bootstrapped without further edits has every Flux layer Ready.
- **Holds:** a worker pool; `infra:alloy:write-remote` with a generated credential; the quickstart without the two steps iteration 1 added.
- **Shown by:** the same run, with the shorter page.
- **Watch:** the observability cluster takes `write-local`, never both. With several hosts, which one gets the worker.

## 3. The quickstart is run again before each release

- **Outcome:** a quickstart that stops working is seen before the tag.
- **Holds:** an end-to-end stage that starts from `init` and `cluster add`, not from a fixture project, and its line in the release runbook.
- **Shown by:** the stage passing, and failing when a step is broken on purpose.
- **Watch:** the fixture of the `cluster` stage has a worker and a writer already, which is why it never met either bug.
