## Fixed

- Recreating a VM whose volumes are gone, as on a reinstalled host, no longer fails with "failed to stat file ... config.iso": the VM's config ISO is built again with its system disk. Before, it needed `-replace` on that VM's `terraform_data.config_iso`. The first plan after the upgrade shows one resource to add and one to replace for each VM; neither touches the VM.
