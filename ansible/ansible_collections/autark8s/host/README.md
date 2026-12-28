# autark8s.host

The Ansible collection that installs a host and sets it up to run the VMs of autark8s clusters.

- **Run it** through `autark8s host install`, `configure`, `update` and `reboot`, which set the inventory and Ansible's settings: [docs/project/hosts.md](https://github.com/a-h-i/autark8s/blob/main/docs/project/hosts.md) describes each playbook.
- **Playbooks:** `install`, `host`, `reboot` and `update`, run as `autark8s.host.<playbook>`.
- **Inventory:** the playbooks read each host's values from the inventory that `autark8s host` builds from a project's `topology/` and `autark8s.yaml`. It gives every host `trust_roots_pem`, the certificates of the files `trust.roots` lists, or empty when it lists none; a `group_vars` file that sets `trust_roots_pem` takes its place.
- **Telemetry:** the inventory gives every host `alloy_ingest_url`, the address of `observability.ingest` in `autark8s.yaml`. When it is empty or missing, Alloy is installed and off.
- **Secrets:** the roles expect `luks_passphrase` per host, from the project's `ansible/inventory/host_vars/`, and with an `alloy_ingest_url` also `alloy_ingest_password` for all hosts, from its `group_vars/`.
