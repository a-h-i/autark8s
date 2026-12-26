# The autark8s SELinux policy

The SELinux policy for the collectors autark8s runs on a host, in refpolicy's language, built with each distribution's `selinux-policy-devel`. For maintainers; nothing here runs on a host. The design is [design/security/host-selinux.md](../../design/security/host-selinux.md).

## What is here

| File                         | What it holds                                                                                                                                                                                                                                                                                                     |
| ---------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `autark8s.te`, `autark8s.if` | The base module: the `autark8s_collector` attribute, what every collector does, and the template that makes a collector's domain and types                                                                                                                                                                        |
| `<module>.te`, `.if`, `.fc`  | A collector's module, which calls `autark8s_collector_template`                                                                                                                                                                                                                                                   |
| `<module>_port.cil`          | A collector's metrics port label, a module in CIL: a refpolicy module can't label a port                                                                                                                                                                                                                          |
| `autark8s-selinux.spec`      | The packages: `autark8s-selinux` with the base module, and `autark8s-selinux-<collector>` with each collector's modules                                                                                                                                                                                           |
| `<module>.checks`            | The permissions the module's job needs, which `make check` requires the policy to grant, and those it must never have                                                                                                                                                                                             |
| `delta`                      | What this checkout changes in the policy against a git ref                                                                                                                                                                                                                                                        |
| `test`                       | Installs the packages as root in the image, with smartmontools from the image's repositories, upgrades them to the same packages one Release on, and erases them, and checks the modules, port labels and file labels after each step. SELinux is off in a container, so no file is relabelled: a host shows that |
| `check-rules`                | Checks that a compiled policy grants each permission a `.checks` file lists, unconditionally, and none it refuses, with `sesearch`                                                                                                                                                                                |
| `unit.yaml`                  | The distributions the packages are built for                                                                                                                                                                                                                                                                      |
| `Makefile`                   | Builds, diffs and checks the policy, in the distribution's build-tools image                                                                                                                                                                                                                                      |

`autark8s-selinux-smartctl-exporter` labels smartctl `autark8s_smartctl_exec_t` with a local file context (`semanage fcontext`), over the distribution's `fsadm_exec_t`, and requires `smartmontools` at `%post` so smartctl is there to label. A confined domain the distribution's policy lets run disk tools, such as a monitoring agent's SMART plugin, an snmpd extension or a confined admin user, can't run smartctl.

## Build, diff and check

Run from this folder. Each target runs in `images/<DIST>-build-tools` for one release, and writes to `build/<dist><release>/`. `DIST` is `alma`, the default, or `fedora`; `RELEASE` is by default the first one [distributions.yaml](../distributions.yaml) lists for it. The packages are built and tested as every unit's are: [packaging/README.md](../README.md).

```sh
make DIST=alma          # each module's .pp
make diff DIST=alma     # sediff.txt: the release's policy with the modules, against it as shipped
make check DIST=alma    # the policy with the modules grants what each .checks file lists
make clean
```

`packaging/selinux/delta REF [DIST [RELEASE]]`, from the repository's root, writes what this checkout changes in the policy against a git ref, such as `main`: `sediff` of the policy with REF's modules against it with this checkout's, into `build/delta-<dist><release>.txt`. In CI, the run's artifact `selinux-<dist><release>` holds the packages and `sediff.txt` when the check passed, and on a pull request also `delta-<dist><release>.txt`.

`make diff` and `make check` load the modules into copies of the release's policy store in `build/`, never into the running system's.

## Native tools

Building always runs in the image, against the release's headers. To inspect what it built, `sesearch`, `seinfo`, `sediff`, `sedta` and `seinfoflow` read a compiled policy file, such as `build/alma10/with/policy.35`, from anywhere. On Fedora:

```sh
sudo dnf install make selinux-policy-devel setools-console setools-console-analyses libselinux-utils policycoreutils-python-utils rpm-build rpmlint
```

On AlmaLinux, the same after `sudo dnf install epel-release`, which carries `rpmlint`. On another system, use the image: `images/alma-build-tools/run`.
