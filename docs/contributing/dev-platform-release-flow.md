# Releasing the dev platform

How a new version of the dev platform's package, `autark8s-dev`, reaches the machines that run it. For maintainers. The package has its own version, apart from autark8s's releases ([release-flow.md](release-flow.md)), and gets no release note: it is a contributor's tool.

## 1. How it is released

- **The version is in two files:** `Version` in `packaging/autark8s-dev/autark8s-dev.spec`, and the top entry of `packaging/autark8s-dev/debian/changelog`.
- **A merge to `main` publishes.** `rpm-publish.yaml` and `deb-publish.yaml` build the package for each distribution, run its check, and publish, signed, every version `rpm.autark8s.org` and `deb.autark8s.org` lack. No tag and no manual step.
- **A change to `dev-platform/` alone publishes nothing.** The repositories already hold that version, so the change waits for the next version.
- **A published version is never replaced.** A mistake is fixed by the next version.

[packaging/README.md](../../packaging/README.md) has the scripts, the repositories and the key.

## 2. When to release

When a machine that installs the package needs a change that is on `main`: the test rig, a contributor's workstation, or a live proof that runs on the installed package ([dev-platform-tests.md](dev-platform-tests.md)). A change proven on a source build needs no release for its own pull request.

## 3. What to do

1. **See what the version brings:** the changes to the dev platform since the last version.

   ```sh
   git log --oneline "$(git log -1 --format=%h -- packaging/autark8s-dev/autark8s-dev.spec)"..origin/main -- dev-platform packaging/autark8s-dev
   ```

2. **Choose the next version.** Every version stays published, so a number is used once.
3. **On a branch, change the two files:**
   - the spec: `Version`, and a `%changelog` entry at the top, one line for each change a user notices;
   - `debian/changelog`: the same entry at the top, in its format.
4. **Open the pull request,** titled `chore(dev-platform): autark8s-dev <version>`. The package check builds and installs the package on each distribution. Say in the description that merging publishes.
5. **Merge it.** The two publish workflows run on `main`.
6. **Check that it is published,** once both workflows have passed:

   ```sh
   dnf --refresh repoquery --repo 'autark8s*' autark8s-dev # Fedora, AlmaLinux
   apt update && apt policy autark8s-dev                    # Debian, Ubuntu
   ```

7. **Upgrade the machines that run it:** `sudo dnf upgrade --refresh autark8s-dev`, or `sudo apt upgrade`. On the test rig, ask the other sessions first ([live-proofs.md](live-proofs.md)): the upgrade restarts the network daemon and each user's engine.

## 4. A local build is not a release

`packaging/build-unit --local` makes a package whose release ends in `.local.<time>`, for trying a checkout ([packaging/README.md](../../packaging/README.md#build-and-check-a-unit)). `dnf` keeps it over a published version with the same number. On a shared machine, put the published package back when the trial is over, and tell the other sessions when you install one.
