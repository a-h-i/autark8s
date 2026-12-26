# The packages

The packages `rpm.autark8s.org` and `deb.autark8s.org` serve, and how they are built, checked and published. For maintainers: an adopter's hosts install theirs from `rpm.autark8s.org`, as [design/hosts.md](../design/hosts.md#3-what-runs-on-a-host) says.

## What is here

| Path                                                        | What it holds                                                                                                                                                                                                  |
| ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `selinux/`                                                  | The SELinux policy of a host's collectors: `autark8s-selinux` and a subpackage for each ([its README](selinux/README.md))                                                                                      |
| `host/`                                                     | `autark8s-host`, which requires every package a host needs. Its list only grows: the spec says why                                                                                                             |
| `libvirt-exporter/`, `smartctl-exporter/`                   | The exporters, each upstream's release binary repackaged                                                                                                                                                       |
| `autark8s-dev/`                                             | The dev platform, `autark8s-dev`, an RPM and a deb built from [dev-platform/](../dev-platform/README.md) with Go at the version in `mise.toml`                                                                 |
| `distributions.yaml`                                        | The releases the packages are built for                                                                                                                                                                        |
| `releases`                                                  | Prints the releases a unit is built for                                                                                                                                                                        |
| `build-unit`, `build-rpm`, `build-deb`                      | Build and lint units' packages for a release, in `images/<distribution>-build-tools`                                                                                                                           |
| `check-unit`, `compare-builds`, `test-install`              | Build a unit and what it needs, build the unit again and compare the two, and run its test: its own `test`, or for a unit with none, an install and a removal                                                  |
| `checks`                                                    | Lists the checks to run, each unit for each release: all of a format, or those of the units a pull request changes                                                                                             |
| `publish-rpm`, `sign-rpm-repo`, `verify-rpm-repo`           | Publish, signed, each built package the repository doesn't have yet, once rpm and dnf accept it as a host does; and the signing key and each distribution's `autark8s.repo`, for adding the repository by hand |
| `publish-deb`, `sign-deb-repo`, `verify-deb-repo`           | The same for debs: publish each built package its suite doesn't list, and the suite's signed index, once apt accepts them in the release's base image; and the public key                                      |
| `rpmlint.toml`                                              | rpmlint's settings for every unit                                                                                                                                                                              |
| `package-signing-key.asc.age`, `maintainers.age.recipients` | The signing key's primary, encrypted with age, and the maintainers it is encrypted to                                                                                                                          |

A unit is a folder with a `unit.yaml`, its specs, its `debian/` when it has a deb, and the files they package. Only `distributions` is required (`lib.sh` stops without it); `needs` lists the units whose packages its test needs, and `built-from` lists any paths outside the folder it is built from:

```yaml
# packaging/host/unit.yaml
distributions: [alma, fedora]
needs: [selinux, libvirt-exporter, smartctl-exporter]

# packaging/autark8s-dev/unit.yaml
distributions: [fedora, alma, debian, ubuntu]
built-from: [dev-platform, ":!dev-platform/tests", mise.toml, mise.lock]
```

A distribution's packages have one format, which `package_format` in `lib.sh` names: a unit built for `debian` or `ubuntu` has a deb, built from its `debian/` with `dpkg-buildpackage` and linted with lintian, and one built for another distribution has RPMs.

## Build and check a unit

From the repository's root, with podman or Docker:

```sh
packaging/check-unit host alma 10 # build and lint autark8s-host and the units it needs, build it again and compare, and run its test
packaging/build-unit fedora 45    # build and lint every unit built for Fedora
```

A unit's RPMs go to `packaging/<unit>/build/<distribution><release>/rpm/RPMS/`, its debs to `packaging/<unit>/build/<distribution><release>/deb/`.

**The same commit and the same build image give the same package,** byte for byte, before signing. `check-unit` builds the unit twice and fails when the two differ, naming what differs.

- A package's build time is midnight UTC of the day of its last changelog entry, and no file in it is later. An RPM's build host is `reproducible`.
- A signed RPM still differs from one signing to the next: its signature holds a time.
- The build images install their distribution's packages without a version, so an image built on another day can hold newer tools and give another package.

**To try a checkout's build on your own machine,** build a unit with `--local`, and install the file it prints:

```sh
packaging/build-unit --local fedora 45 autark8s-dev
sudo dnf install ./packaging/autark8s-dev/build/local/fedora45/rpm/RPMS/x86_64/autark8s-dev-*.rpm

packaging/build-unit --local ubuntu resolute autark8s-dev
sudo apt install --allow-downgrades ./packaging/autark8s-dev/build/local/ubunturesolute/deb/autark8s-dev_*.deb
```

Its release ends in `.local.<time>`, so it goes over the version it was built from and an earlier local build. `dnf install` puts it over a newer published version too; `apt install` does so only with `--allow-downgrades`. `publish-rpm` and `publish-deb` never read that folder.

In CI, `pkg-check.yaml` runs `check-unit` for each unit and release `checks` lists: on a pull request, unless it goes into a release branch, for the units it changes, and before every publish for each unit of the publish's format. A pull request changes a unit when it changes the unit's folder, a path in its `built-from`, or a unit it needs, and every unit when it changes a shared file: a file directly in `packaging/` (except `packaging/README.md`), a build image, `LICENSE`, `.github/workflows/pkg-check.yaml` or `.github/workflows/ci.yaml`.

## Release a package

1. Change the `Version` or the `Release` in the unit's spec, with its `%changelog` entry, and for a deb, add the version to `debian/changelog`.
2. Merge it to `main`. A changed spec starts `rpm-publish.yaml`, and a changed `debian/changelog` `deb-publish.yaml`. Each checks every unit of its format, and publishes, of the packages it tested, every one whose file name its repository doesn't have.

- **Nothing else that is merged starts a publish,** but a change to `distributions.yaml`, the public key or, for the RPMs, `publish-rpm`, which writes `autark8s.repo`. Each of the two runs one publish at a time.
- **A publish that fails is red, and nothing tries again by itself:** rerun it with `gh run rerun --failed <run id>`.
  - When only `publish` failed, it downloads and publishes the artifacts `pkg-check` already tested in that run.
  - When a `pkg-check` job failed, it builds and tests that unit again.
  - A rerun of the whole run (`gh run rerun <run id>`) builds every unit again, from the same commit. When the fault is in the repository, give a package a new version with the fix.
- **Each matching merge to `main` queues its own publish run at that commit,** so a version that a later change reverts or replaces is still published. Only if that run fails or is cancelled (including past GitHub's queue limit) is the version left unpublished; rerun it to publish it.
- **A published package is never replaced:** a change to a package's contents without a new version is not published.
- **A package has its own version,** apart from autark8s's releases, and every version stays published.
- **A publish of RPMs that stops between `repomd.xml.asc` and `repomd.xml`** leaves `dnf` refusing the repository with `repomd.xml GPG signature verification error: Bad PGP signature`, as it does for the second or two between the two uploads of any publish. Rerun that `rpm-publish` run (`gh run rerun <run id>`), failed or cancelled, to repair it. Don't wait for the next publish, which can be weeks away.

## The deb repository

`deb.autark8s.org` has a folder for each distribution, an apt repository with a suite for each release, by codename, and the one component `main`. One suite per release, and not one for every Debian and Ubuntu release, so that a release that needs a build of its own does not need a second repository. A machine adds it with the key and one line:

```sh
curl -fsSL https://deb.autark8s.org/autark8s.asc | sudo tee /etc/apt/keyrings/autark8s.asc >/dev/null
echo "deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/debian trixie main" | sudo tee /etc/apt/sources.list.d/autark8s.list
```

On Ubuntu the line is `deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/ubuntu resolute main`.

- **`pool/<suite>/main/<package>/`** holds a suite's packages: two suites never share a file, as each release's packages are built for it.
- **`dists/<suite>/InRelease`** is the only signature. It names the index, `main/binary-amd64/Packages`, by its hash, and apt fetches the index by that hash, from `by-hash/`. So a publish never breaks an `apt update` that runs meanwhile, and a run that stops leaves the suite as it was.
- **A publish of debs that stops shows as failed, or cancelled.** Rerun that `deb-publish` run (`gh run rerun <run id>`) to repair it. Don't wait for the next publish, which can be weeks away, or in a new suite ends at the package that was left. A package a stopped run left in the pool, which no index lists, is overwritten when `pkg-check` builds the same version and it differs, except in a suite with no `InRelease`, where the run ends.
- **What a suite holds is what its signed index lists,** never what is in the bucket: a deb carries no signature of its own, so a file put in the pool by anyone else is never listed.
- **The key,** `autark8s.asc`, is the file the hosts get for the RPMs, `RPM-GPG-KEY-autark8s` in the host collection's `autark8s_repo` role.
- **A release with no package has an empty suite,** which `apt update` accepts.

## Add or remove a release of a distribution

- **To add one,** add it to the distribution's line in `distributions.yaml`, and a base for it to `images/<distribution>-build-tools/Dockerfile`: a line `FROM <image>:<tag>@sha256:<digest> AS release-<release>`, which Renovate then keeps current. Every unit built for the distribution is published for it. A Debian or Ubuntu release is its codename, in both files.
- **To remove one,** take both lines out, and move the Dockerfile's `ARG RELEASE` to a release that stays. Nothing more is published for it, and what was published stays.

## Add a unit

Make its folder: the spec, `debian/` or both, what it packages, `unit.yaml`, a `sources` when what it is built from is made from the repository, which runs in the image with the folder to write them to, and a `test` when an install and a removal don't cover it. `test` runs as root in the image, with the distribution and the release as arguments. In `unit.yaml`, `built-from` lists every path outside the folder that its packages are built from, as git pathspecs (`:!` excludes a path), so that a pull request that changes one checks the unit. CI and the publishes find the folder by its `unit.yaml`.
