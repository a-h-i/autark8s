# Outline

Status: approved 2026-12-22

**Problem:** the quickstart, followed as written, ends in a cluster that never syncs. It calls Alloy's writer optional, and mentions a worker only in passing ([findings](findings.md)).

**Outcome:** someone with one server follows the page literally and gets a cluster of one control plane and one worker with every Flux layer Ready. Someone with more servers gets a page of their own, linked from the quickstart. It is a scenario to try, not a production setup.

**How we will know:** the page's commands, run in order on the dev platform, end with every layer Ready, before each release. After v0.2, no adopter reports a first cluster that does not sync for either cause.

**Out of scope:** a cleaner split of settings and generated files, suggested on #639; running the quickstart in CI; the website.
