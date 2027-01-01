# Outline

Status: approved 2026-12-22

**Problem:** `cluster add` writes a cluster with no worker, which never syncs, so the quickstart has the reader add one by hand ([findings](findings.md)). And no step of a release runs the page again, so nobody sees it when it stops working.

**Outcome:** someone with one server follows the page literally and gets a cluster of one control plane and one worker with every Flux layer Ready. Someone with more servers gets a page of their own, linked from the quickstart. It is a scenario to try, not a production setup.

**How we will know:** the page's commands, run in order on the dev platform, end with every layer Ready, before each release. No adopter reports a first cluster that does not sync because it has no worker.

**Out of scope:** a cleaner split of settings and generated files, suggested on #639; running the quickstart in CI; the website.
