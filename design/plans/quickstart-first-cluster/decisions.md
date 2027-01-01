# Decisions

### The smallest cluster

- **Decided (maintainer, 2026-12-22):** one control plane and one worker.
- **Rejected:** one control plane that takes workloads: control planes stay free of them.

### What closes #149

- **Decided (maintainer, 2026-12-22):** a run started by hand before each release.
- **Rejected:** a CI job: [the dev platform is not for CI](../../dev-platform.md#1-what-it-is-for).

### The quickstart is a scenario to try

- **Decided (maintainer, 2026-12-22):** the page gives only the facts a step needs, with a few links at the end. Several servers have a page of their own. It does not lead to a production database or app.
- **Why:** a page full of links and detail says that autark8s is hard to run, which it is not.
- **Rejected:** a DNS provider in the first run. It needs a driver, its pin and credentials; one record made by hand is enough for the API's name.
