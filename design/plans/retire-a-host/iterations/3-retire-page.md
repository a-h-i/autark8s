# Iteration 3: the retire page

Status: approved 2026-12-25

## Outcome

An operator retires a host by following `docs/runbooks/retire-a-host.md` from top to bottom. Afterwards the host holds none of their data, no cluster and no file of the project names it, and it is cancelled at its provider.

## The page

Seven steps, light to read ([the guide](../../../../docs/contributing/documentation-guide.md#10-a-page-is-light-to-read)). The reporter's text on [#184](https://github.com/a-h-i/autark8s/issues/184) has 13 and is the source of the provider's side.

1. Move or remove its VMs: links to the two pages that do it.
2. Take it out of each cluster: links to the page. Its last step, `host configure`, is skipped for a host about to be wiped.
3. Take it off its vSwitches.
4. Write down its server number and its drives' serial numbers.
5. Start the rescue system and wipe the drives.
6. Remove its files from the project.
7. Cancel it.

## The scenarios

**1. The order holds.**

- **Given** a reader who starts at step 1
- **When** they follow the steps in order
- **Then** no step needs something that an earlier one removed. The host file goes only after the wipe.
- **Test: review.**

**2. A host in use is never reset.**

- **Given** a host that still runs a VM, or that a cluster still lists
- **When** the reader comes to the reset
- **Then** the page has them see both, and sends them back before anything stops.
- **Test: review.**

**3. The wrong drives are never wiped.**

- **Given** the rescue system is up
- **When** a drive's serial number is not one that was written down
- **Then** the page says to stop, before the first command that erases.
- **Test: review.**

**4. The project forgets the host.**

- **Given** a host that has left every cluster
- **When** the reader removes its host file and its host vars
- **Then** the project's checks pass, and a sync says that nothing changed.
- **Test: live,** at the end of the `worker` stage of `tests/e2e/run`, which leaves such a host switched off.

**5. A host that doesn't answer is a stop.**

- **Given** a dead host with a VM of a cluster still on it
- **When** the reader opens the page
- **Then** it says that the page doesn't cover this, and links [#378](https://github.com/a-h-i/autark8s/issues/378).
- **Test: review.**

## What the code does

- **The rescue command needs the host file.** It takes a name or an address, and either way asks for valid host records (`docs/cli/autark8s.md`, `autark8s hetzner host rescue`). That is why the file goes after the wipe.
- **The vSwitch comes before the cancellation.** `autark8s hetzner vswitch sync` refuses while a listed host's server is cancelled (`cli/internal/hetzner/vswitch_sync.go:88-90`). It also removes every server that no cluster of the vSwitch lists, so the reader reads its preview first.
- **`HostSilent`** fires three minutes after a host stops reporting and looks back one day (`cli/internal/component/starters/lgtm-monitoring/hosts/host.yaml`).

## What no run here shows

- **The vSwitch, the rescue system, the wipe and the cancellation.** The reporter ran them once, at Hetzner, partly with commands of releases before v0.2. The page says so in one line.
- **Another provider.** The page covers Hetzner, and says which steps are Hetzner's.
