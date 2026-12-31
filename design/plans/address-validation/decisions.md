# Address rules in the CLI: decisions

## Owners

### Go and OpenTofu both hold the address rules

- **Decided (the maintainer, 2026-12-31):** the CLI gets rules A1 to A8, and the OpenTofu module keeps them. The module's fixtures are the shared cases that hold the two together.
- **Why:** the CLI can refuse before a write and in `check`. `autark8s tofu clusters/<cluster>` runs OpenTofu directly, and stays guarded.
- **Replaces** the rejection of a second copy in Go, in [the project model](../../the-project-model.md). That page changes with the build.
- **Rejected:** only in Go. A direct run of OpenTofu loses its guard.
- **Rejected:** `check` asks the OpenTofu module. It needs an initialised root, and is slow for a command that adds one address.

### `topology` holds the rules, the facade and `check` apply them

- **Decided (the maintainer, 2026-12-31):** no rule sits in the `vswitch` or `hetzner vswitch` commands, or in `cli/internal/hetzner`. `topology` owns them. The facade, `cli/internal/model`, applies them before a save, and `check` lists the faults.
- **What follows:** `cli/internal/hetzner` stops calling `CheckSubnets` on Robot's answer, since `status` reads it too. `SetNetwork` in the facade judges the subnets before `sync` changes anything at Robot.
- **Rejected:** a package for addresses. `net/netip` parses, and answers alignment, containment and overlap. Only a subnet's last address is missing, a helper of a few lines.

## Rules

### A subnet's mask is 24 to 30

- **Decided (the maintainer, 2026-12-31):** 30 is allowed, in both owners.
- **Why:** a /30 leaves one address for a cluster beside its gateway, and nothing recorded says why 29 was the limit. In a /31 and a /32 the gateway is always the network or broadcast address. 24 catches a typing error such as 16.

### A vSwitch needs no subnet

- **Decided (the maintainer, 2026-12-31):** a vSwitch without subnets is valid everywhere. It is a private network, and its clusters have no public address.

### A repair is not judged by the address rules

- **Decided (the maintainer, 2026-12-31):** `vswitch address remove` and `vswitch cluster remove` work on a file that breaks them. `hetzner vswitch status` only looks, and works too.
