# Retiring a host: decisions

## The page

### We write the page, from the reporter's text

- **Decided (Ahmed, 2026-12-24):** this project opens the pull request for `retire-a-host.md`; the reporter has none open.
- **Why:** the text is about 2,500 words in 13 steps, far from a light page, and the parts it marks untested need the dev platform.
- **Rejected:** waiting for the reporter's pull request and cutting it in review. Slower, and they have not opened one.

### The wipe is kept on the reporter's word

- **Decided (Ahmed, 2026-12-24, with the plan):** the provider's steps stay on the page, labelled as run once at Hetzner.
- **Why:** the run happened, and its gate on the disks' identity is careful. Nothing here can run a rescue system.
- **Rejected:** leaving them as "not covered" until someone runs them with the page open.

### `HostSilent` gets a line, not a step

- **Decided (Ahmed, 2026-12-25):** the page says that the alert fires when the host stops and ends by itself within a day, and to silence it if it would page someone. The iteration that would have added and tried the silence is dropped.
- **Why:** the reporter let the alert fire and nothing was lost. A step of its own costs an iteration and makes the page longer.
- **Cost:** the page doesn't say how to add a silence.

## Volumes

### The `state rm` path is for releases before v0.2 only

- **Decided (lead, 2026-12-24):** the page gives `cluster sync`, which lists each volume a plan deletes and asks.
- **Why:** no volume carries `prevent_destroy` since v0.2, so the path in the first reply on #184 no longer applies at `main`.
