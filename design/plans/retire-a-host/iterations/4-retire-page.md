# Iteration 4: the retire page

Status: approved 2026-12-25, with the changes the maintainer asked for the same day

## Outcome

An operator retires a host by following `docs/runbooks/retire-a-host.md` from top to bottom. Afterwards the host holds none of their data, no cluster and no file of the project names it, and it is cancelled at its provider.

## The page

Six steps for any provider, light to read ([the guide](../../../../docs/contributing/documentation-guide.md#10-a-page-is-light-to-read)).

1. Move or remove its VMs: links to the two pages that do it.
2. Take it out of each cluster: links to the page. Its last step, `host configure`, is skipped for a host about to be wiped.
3. Take it off its vSwitch, only for a host that is on one.
4. Wipe it: `autark8s host wipe <host>`, read, then the same with `--apply`.
5. Remove its files from the project.
6. Cancel the server through its provider. Each admin forgets its key.

A note at the end says that `HostSilent` fires when the host stops and ends within a day.

## The scenarios

**1. The order holds.**

- **Given** a reader who starts at step 1
- **When** they follow the steps in order
- **Then** no step needs something that an earlier one removed. The host file goes only after the wipe.
- **Test: review.**

**2. A host in use is not wiped by someone who follows the page.**

- **Given** a host that still runs a VM, or that a cluster still lists
- **When** the reader comes to the wipe
- **Then** the page has them see both, and sends them back before anything stops.
- **Test: review.**

**3. The wrong server is not wiped.**

- **Given** the preview of the wipe
- **When** it names another server or drives than the reader means to erase, or refuses
- **Then** the page says to stop, before the command with `--apply`.
- **Test: review.** The refusal itself is iteration 3's.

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

- **The wipe needs the host file,** which every `autark8s host` command does (`cli/autark8s/cmd/host/play.go`, `checkHosts`). That is why the file goes after the wipe.
- **The vSwitch comes before the cancellation.** `autark8s hetzner vswitch sync` refuses while a listed host's server is cancelled (`cli/internal/hetzner/vswitch_sync.go:88-90`). It also removes every server that no cluster of the vSwitch lists, so the reader reads its preview first.
- **`HostSilent`** fires three minutes after a host stops reporting and looks back one day (`cli/internal/component/starters/lgtm-monitoring/hosts/host.yaml`).

## What no run here shows

- **The vSwitch at Hetzner, and a cancellation.** The reporter of #184 did both once.
