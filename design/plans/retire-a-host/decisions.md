# Retiring a host: decisions

## The page

### We write the page, from the reporter's text

- **Decided (Ahmed, 2026-12-24):** this project opens the pull request for `retire-a-host.md`; the reporter has none open.
- **Why:** the text is about 2,500 words in 13 steps, far from a light page, and the parts it marks untested need the dev platform.
- **Rejected:** waiting for the reporter's pull request and cutting it in review. Slower, and they have not opened one.

### The wipe is a command of ours, not the provider's steps

- **Decided (Ahmed, 2026-12-25):** `autark8s host wipe` erases a host's drives. The page names no provider for the wipe or the cancellation. This replaces the decision of 2026-12-24 to keep the reporter's steps at Hetzner.
- **Why:** hosts run at any provider, and the install already jumps from a running Linux into memory and erases the drives from there.
- **Rejected:** wiping from the installed system, which can't erase the drive it runs from. The provider's rescue system as the only way: not every provider has one.

### The wipe ends with the server powered off

- **Decided (Ahmed, 2026-12-25):** nothing is installed after the wipe. Later releases may improve on it.
- **Rejected for now:** an empty AlmaLinux with the admins' SSH keys. More to build, and it leaves something of the operator's on the server.
- **Cost:** nobody can log in afterwards to look.

### The wipe asks nothing beyond `--apply`

- **Decided (Ahmed, 2026-12-25):** without `--apply` it previews, and with it it erases: no prompt and no further safety check.
- **Kept from the install,** because it is there: the check of the server's SSH key, and of what the jump needs.
- **Not kept (Ahmed, 2026-12-26):** the check of the drives against the host file. The server is given back, so everything on it goes, and a host with a dead drive can be wiped. A drive of the host file that is missing is named, and the command fails after erasing the others.

### Overwriting is the only method

- **Decided (Ahmed, 2026-12-26):** every drive is overwritten with zeros from start to end, for the fewest ways to fail. There is no discard, and no step for the LUKS keys: the headers go with the rest.
- **Cost:** time. A large hard disk takes hours, and an SSD no longer takes the short way.

### `HostSilent` gets a line, not a step

- **Decided (Ahmed, 2026-12-25):** the page says that the alert fires when the host stops and ends by itself within a day, and to silence it if it would page someone. The iteration that would have added and tried the silence is dropped.
- **Why:** the reporter let the alert fire and nothing was lost. A step of its own costs an iteration and makes the page longer.
- **Cost:** the page doesn't say how to add a silence.

## Volumes

### The `state rm` path is for releases before v0.2 only

- **Decided (lead, 2026-12-24):** the page gives `cluster sync`, which lists each volume a plan deletes and asks.
- **Why:** no volume carries `prevent_destroy` since v0.2, so the path in the first reply on #184 no longer applies at `main`.
