## Fixed

- A dry run of the `host` playbook no longer fails on a host that nothing has set up, or on the first run after a move to autark8s: a role that needs a package or a unit the dry run only pretends to install says so and ends there, and the next role is shown.

- A pod on a control-plane node reaches the API server: the node's firewall admitted port 6443 from the host and the node network only, so CoreDNS there stopped learning new Services. The rule now admits the pod range too; `autark8s-tofu <cluster> apply` brings it to a running cluster.

- The `host` playbook keeps the settings of an encrypted host's SSH unlock, which only the install wrote: the dracut module list and NetworkManager's `conf.d` file. A change to them in a release now reaches an installed host with `autark8s-ansible host <host> --apply`.
