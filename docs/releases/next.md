## Fixed

- A dry run of the `host` playbook no longer fails on a host that nothing has set up, or on the first run after a move to autark8s: a role that needs a package or a unit the dry run only pretends to install says so and ends there, and the next role is shown.
