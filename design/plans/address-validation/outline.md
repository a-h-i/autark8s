Status: approved 2026-12-31

# Address rules in the CLI: outline

**Why:** a gateway outside its subnet, a cluster holding the gateway's address, or two clusters holding one address passes `autark8s check` and is written by `autark8s vswitch`. It is committed, and first refused at the plan of `cluster sync`. In a trial on the Forgejo fixture (2026-12-31), `topology-schema` refused only malformed host addresses, block addresses and resolvers.

**What changes:** the CLI refuses these values where they are typed, and `autark8s check` lists every one, before a push and in CI.

**How we'll know:** every address case the OpenTofu module refuses, the CLI refuses too. The module's own fixtures run through both, in CI.

**Demo moment:** `autark8s vswitch address add public small 192.0.2.1/32` says that this is the subnet's gateway, and the file is unchanged.

**The first version:**

- `autark8s check` reports the breaches of [rules A1 to A8](../../../docs/project/topology.md), a repeated `ip_last_octet` in a cluster, and two hosts with one `address`. It lists all of them.
- `vswitch add`, `vswitch address add`, `cluster sync` and `hetzner vswitch sync` refuse a breach of A1 to A8 before they write.
- A subnet's mask may be 24 to 30, in the CLI and in the OpenTofu module.
- A vSwitch without subnets stays valid.

**Not doing:** loopback, `0.0.0.0` and other special ranges; the limit on MACs (A9); capacity. It would be a failure if a rule stopped someone from repairing a file.

**Assuming:** a project that passes `check` today and breaks a rule fails it after the update. That gets a release note.
