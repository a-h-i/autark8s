# Releasing the dev platform

When and how a maintainer releases a new version of the dev platform's package, `autark8s-dev`.

The package is one of the units in `packaging/`. How a unit's version is changed, built, checked, signed and published is in [packaging/README.md](../../packaging/README.md#release-a-package), and is not repeated here. This page has what is particular to the dev platform.

## 1. What a release is

- **A new package version, merged to `main`.** The merge publishes it; there is no tag.
- **Apart from autark8s's releases** ([release-flow.md](release-flow.md)), with its own version and no release note: the dev platform is a contributor's tool.
- **A change to `dev-platform/` reaches no machine until a version carries it.** A machine with the published package keeps the code of the last version.

## 2. When to release

When a machine that runs the published package needs a change that is on `main`: the test rig, a contributor's workstation, or a live proof on the installed package ([dev-platform-tests.md](dev-platform-tests.md)).

A change to the dev platform's own code is proven on a source build ([live-proofs.md](live-proofs.md)), and needs no release for its own pull request.

## 3. What to do

1. **List what the version brings:**

   ```sh
   git log --oneline "$(git log -1 --format=%h -G'^(Version|Release):' origin/main -- packaging/autark8s-dev/autark8s-dev.spec)"..origin/main -- dev-platform packaging/autark8s-dev
   ```

2. **Change the version,** as [Release a package](../../packaging/README.md#release-a-package) says. The changelog entry has one line for each change a user of the dev platform notices, and what they must do to take it, such as `autark8s-dev namespace up`. A refactor, a test or a page gets no line.
3. **Open the pull request,** titled `chore(dev-platform): autark8s-dev <version>`, and say in it that merging publishes. A published version is never replaced, so read the entry before the merge.
4. **After the merge,** wait for `rpm-publish` and `deb-publish` on `main`, then see the version in the repository:

   ```sh
   dnf --refresh repoquery --repo 'autark8s*' autark8s-dev
   ```

5. **Upgrade the machines that run it,** as [the dev platform's README](../../dev-platform/README.md) says. On the test rig, ask the other sessions first ([live-proofs.md](live-proofs.md)): the upgrade restarts the network daemon and each user's engine.

## 4. A local build is not a release

A build with `--local` ([Build and check a unit](../../packaging/README.md#build-and-check-a-unit)) goes over the published package with the same version, and `dnf upgrade` leaves it there. On a shared machine, tell the other sessions when you install one, and put the published package back when the trial is over:

```sh
sudo dnf --refresh downgrade autark8s-dev
```

A package tried before its release, such as CI's build of the release's pull request, has the published version itself. Once that is published, put it in place with:

```sh
sudo dnf --refresh reinstall autark8s-dev
```

- **Every user's root stays in the system trust store,** and servers and services run on. `dnf remove` would take the roots out ([Remove it](../../dev-platform/README.md#remove-it)).
- **Both restart the network daemon and each user's engine,** as an upgrade does.
