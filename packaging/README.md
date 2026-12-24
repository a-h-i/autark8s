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
| `unpublished`                                               | Says which units have a version that `rpm.autark8s.org` or `deb.autark8s.org` doesn't have, from its public index                                                                                              |
| `kept-versions`                                             | Warns of each unit whose contents differ from a commit's and whose version doesn't                                                                                                                             |
| `require-checks`                                            | Refuses to publish while a unit has no check that the publishing workflow of its format waited for                                                                                                             |
| `publish-rpm`, `sign-rpm-repo`, `verify-rpm-repo`           | Publish, signed, each built package the repository doesn't have yet, once rpm and dnf accept it as a host does; and the signing key and each distribution's `autark8s.repo`, for adding the repository by hand |
| `publish-deb`, `sign-deb-repo`, `verify-deb-repo`           | The same for debs: publish each built package its suite doesn't list, and the suite's signed index, once apt accepts them in the release's base image; and the public key                                      |
| `rpmlint.toml`                                              | rpmlint's settings for every unit                                                                                                                                                                              |
| `package-signing-key.asc.age`, `maintainers.age.recipients` | The signing key's primary, encrypted with age, and the maintainers it is encrypted to                                                                                                                          |

A unit is a folder with a `unit.yaml`, its specs, its `debian/` when it has a deb, and the files they package. `unit.yaml` names the distributions it is built for, the units whose packages its test needs, and as `contents` the paths outside its folder that its packages are built from:

```yaml
distributions: [alma, fedora]
needs: [selinux, libvirt-exporter, smartctl-exporter]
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

In CI, each unit has a workflow, `<unit>-pkg-check.yaml`, which runs `check-unit` for each release, on a pull request into `main` and before a publish. `PKG_CHECK_TRIGGER_PATHS` in it names the files whose change runs it. The list is in the workflow because a workflow that is only called takes no `paths`, and a `push` trigger to hold them would run the check a second time on `main`.

## Release a package

1. Change the `Version` or the `Release` in the unit's spec, with its `%changelog` entry, and for a deb, add the version to `debian/changelog`.
2. Merge it to `main`. `rpm-publish.yaml` and `deb-publish.yaml` check, build and publish each unit with a version their repository doesn't have.

- **The version is read from the newest changelog entry,** the spec's `%changelog` or `debian/changelog`. The build fails when a spec's `Version` or `Release` differs from it. Write the version out there, without a macro or an epoch.
- **Every push to `main` asks the public index what is missing** (`unpublished`), so a version whose publish failed, was cancelled or timed out is found again by the next push, whatever that changes. A push with nothing to publish ends after one short job, and builds nothing.
  - An index that can't be read counts as empty: everything built for that release is built and checked, with a warning. A version that is there is still never replaced. A repository that answers too slowly can take the job to its time limit instead, and the run fails.
  - A release added to `distributions.yaml`, and a changed public key or `autark8s.repo`, are published the same way.
- **A version that doesn't pass its checks is built again by every push,** and each of those runs fails, until a change fixes or reverts it.
- **Each of the two publishes one run at a time,** so a package is published later when many runs wait.
- **A version that a later change reverts or replaces before a publish of it succeeds is not published by a later push.** Rerun its run to publish it.
- **A pull request that changes a package's contents and keeps its version has a warning,** in the comment about coverage and as an annotation (`kept-versions`). It is no failure: several changes can wait for one version. It doesn't see a new build image or a new Go in `mise.toml`.
- **An RPM a stopped run left in the repository, which no index lists, stays unlisted.** It is overwritten when a run builds the same version. In a release with no index yet, a run ends when it finds one it did not build.
- **All of this runs on `main` and on pull requests into it, nowhere else:** no package is published from another branch.
- **A published package is never replaced:** a change to a package's contents without a new version is not published.
- **A package has its own version,** apart from autark8s's releases, and every version stays published.
- **A publish of RPMs that stops between `repomd.xml.asc` and `repomd.xml`** leaves `dnf` refusing the repository with `repomd.xml GPG signature verification error: Bad PGP signature`, as it does for the second or two between the two uploads of any publish. The next push to `main` finds the signature that is not the index's and repairs it, also when the change was reverted. Rerun that `rpm-publish` run (`gh run rerun <run id>`), failed or cancelled, to repair it at once.

## The deb repository

`deb.autark8s.org` has a folder for each distribution, an apt repository with a suite for each release, by codename, and the one component `main`. One suite per release, and not one for every Debian and Ubuntu release, so that a release that needs a build of its own does not need a second repository. A machine adds it with the key and one line:

```sh
curl -fsSL https://deb.autark8s.org/autark8s.asc | sudo tee /etc/apt/keyrings/autark8s.asc >/dev/null
echo "deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/debian trixie main" | sudo tee /etc/apt/sources.list.d/autark8s.list
```

On Ubuntu the line is `deb [signed-by=/etc/apt/keyrings/autark8s.asc] https://deb.autark8s.org/ubuntu resolute main`.

- **`pool/<suite>/main/<package>/`** holds a suite's packages: two suites never share a file, as each release's packages are built for it.
- **`dists/<suite>/InRelease`** is the only signature. It names the index, `main/binary-amd64/Packages`, by its hash, and apt fetches the index by that hash, from `by-hash/`. So a publish never breaks an `apt update` that runs meanwhile, and a run that stops leaves the suite as it was.
- **A publish of debs that stops shows as failed, or cancelled.** The next push to `main` completes it, or a rerun of that `deb-publish` run (`gh run rerun <run id>`) at once. A package a stopped run left in the pool, which no index lists, is overwritten when a run builds the same version and it differs, except in a suite with no `InRelease`, where the run ends.
- **What a suite holds is what its signed index lists,** never what is in the bucket: a deb carries no signature of its own, so a file put in the pool by anyone else is never listed.
- **The key,** `autark8s.asc`, is the file the hosts get for the RPMs, `RPM-GPG-KEY-autark8s` in the host collection's `autark8s_repo` role.
- **A release with no package has an empty suite,** which `apt update` accepts.

## Add or remove a release of a distribution

- **To add one,** add it to the distribution's line in `distributions.yaml`, and a base for it to `images/<distribution>-build-tools/Dockerfile`: a line `FROM <image>:<tag>@sha256:<digest> AS release-<release>`, which Renovate then keeps current. Every unit built for the distribution is published for it. A Debian or Ubuntu release is its codename, in both files.
- **To remove one,** take both lines out, and move the Dockerfile's `ARG RELEASE` to a release that stays. Nothing more is published for it, and what was published stays.

## Add a unit

1. Make its folder: the spec, `debian/` or both, what it packages, `unit.yaml`, a `sources` when what it is built from is made from the repository, which runs in the image with the folder to write them to, and a `test` when an install and a removal don't cover it. `test` runs as root in the image, with the distribution and the release as arguments.
2. Copy the workflow of a unit like it to `.github/workflows/<unit>-pkg-check.yaml`, and set the unit and its paths: its folder, and every other file its packages are built from, so that a pull request that changes one checks the unit. Add the file to the `self-repository` list in `.github/zizmor.yml`.
3. Call it from `ci.yaml`, in `changes`, a job and `gate`, and from `rpm-publish.yaml`, `deb-publish.yaml` or both, by the formats it has, in `changes`, a job named as the unit and the `needs` of `publish`. Until then that workflow fails and publishes nothing, for any unit (`require-checks`).
