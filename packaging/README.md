# The packages

The packages `rpm.autark8s.org` serves, and how they are built, checked and published. For maintainers: an adopter's hosts install them from the repository, as [design/hosts.md](../design/hosts.md#3-what-runs-on-a-host) says.

## What is here

| Path                                                        | What it holds                                                                                                                                                                                                  |
| ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `selinux/`                                                  | The SELinux policy of a host's collectors: `autark8s-selinux` and a subpackage for each ([its README](selinux/README.md))                                                                                      |
| `host/`                                                     | `autark8s-host`, which requires every package a host needs. Its list only grows: the spec says why                                                                                                             |
| `libvirt-exporter/`, `smartctl-exporter/`                   | The exporters, each upstream's release binary repackaged                                                                                                                                                       |
| `autark8s-dev/`                                             | The dev platform, `autark8s-dev`, built from [dev-platform/](../dev-platform/README.md) with Go at the version in `mise.toml`                                                                                  |
| `distributions.yaml`                                        | The releases the packages are built for                                                                                                                                                                        |
| `releases`                                                  | Prints the releases a unit is built for                                                                                                                                                                        |
| `build-unit`, `build-rpm`                                   | Build and lint units' packages for a release, in `images/<distribution>-build-tools`                                                                                                                           |
| `check-unit`, `test-install`                                | Build a unit and what it needs, and run its test: its own `test`, or for a unit with none, an install and an erase                                                                                             |
| `require-checks`                                            | Refuses to publish while a unit has no check that `rpm-publish.yaml` waited for                                                                                                                                |
| `publish`, `sign-repo`, `verify-repo`                       | Publish, signed, each built package the repository doesn't have yet, once rpm and dnf accept it as a host does; and the signing key and each distribution's `autark8s.repo`, for adding the repository by hand |
| `rpmlint.toml`                                              | rpmlint's settings for every unit                                                                                                                                                                              |
| `package-signing-key.asc.age`, `maintainers.age.recipients` | The signing key's primary, encrypted with age, and the maintainers it is encrypted to                                                                                                                          |

A unit is a folder with a `unit.yaml`, its specs and the files they package. `unit.yaml` names the distributions it is built for, and the units whose packages its test needs:

```yaml
distributions: [alma, fedora]
needs: [selinux, libvirt-exporter, smartctl-exporter]
```

## Build and check a unit

From the repository's root, with podman or Docker:

```sh
packaging/check-unit host alma 10 # build and lint autark8s-host and the units it needs, and run its test
packaging/build-unit fedora 45    # build and lint every unit built for Fedora
```

A unit's packages go to `packaging/<unit>/build/<distribution><release>/rpm/RPMS/`.

**To try a checkout's build on your own machine,** build the unit with `--local`, and install the file it prints:

```sh
packaging/build-unit --local fedora 45 autark8s-dev
sudo dnf install ./packaging/autark8s-dev/build/local/fedora45/rpm/RPMS/x86_64/autark8s-dev-*.rpm
```

Its release ends in `.local.<time>`, so it goes over any installed version, an earlier local build included. `publish` never reads that folder.

In CI, each unit has a workflow, `<unit>-pkg-check.yaml`, which runs `check-unit` for each release. `PKG_CHECK_TRIGGER_PATHS` in it names the files whose change runs it.

## Release a package

1. Change the `Version` or the `Release` in the unit's spec, with its `%changelog` entry.
2. Merge it to `main`. `rpm-publish.yaml` runs the checks of what changed, and publishes every package whose file name the repository doesn't have.

- **A published package is never replaced:** a change to a package's contents without a new `Version` or `Release` is not published.
- **A package has its own version,** apart from autark8s's releases, and every version stays published.

## Add or remove a release of a distribution

- **To add one,** add it to the distribution's line in `distributions.yaml`, and a base for it to `images/<distribution>-build-tools/Dockerfile`: a line `FROM <image>:<tag>@sha256:<digest> AS release-<release>`, which Renovate then keeps current. Every unit built for the distribution is published for it.
- **To remove one,** take both lines out, and move the Dockerfile's `ARG RELEASE` to a release that stays. Nothing more is published for it, and what was published stays.

## Add a unit

1. Make its folder: the spec, what it packages, `unit.yaml`, a `sources` when its sources are made from the repository, which runs in the image with the folder to write them to, and a `test` when an install and an erase don't cover it. `test` runs as root in the image, with the distribution and the release as arguments.
2. Copy the workflow of a unit like it to `.github/workflows/<unit>-pkg-check.yaml`, and set the unit and its paths: its folder, and every other file its packages are built from, since a publish builds every unit and one that doesn't build stops them all. Add the file to the `self-repository` list in `.github/zizmor.yml`.
3. Call it from `ci.yaml`, in `changes`, a job and `gate`, and from `rpm-publish.yaml`, in `changes`, a job named as the unit and the `needs` of `publish`. Until then `rpm-publish.yaml` publishes nothing, for any unit (`require-checks`).
