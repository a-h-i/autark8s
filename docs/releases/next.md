## Fixed

- The install runs from Hetzner's rescue system as it comes: where the running system has no `kexec` and has `apt-get`, the install adds `kexec-tools` itself, and where its only resolver is its loopback, the installer gets the host's resolvers from the project. Both were refusals that needed a step by hand.
