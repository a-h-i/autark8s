# Findings

What was run for this plan on 2026-12-24, on `barn`. The spike's findings are [on #1171](https://github.com/a-h-i/autark8s/issues/1171#issuecomment-8015156682).

**Setup:** the `talos-vm` module at 4f9c4ab6 in a scratch root, OpenTofu 1.13.12, the real libvirt provider 0.9.9 and system libvirt, three directory pools and one VM of 256 MiB. The VM had an empty volume as its Talos ISO, so **no Talos ran:** the runs show what OpenTofu, the provider and libvirt do. The shutdown timeouts were cut from 300 to 5 seconds. The configs were the texts `v1`, `v2` and so on, read back from the uploaded ISO. "Fixed" is the module with the second rule of the design.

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

## The second iteration alone

A scratch root with the module's lifecycle rules, the second rule of the design, and `terraform_data` in place of the volumes. The disk was replaced with config v6, and the upload made to fail after the build. The upload was then taken out of the state, as the provider keeps none after a failed create. The next apply, with v7 wanted, planned the upload without the build, uploaded **v6** and reported success.

## A trigger on the file

A scratch root with `terraform_data` only: a build that follows `fileexists` of its own file, and an upload that follows the build.

- After the first apply, the next plan had changes: 2 to add, 1 to change, 2 to destroy. The one after was empty.
- After the folder was wiped, the next two plans each had the same changes again.

So a "rebuild when the file is missing" does break "a wiped folder must cause no diff". The change is seen twice per logout, not on every sync.

## A domain that follows its disk

With `replace_triggered_by = [terraform_data.system_disk]` on the domain, and the disk deleted under the running VM: `Timeout Waiting for Domain Shutdown`, and the VM kept running. This guest never answers a shutdown, and the timeout was 5 seconds.

## The module test

Tried with `mock_provider "libvirt"` and three `run` blocks that apply:

- **What it asserts:** `libvirt_volume.config_iso.create.content.url`. `create` is under `ignore_changes`, so it keeps the first run's build folder until the volume is made again, and then has the new one. No output is needed for the test.
- **A new system disk** is made by changing the VM's role, which moves the disk to the other resource.
- **Results:** today's module fails the new disk only; the fixed one passes all three; a volume that is always made again fails the changed config.
- **It writes to `build_dir`,** also with the build overridden: the provisioner runs, and without `xorriso` on `PATH` the first apply fails. CI's `check` job does not install it (`.github/workflows/check.yaml`), so the tests in `mise-tasks/tests/manage-clusters/build-iso` skip there.
- **A relative `build_dir`,** such as `.terraform/build`, works, and git ignores it.

## OpenTofu has no actions

The 1.13.12 binary does not contain the word `action_trigger`, the block that Terraform has for it.
