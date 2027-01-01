Status: approved

# 9a · Ansible inventory (#444)

[Migration](../migration.md) · Approved by Ahmed on 2026-12-22, including inventory overrides.

## Running a host command

1. **Targeting.** Given hosts a and b and no tools archive on PATH, when I run `autark8s host configure a b`, then Ansible checks a,b in order. When I select b alone, the limit is b and both hosts remain visible. Configure, update and install retain their playbooks, preview and apply rules, confirmation and forwarded arguments.
2. **Private inventory.** Given either, both or neither project vars directory, when the playbook starts, then its private temporary inventory contains a complete static `hosts.yaml` and symlinks to just the existing vars directories. Ansible loads it with the YAML plugin and treats unparsed inventory as fatal.
3. **Cleanup.** Given a successful run, failed inventory setup, failed playbook launch or nonzero playbook exit, when the command returns, then its temporary inventory is gone, project vars are intact and no generated inventory remains in the project. Failures reach the caller and a failed preview stops apply.
4. **Precedence.** Given conflicting inventory group and host values, project group and host vars and extra vars, when Ansible resolves each conflict, then the same value and type win as before. Compatible environment overrides including remote user, config and collection paths still reach Ansible.
5. **Secrets.** Given encrypted fixture vars, when Ansible resolves them, then the existing SOPS vars plugin supplies the expected test value in memory. No plaintext sentinel appears in generated inventory, disk writes or command output.

## Inventory overrides

- Given a nonempty `ANSIBLE_INVENTORY`, when I select a project host, then the source passes through unchanged even if unrelated topology would prevent generation. Project host validation and limits still apply. The plugin default remains `script` and explicit settings win.
- Given generated inventory, when I set `ANSIBLE_INVENTORY_ENABLED` to `yaml`, `script,yaml`, `ansible.builtin.yaml` or `ansible.legacy.yaml`, then the setting reaches Ansible unchanged. With `script` alone the command fails before launch and explains how to enable YAML.
- Given arguments after `--`, when I run a playbook, then they pass through as before. They do not select the CLI inventory generation policy.

## What Ansible sees

6. **Host data.** Given hosts with different storage, hardware and provider settings, including an unclustered host without an uplink, when Ansible reads the hosts group, then addresses, nested storage, drive IDs in order, MACs and provider IDs match the old inventory. Missing drives and clusters give empty lists, missing MAC and provider ID give null. Strings resembling numbers or booleans stay strings.
7. **Defaults.** Given host, project and cluster DNS settings, when host resolvers are chosen, then the host pair wins over the project host pair, then Quad9 (9.9.9.9, 149.112.112.112). Cluster DNS has no effect. The group ingest URL uses the explicit base URL, then `https://observability.<infra-zone>`, then an absent key.
8. **Membership.** Given overlapping clusters and hosts a and ab, when a cluster lists only ab, then a never inherits it. Each host sees its clusters in the existing order with API hostname, MTU 1400, VLAN bridge and numeric VLAN or local bridge by cluster ID and null VLAN, without a node address of its own.
9. **Peers.** Given multiple control planes and workers across hosts, when each host reads a cluster, then it sees only local control planes ordered by name with their way-out IPs, and each other control-plane host once at its address in the existing order. A worker-only member sees two empty lists.
10. **Trust.** Given ordered public roots with comments, CRLF and body whitespace, when Ansible reads the group bundle, then certificate blocks retain order and normalized bytes including final newlines. Without trust settings the bundle is an empty string.

## Refusals and migration

11. **Invalid input.** Given malformed topology, duplicate vSwitch membership, missing clustered uplink, missing peer address or incomplete DNS, when I run a host command even limited to another valid host, then it fails before playbook launch and identifies the offending input and reason.
12. **Unsafe roots.** Given an empty roots list, missing file, directory, project escape including symlinks, malformed PEM or non-certificate block, when inventory is prepared, then no playbook starts. Diagnostics identify the setting or path and reason without file contents. Content errors agree with trust-roots and cluster sync.
13. **Network agreement.** Given matching OpenTofu topology, rendered cluster data, shell network calculations and generated inventory, when network-agreement runs, then it passes. Changing one bridge, node network, way-out IP or control-plane placement independently fails and identifies only the affected differences and source. Missing or unreadable inventory cannot pass as agreement.
14. **Cutover.** Given a clean checkout without `lib/inventory`, when CI runs the migrated inventory, install-play and network-agreement cases, then they exercise current inventory and retain their negative cases. Repository scripts that still use `lib.sh` continue to work. Archive packaging and auction behaviour stay unchanged.

## Whole-inventory validation

Given I select a valid host outside the affected cluster, when I run a host command with generated inventory, then each independent error below stops the command before playbook launch. The diagnostic identifies the input and cause without dumping file contents.

- A cluster lists a host without a host file. Identify the cluster and missing host.
- A node uses an existing host outside the cluster’s host list. Identify the cluster, node and excluded host.
- A cluster lacks its network ID. Identify the cluster and missing `id`.
- A control plane lacks the octet needed for its way-out IP. Identify the node and missing `ip_last_octet`.
- A host file declares a different name from its filename. Identify the file and conflicting name.

Given any of these errors and a nonempty `ANSIBLE_INVENTORY`, when I select a valid project host, then the playbook uses the custom source and requested limit. When I select a host present only in that source, the CLI still refuses the missing project host before launch. Unrelated project settings stay outside inventory validation.

Given a physical host named exactly `all`, `ungrouped`, `hosts` or `localhost`, when I configure another valid host or apply an install, then inventory generation stops before passphrase rotation or playbook launch. The error names the host and explains that Ansible uses the name for a group or, for `localhost`, the workstation. The standalone `topology-schema` check still passes. An explicit custom source bypasses this restriction while retaining project host selection and limits.

Given a physical host named `alloy`, `ungrouped-east`, `hosts-east` or `localhost-east`, or a VM named `all`, `ungrouped`, `hosts` or `localhost`, when I generate inventory, then it succeeds with the original names.

Given two pools in cluster `blue` both define node `primary`, when I configure another host or apply an install, then generated inventory identifies the duplicate node and cluster before any passphrase rotation or playbook launch. The standalone `topology-schema` check reports the same duplicate node and cluster. An explicit inventory source still bypasses generation.

Given distinct node names within each cluster, when I run the check and generate inventory, then both succeed and each control plane appears at its own way-out address. Two different clusters may each define `primary`.

## Shared topology validation

- **Compatibility.** Given a previously tolerated schema-invalid host, cluster or vSwitch anywhere in the topology, when I run a host command with generated inventory, then it refuses before emitting inventory, rotating an install passphrase or launching a playbook. I must fix the named file and field even if the invalid host falls outside my limit.
- **Formats and fields.** Given a malformed IPv4 address, a quoted bracket range, a negative memory reservation, a bad Talos version, an invalid CPU pool, a subnet without its gateway or a VLAN above 4091, when I generate inventory or run `autark8s check --only topology-schema`, then both reject the offending field without dumping file contents or sensitive values. Each host, cluster and vSwitch name must agree with its filename. Valid inputs retain their original types.
- **Scope.** Given valid topology and an unrelated unknown project setting, when I run the check, then it reports the project schema error in `autark8s.yaml`. The host command still generates inventory. An explicit custom source still bypasses topology generation and validation.
- **Dependencies.** Given neither `jv` nor `yq` on PATH, when I run the check or generate inventory, then valid topology passes and invalid topology produces the same file and field diagnostics. Generation needs no shell, downloaded schemas or external validator. Other checks keep their own dependencies.
- **File selection.** Given a separate `--root`, when I run the check, then it examines that root. In Git it includes tracked and nonignored untracked files and skips deleted and ignored files. Outside Git it examines files except those under `.git`.
- **Mixed checks.** Given the built-in topology check and custom shell checks, when I select them in reverse order, then results appear in name order. A failure from either kind returns a nonzero result with its output and the correct failed count. Skipping either kind removes it from results and counts. A custom check named `topology-schema` fails discovery and identifies both entries.
- **Discovery.** Given no explicit selection, when checks run, then topology-schema participates once alongside the existing shell checks. Selection, cancellation and reporting still apply across both kinds.

## Proof and decisions for Ahmed

- Use the existing host command with a recording playbook stand-in. Inspect the directory during invocation and use pinned ansible-core (2.22.1 locally) on isolated fixtures only. Compare group membership and order via graph and effective variables per host via `--host` against the pre-change revision (aea3f42a). Compare typed values and list order, excluding temporary paths and mapping presentation. Check group scope separately. Keep decrypted comparisons in memory and suppress value dumps. Use a local assertion play for extra-var precedence. No public inventory command needed.
- During authoring compare synthetic topology against pinned `jv -f`. Keep the existing Bats diagnostics, discovery and cancellation checks. Review shared in-process validation and use of the same input bytes for validation and generation separately.
- Fixture integration covers effective precedence, SOPS with synthetic encrypted vars, and network-agreement against OpenTofu and rendered data. Ordinary Go tests cover the CLI boundary without external dependencies. Review plaintext handling separately because snapshots cannot exclude transient writes. No external SSH or real secrets. Reviewers must compare the tests with this approval until edit protection is confirmed.
