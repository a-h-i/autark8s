# The autark8s SELinux policy

The SELinux policy for the collectors autark8s runs on a host, in refpolicy's language, built with each distribution's `selinux-policy-devel`. For maintainers; nothing here runs on a host. The design is [design/plans/host-selinux/](../design/plans/host-selinux/README.md).

## What is here

| File                         | What it holds                                                                                                                              |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `autark8s.te`, `autark8s.if` | The base module: the `autark8s_collector` attribute, what every collector does, and the template that makes a collector's domain and types |
| `<module>.te`, `.if`, `.fc`  | A collector's module, which calls `autark8s_collector_template`                                                                            |
| `<module>.checks`            | Rules the policy must and must not have, checked by `make check`                                                                           |
| `test/`                      | Fixture modules and their checks, loaded only by `make check`, never shipped                                                               |
| `check-rules`                | Checks a compiled policy against `.checks` files with `sesearch`                                                                           |
| `Makefile`                   | Builds, diffs and checks, in the distribution's build-tools image                                                                          |

## Build, diff and check

Run from this folder. Each target runs in `images/<DIST>-build-tools`, against the release that image pins, and writes to `build/<dist><release>/`. `DIST` is `alma`, the default, or `fedora`.

```sh
make DIST=alma          # each module's .pp
make diff DIST=alma     # sediff.txt: the release's policy with the modules, against it as shipped
make check DIST=alma    # the .checks files against the policy with the modules and fixtures
make clean
```

`make diff` and `make check` load the modules into copies of the release's policy store in `build/`, never into the running system's.

## Native tools

Building always runs in the image, against the release's headers. To inspect what it built, `sesearch`, `seinfo`, `sediff`, `sedta` and `seinfoflow` read a compiled policy file, such as `build/alma10.3/with/policy.35`, from anywhere. On Fedora:

```sh
sudo dnf install make selinux-policy-devel setools-console setools-console-analyses libselinux-utils policycoreutils-python-utils rpm-build rpmlint
```

On AlmaLinux, the same after `sudo dnf install epel-release`, which carries `rpmlint`. On another system, use the image: `images/alma-build-tools/run`.
