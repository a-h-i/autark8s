## Added

- autark8s admin check:*

## Changed

- update age to version 1.4.0 which now uses post quantum keys by default, legacy keys now cause a deprecation warning. Recommend generating new keys and rotating your secrets if possible

## Fixed

- Hosts enforce SELinux, and the libvirt exporter no longer fails under it (`LibvirtExporterDown`). The host playbook adds the autark8s package repository, `rpm.autark8s.org`, installs the collectors' SELinux policy from it, and sets SELinux to enforcing; the install playbook installs hosts enforcing. Each collector runs in its own SELinux domain. A host with SELinux disabled stops the run, with the steps to turn it on.
- The storage role now keeps any LUKS volume that an `/etc/crypttab` line outside its own block unlocks, however the line names it: by UUID in any case, by-id, by-partuuid, `PARTUUID=` or kernel name. It used to recognise only a few of those spellings. When a host file change would erase such a volume, the run stops before touching it, quotes the line, and gives the command to remove it once you have checked the volume isn't needed.

## Notes

- `autark8s update` needs to handle `.gitleaks.toml`: the tools no longer ship one, and a project without it is checked with gitleaks' default rules.
