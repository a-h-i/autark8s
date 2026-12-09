## Added

- autark8s admin check:*

## Changed

- etcd's metrics reach each cluster's metrics tenant, as the job `etcd`, from every control plane. The next `autark8s-tofu <cluster> apply` changes every control plane's machine config: etcd listens for metrics on port 2381, and a new Talos firewall rule, `etcd-metrics-nodes`, admits that port from the node network only. Applying it restarts etcd on each control plane, or reboots the node; on a cluster with one control plane the API is unavailable meanwhile, so apply it in a quiet hour. Clusters that don't apply keep running as before, without etcd's metrics.
- update age to version 1.4.0 which now uses post quantum keys by default, legacy keys now cause a deprecation warning. Recommend generating new keys and rotating your secrets if possible

## Fixed

- The storage role now keeps any LUKS volume that an `/etc/crypttab` line outside its own block unlocks, however the line names it: by UUID in any case, by-id, by-partuuid, `PARTUUID=` or kernel name. It used to recognise only a few of those spellings. When a host file change would erase such a volume, the run stops before touching it, quotes the line, and gives the command to remove it once you have checked the volume isn't needed.

## Notes

- `autark8s update` needs to handle `.gitleaks.toml`: the tools no longer ship one, and a project without it is checked with gitleaks' default rules.
