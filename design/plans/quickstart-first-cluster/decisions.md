# Decisions

### The page before the CLI

- **Decided (maintainer, 2026-12-22):** iteration 1 goes in before the v0.2.0 tag; #639, #418 and #149 come as patches and do not block it.
- **Why:** the docs of a release are built from its tag.

### The smallest cluster

- **Decided (maintainer, 2026-12-22):** one control plane and one worker.
- **Rejected:** one control plane that takes workloads: control planes stay free of them.

### The writer `cluster add` gives a cluster

- **Decided (maintainer, 2026-12-22):** `write-remote`, with a generated credential.
- **Why:** the quickstart already has hosts and clusters send to an ingest that is built later.
- **Rejected:** no Alloy until a writer is chosen: new clusters would have no telemetry by default. Reopen when Alloy does not stay Ready without an ingest to reach.

### What closes #149

- **Decided (maintainer, 2026-12-22):** a run started by hand before each release.
- **Rejected:** a CI job: [the dev platform is not for CI](../../dev-platform.md#1-what-it-is-for).

### The quickstart is a scenario to try

- **Decided (maintainer, 2026-12-22):** the page gives only the facts a step needs, with a few links at the end. Several servers have a page of their own. It does not lead to a production database or app: guides for that come later, apart from the runbooks, which are for everyday operation. What to call them is open.
- **Why:** a page full of links and detail says that autark8s is hard to run, which it is not.
- **Rejected:** a DNS provider in the first run. It needs a driver, its pin and credentials; one record made by hand is enough for the API's name.

### What goes into v0.2.0

- **Decided (maintainer, 2026-12-22):** polish that is small and needs no long verification goes in before the tag: the quickstart, its review, the dev platform page, the runbooks' wording. New functionality, or a change to a system that has to be verified, is a patch with its own scope.
- **Why:** v0.2.0 is the release autark8s is presented with.
