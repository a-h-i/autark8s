## Added

- autark8s admin check:*

## Changed

- etcd's metrics reach each cluster's metrics tenant, as the job `etcd`, from every control plane. The next `autark8s-tofu <cluster> apply` changes every control plane's machine config: etcd listens for metrics on port 2381, and a new Talos firewall rule, `etcd-metrics-nodes`, admits that port from the node network only. etcd reads its settings only when it starts, and an apply neither restarts it nor reboots the node, so etcd isn't serving its metrics after the apply. Then reboot each control plane, one at a time, with `talosctl -n <ip> reboot`, waiting until etcd is healthy before the next, as [rebooting a cluster's control planes](../procedures/reboot-control-planes.md) says. A cluster with one control plane has no Kubernetes API while it reboots. Until then the `etcd` scrape fails on every control plane. Four new alerts, in `platform-monitoring`, read these metrics: `EtcdNoLeader`, `EtcdWalFsyncSlow`, `EtcdBackendCommitSlow` and `EtcdDatabaseNearQuota`.
- update age to version 1.4.0 which now uses post quantum keys by default, legacy keys now cause a deprecation warning. Recommend generating new keys and rotating your secrets if possible

## Fixed

- The storage role now keeps any LUKS volume that an `/etc/crypttab` line outside its own block unlocks, however the line names it: by UUID in any case, by-id, by-partuuid, `PARTUUID=` or kernel name. It used to recognise only a few of those spellings. When a host file change would erase such a volume, the run stops before touching it, quotes the line, and gives the command to remove it once you have checked the volume isn't needed.

## Notes

- `autark8s update` needs to handle `.gitleaks.toml`: the tools no longer ship one, and a project without it is checked with gitleaks' default rules.
