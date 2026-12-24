# Findings

What was run for this plan on 2026-12-24, on `barn`. The spike's findings are [on #1171](https://github.com/a-h-i/autark8s/issues/1171#issuecomment-8015156682).

**Setup:** the `talos-vm` module at 4f9c4ab6 in a scratch root, OpenTofu 1.13.12, the real libvirt provider 0.9.9 and system libvirt, three directory pools and one VM of 256 MiB. The VM had an empty volume as its Talos ISO, so **no Talos ran:** the runs show what OpenTofu, the provider and libvirt do. The shutdown timeouts were cut from 300 to 5 seconds. The configs were the texts `v1`, `v2` and so on, read back from the uploaded ISO. "Fixed" is the module with the first part of the design only.

## The upgrade

A VM made by today's module, then planned with the fixed one: `No changes`. The same with the build folder wiped, and with a new build folder and a changed config.

## The system disk is made again

| Case                                                  | Module | The ISO after the apply        | The VM                                                                                 |
| ----------------------------------------------------- | ------ | ------------------------------ | -------------------------------------------------------------------------------------- |
| Another `storage_pool`, config v1 to v2               | today  | v1, and then `No changes`      | restarted                                                                              |
| Another `storage_pool`, config v2 to v3, folder wiped | fixed  | v3, and then `No changes`      | restarted after the upload                                                             |
| Disk deleted on the host, VM running                  | fixed  | the config of that sync        | not restarted. A later config change planned nothing, so the ISO is then one behind it |
| Disk deleted on the host, VM off                      | fixed  | current, and then `No changes` | started after the upload                                                               |

The old ISO volume was deleted while the running VM had it attached, with no error.

## The volume is gone

With the ISO's volume deleted on the host:

- **The folder is wiped:** `Failed to Open URL ... no such file or directory`, on each retry.
- **The folder still holds the file of an earlier build,** v6, and the config is v7: the apply succeeded and uploaded **v6**. #1171 does not name this case.
- **The plan's JSON** has `create` for `libvirt_volume.config_iso` and `no-op` for `terraform_data.config_iso`.
- **With `-replace` on the build:** 2 to add, 1 to destroy, the VM not touched. The ISO held v7, and the next plan was empty.
- **A volume that is on the host and not in the state:** each apply fails with `storage volume 'p1171-vm-config.iso' exists`.

- **`-replace` with an address that does not exist** gives no error and no warning, and plans as if it were not there (scratch root).

## An old file in the folder

A second round with the same setup, on two copies of the module. Both have the upload follow the build. One removes the file once the volume is created, with a provisioner on the volume. The other names the folder after the config's hash.

| Case                                                                         | File removed                 | Folder named by the hash             |
| ---------------------------------------------------------------------------- | ---------------------------- | ------------------------------------ |
| Upgrade from today's module: plain, with a new config, with the folder wiped | `No changes` each time       | `No changes` each time               |
| New system disk, config v2                                                   | v2, then `No changes`        | v2, then `No changes`                |
| Volume gone, folder and config as they were                                  | fails, no file               | uploads v2                           |
| Upload failed after a build with v6, next sync with v7                       | uploads **v6**, says success | fails, no file                       |
| Upload failed after a build with v6, next sync with v6                       | uploads v6                   | uploads v6                           |
| Volume gone, folder wiped                                                    | not run                      | fails, then `-replace` made it right |

The upload was made to fail by stopping the ISO's pool. **The error,** as an adopter sees it:

```text
Error: Failed to Open URL

  with module.vm.libvirt_volume.config_iso,

Could not open URL for upload: failed to stat file: stat
<build_dir>/p1171-vm/<hash>/config.iso:
no such file or directory
```

## A VM whose first start failed

A third round on the real provider, with two VMs from the module with the first two parts of the design:

- **The start failed:** config v1 and a bridge that does not exist gave `Failed to Start Domain` for both. The state then had the system disk, the build and the ISO volume of each, and no domain. The host had no VM.
- **The next sync,** with v2 and the right bridge, planned the two domains only. Both VMs ran with an ISO that held **v1**.
- **With `-replace` on both builds, in one plan,** and the domains again missing from the host and the state: both ISOs held the current config, both VMs ran, and the next plan was empty.
- **Two VMs without their ISO volume and with the folder wiped:** `-replace` for the first repaired it, and the apply ended with the second's `Failed to Open URL`. The same for the second then passed.
- **`-replace` for a VM that is no longer in the configuration** is ignored: the plan destroys the VM as it would without it.

The build was in the state and the folder wiped in the second round too: one plan with `-replace` built and uploaded ([above](#an-old-file-in-the-folder)).

## A trigger on the file

A scratch root with `terraform_data` only: a build that follows `fileexists` of its own file, and an upload that follows the build.

- After the first apply, the next plan had changes: 2 to add, 1 to change, 2 to destroy. The one after was empty.
- After the folder was wiped, the next two plans each had the same changes again.

So a "rebuild when the file is missing" does break "a wiped folder must cause no diff". The change is seen twice per logout, not on every sync.

## A domain that follows its disk

With `replace_triggered_by = [terraform_data.system_disk]` on the domain, and the disk deleted under the running VM: `Timeout Waiting for Domain Shutdown`, and the VM kept running. This guest never answers a shutdown, and the timeout was 5 seconds.

## The module test

Tried with `mock_provider "libvirt"` and three `run` blocks that apply:

- **What it asserts:** `libvirt_volume.config_iso.create.content.url`. `create` is under `ignore_changes`, so it keeps the hash of the first run's config until the volume is made again, and then has the current one. The last run also asserts that the file is there. No output is needed for the test.
- **A new system disk** is made by changing the VM's role, which moves the disk to the other resource.
- **Results,** with a stub `xorriso`: the design passes all three. Today's module fails the last two, and the module with the hash only fails the new disk. In the first round, a volume that is always made again failed the changed config.
- **It writes to `build_dir`,** also with the build overridden: the provisioner runs, and without `xorriso` on `PATH` the first apply fails. CI's `check` job does not install it (`.github/workflows/check.yaml`), so the tests in `mise-tasks/tests/manage-clusters/build-iso` skip there.
- **A relative `build_dir`,** such as `.terraform/build`, works, and git ignores it.

## OpenTofu has no actions

The 1.13.12 binary does not contain the word `action_trigger`, the block that Terraform has for it.
