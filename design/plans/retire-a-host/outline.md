# Retiring a host: outline

Status: approved 2026-12-24

- **Wanted:** `docs/runbooks/retire-a-host.md` has steps. Today it has none.
- **Why:** an adopter retired a host with no page to follow and reported what the run needed ([#184](https://github.com/a-h-i/autark8s/issues/184)). The move page ends on "keep the old host running" because nothing says how a host leaves.
- **How we will know:** a stage on the dev platform removes a worker and its host from a cluster, and the next `cluster sync` plans nothing.
- **The source:** the reporter's text of 2026-12-23 on #184, written from one run at Hetzner, with each step that did not run marked untested.

## Limits

- The page is light to read: a checklist, no prerequisites section, as [the runbook writing guide](../../../docs/contributing/runbook-writing-guide.md) says.
- A host that no longer answers is [#378](https://github.com/a-h-i/autark8s/issues/378): the page stops and links it.
- No new command. [#379](https://github.com/a-h-i/autark8s/issues/379) stays its own issue.
- The provider's side (vSwitches, rescue, wipe, cancelling) cannot be run on the dev platform. The page says it was run once, at Hetzner, by an adopter.
