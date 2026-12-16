# Host SELinux

Every host enforces SELinux, and each collector Alloy scrapes on a host from outside AlmaLinux runs in an SELinux domain of its own, with only the access its job needs. The policy ships as signed packages from autark8s's own repository.

Why it matters: enforcing keeps sVirt's separation between the VMs and the confinement of every service the distribution has policy for. A collector with no policy of its own would run unconfined, and under enforcing the libvirt exporter can't even reach libvirt as `unconfined_service_t`.

## 1. The rules

| Rule                                                                  | Enforced by                                                                                                                                                                                          |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A host enforces SELinux, however it was installed                     | The install's kickstart (`selinux --enforcing`), and the host playbook's `selinux` role, which sets it again on every run                                                                            |
| A host with SELinux disabled is refused, with the steps to turn it on | The `selinux` role, before it changes anything                                                                                                                                                       |
| Each collector runs in its own domain before the host enforces        | `autark8s-host` requires the policy packages ([hosts.md](../hosts.md#3-what-runs-on-a-host)); the `selinux` role restarts a collector that runs outside its domain, and enforces only when none does |
| The policy packages are the ones autark8s signed                      | dnf, with `gpgcheck` and `repo_gpgcheck` on the autark8s repository ([supply-chain.md](supply-chain.md))                                                                                             |

The checks are static: they compile the policy and assert its rules. Only a run on a host proves it: the host-vm tests run on every push to `main` that changes the host collection, and fail on any denial of an `autark8s_` domain since boot.

## 2. The domains

Every collector gets, from one template (`autark8s_collector_template`): a domain, an executable type, a config type and a port type, its start by systemd, its own config and the journal, and its metrics port on 127.0.0.1, which Alloy may connect to. Then each adds what its job needs, and nothing another collector needs.

| Collector             | Domain                         | Its job, and what that grants                                                                                                                                                                                                                                                                                      |
| --------------------- | ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| The libvirt exporter  | `autark8s_libvirt_exporter_t`  | Read libvirt's state over its local socket. It may connect to libvirt's daemons, modular or one `libvirtd`, and they may read its process state to identify it. That libvirt answers it read-only is libvirt's doing: its read-only and read-write sockets carry the same label, so SELinux can't tell them apart. |
| The smartctl exporter | `autark8s_smartctl_exporter_t` | Run smartctl on every drive. smartctl runs in `autark8s_smartctl_t`, entered only from its own label, and may open drives read-only and send SMART and NVMe commands. It doesn't run as the distribution's `fsadm_t`, which may write to every drive.                                                              |

- **Not confined by autark8s:** Alloy runs as `unconfined_service_t`, and needs nothing it lacks there. atop runs as `initrc_t`. libvirt's own clients, such as `libvirt-guests`, are the distribution's policy.
- **An AVC names the collector,** because each has a domain of its own.
- **Only the exporter can run smartctl confined:** a domain that the distribution's policy lets run `fsadm_exec_t`, and not every executable, can't run smartctl, such as a monitoring agent's SMART plugin, an snmpd extension or a confined admin user. Unconfined services and logins, which is what a host runs, still can.

## 3. How the policy is built

- **In refpolicy's language, through the distribution's interfaces,** such as `init_daemon_domain`, so a release that renames or splits a type changes the interface with it. A rule on a type a system may lack sits in an `optional_policy` block, so one module loads everywhere.
- **A base module and one module per collector:** `autark8s`, `autark8s_libvirt_exporter` and `autark8s_smartctl_exporter`. `semodule -l` lists them, and `semodule -d <module>` switches one collector's policy off.
- **Rules come from the job, not from a run.** Each rule answers what the collector must do on any system the platform supports. A lab run checks that nothing is missing; it doesn't decide what is granted.
- **Packages, as the distribution ships its own policy:** `autark8s-selinux` holds the base, and a subpackage per collector holds its module. Installing one loads its modules and relabels what they cover; removing it removes them.
- **The smartctl exporter's subpackage requires `smartmontools` at `%post`** (`Requires(post)`), so rpm installs smartctl before the scriptlet labels it, in any transaction.
- **An exporter's binary is labelled whatever the order of install:** an exporter package installed in the same transaction as its policy, as the install's kickstart does, may get the distribution's label, as rpm labels a file with the policy loaded when it writes it. Each policy package's `%posttrans` relabels every file whose context the transaction changed (`%selinux_relabel_post`), which takes in the exporter's binary.
- **An exporter package conflicts with a policy that doesn't label its binary** (`Conflicts: autark8s-selinux-smartctl-exporter < 0.1.2`), as the requirements of `autark8s-host` carry no versions and the host playbook upgrades only `autark8s-host`: dnf upgrades the policy in the same transaction.
- **The packages have their own version,** separate from autark8s's releases. A new version merged to `main` is published, and `update.yml` moves hosts to the newest one. Every version stays published, so a host can go back to an earlier one.
- **One build per AlmaLinux release and per Fedora release,** each against that release's policy, both checked in CI. The platform's hosts run AlmaLinux.

Building, diffing and checking the policy: [packaging/selinux/README.md](../../packaging/selinux/README.md).

## 4. When a domain is denied

Make that one domain permissive on the host, `semanage permissive -a <domain>`, and report it. The playbooks leave a permissive domain alone, and the rest of the host keeps enforcing. [The troubleshooting page](../../docs/troubleshooting/host-selinux.md) finds the denial.
