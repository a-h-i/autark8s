# Design

Status: draft

The problem is in [#1171](https://github.com/a-h-i/autark8s/issues/1171). Why it is built this way is in [decisions.md](decisions.md), and what was run in [findings.md](findings.md).

## Goals

- A VM that a sync gives a new system disk boots from an ISO with the config of that sync.
- A sync never uploads an ISO that was built from another config. When the right one is missing, it fails and names the way out.
- A changed machine config, or a wiped build folder, still plans nothing for a VM and its ISO.

## The change

Both parts are in `tofu/modules/talos-vm/iso.tf`:

1. **The upload follows the build.** `libvirt_volume.config_iso` gets `replace_triggered_by = [terraform_data.config_iso]`. The build already follows the system disk, so a new disk now brings a new ISO all the way to the host.
2. **An ISO's folder is named after its config.** The build writes to `<build_dir>/<vm>/<sha256 of the machine config>/config.iso`, and the upload reads from there. An upload finds the ISO of the config it was planned with, or none. `build-iso.sh` does not change.

What an upload without a build then does, where today it takes whatever file is there:

| The build folder                          | Today                                | Then                               |
| ----------------------------------------- | ------------------------------------ | ---------------------------------- |
| Still holds the ISO of the current config | uploads it                           | uploads it                         |
| Holds an ISO of an older config           | uploads the old one, reports success | fails: `no such file or directory` |
| Was wiped                                 | fails: `no such file or directory`   | the same                           |

So a sync that stopped before the upload **is** repaired by running it again, as long as the folder is still there and the config has not changed. Otherwise it fails each time, and the way out is one command, the one in the module's README:

```sh
autark8s cluster tofu <cluster> -- apply -replace='module.host["<host>"].module.vm["<vm>"].terraform_data.config_iso'
```

## An adopter who upgrades

- **A sync after the upgrade changes nothing:** no VM restarts and no ISO is made again. Run with the real provider ([findings](findings.md#the-upgrade)).
- **An ISO that is old today stays old** until its VM gets a new disk. It is then made again in the same sync.
- **When a system disk is replaced,** sync's list of replaced volumes also names the VM's config ISO. The list has a text for it already (`cli/internal/tofu/volumes.go`).
- **A sync that had stopped before the upload** does not find its file after the upgrade, since the folder has another name. It fails and takes the way out above.
- **There is nothing else to do,** and each iteration has its `Fixed` note.

## Iterations

Each is one pull request. The second depends on [question 1](questions.md), and the first does not.

### 1. A sync never gives a VM an old ISO

- **Outcome:** a VM whose system disk a sync makes again comes up on the config the project states now, and an ISO of an older config is never uploaded.
- **Holds:** the two parts above, the module's README and a `Fixed` note, area `cluster`.
- **Shown by a module test with the mocked provider,** three applies in one file ([tried](findings.md#the-module-test)): the VM is made; a changed config leaves the ISO's volume alone; a new system disk uploads the file that was built from the current config. Today's module fails it, and so does the module with the second part only.
- **Proven live by one run** ([question 2](questions.md)): one control plane VM from the module on `barn`, set up as in the spike on #1171. Install v1, apply v2, then change only `storage_pool`. The result that counts: the node runs v2 after its install. The spike saw v1 there.
- **Watch:**
  - The test applies, so it runs `build-iso.sh`, which needs `xorriso`. CI's `check` job has none, and `tofu test` can't skip. So a script test runs it, from a folder that the `tofu-test` check does not read, with a stub `xorriso`: what the ISO holds is not its subject.
  - The mocked provider gives both system disks one ID, so the test has to set another for the second (`override_resource`).
  - The README's "A rebuilt VM gets a fresh ISO" becomes true. "Known gaps" gains the cases under [What stays possible](#what-stays-possible).

### 2. A sync that can't find its ISO names the way out

- **Outcome:** an adopter whose stopped sync can't be repaired by running it again gets the command from sync, not from a module's README.
- **Holds:** when the apply fails and its plan uploaded an ISO it did not build, `cluster sync` prints one line with the command above for each such VM. It plans once, as today. A `Fixed` note, area `cli`.
- **Shown by a unit test of sync:** a failed apply of such a plan prints the command with that VM's address; a failed apply of any other plan does not. The plan's JSON is taken from a real `tofu show -json`.
- **`Proven live: no`:** what is new is a line our own code prints. That `-replace` on this address then builds and uploads was run on the real provider, with `tofu` directly.
- **Watch:** the apply can have failed for another reason, so the line says when the command is the answer: the error names a missing `config.iso`. An upload that is replaced, not created, counts too.

## What stays possible

- **`talosctl reset` that wipes STATE:** the node reads the ISO of its last install and can stay on that config. No sync gave it a new disk, so nothing here sees it. [Question 3](questions.md) is about this. That a plan does not show it is [#1180](https://github.com/a-h-i/autark8s/issues/1180).
- **A system disk deleted on the host under a running VM:** the sync makes the disk and the ISO again but does not restart the VM. If the config changes before the VM is next started, it installs the config of that sync. A VM that is off is started by the same sync and is right.
- **A volume left on the host and not in the state:** each retry then fails, and says that the volume exists. A sync killed during the upload (about 400 KB) can leave one, and so can a lost connection: the provider deletes the volume after a failed upload, but only if libvirt still answers (by reading, `volume_resource.go:326-353`, v0.9.9). The way out is to delete that volume on the host and sync again. The README says so, and nothing is built for it.

## Calls made without the maintainer

1. The ISO of an older build stays in the build folder until the folder goes, about 400 KB each. Today the next build overwrites it. The folder is in memory and readable by its owner only.
2. A missing ISO is made again, though a node that has installed does not need it: libvirt does not start a VM whose ISO volume is gone.
3. The VM is not replaced together with its system disk ([why](decisions.md#the-vm-is-not-replaced-with-its-disk)).
4. Both iterations fit a v0.2 patch, and either can ship first: neither changes a name, a setting or a running cluster.

## Left to the builder

The text of the line sync prints, and whether the module test is a file of its own.
