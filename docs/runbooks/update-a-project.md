# Updating a project to a newer release

- **The goal:** the project, its clusters and its hosts run a newer release of autark8s.
- **Triggered by:** a new release, which its notes on [the GitHub release](https://github.com/a-h-i/autark8s/releases) announce, or a fix the project needs.

`autark8s update` moves the project's files; it never touches a cluster or a host and pushes nothing. The deploy is the merge of its branch and the steps the release notes give. Run every command from the project's root. If a result is not what a step says, stop. Before the merge, don't merge. If it was `update` that stopped on a version, [when `update` stops](#when-update-stops) says how to go on or give up. After the merge, answer no when a command asks. [Troubleshooting](../troubleshooting/README.md) lists its pages by what you see.

A v0.0 project's CLI has no `update`: its first update needs v0.1's or a newer CLI, so start with [section 1](#1-the-first-update-of-an-older-project). Any other project starts at [section 2](#2-the-update).

## 1. The first update of an older project

It needs the GitHub CLI (`gh`), installed and logged in. A v0.0 project's CLI doesn't know `update`, so the CLI of the release these docs describe, `@AUTARK8S_TAG@`, is started by hand. From then on, the project's own CLI runs `update`. Check that the release workflow built the archive before you run it.

1. **Download the CLI's archive** of `@AUTARK8S_TAG@` for your machine (`<os>` is `linux` or `darwin`; `<arch>` is `amd64` or `arm64`) into a fresh private directory:

   ```sh
   cli_dir="$(mktemp -d)" &&
     printf '%s\n' "$cli_dir" &&
     gh release download @AUTARK8S_TAG@ --repo a-h-i/autark8s --pattern 'autark8s-*-<os>-<arch>.tar.gz' --dir "$cli_dir"
   ```

2. **Verify it** against the release workflow and the release's tag:

   ```sh
   gh attestation verify "${cli_dir:?}"/autark8s-*-<os>-<arch>.tar.gz --repo a-h-i/autark8s \
     --signer-workflow a-h-i/autark8s/.github/workflows/release.yaml --source-ref refs/tags/@AUTARK8S_TAG@
   ```

   - Expected: it exits with status 0 (in a terminal it prints `Verification succeeded!`). Anything else, stop, and don't run it: [a failed check](#what-update-verifies) says what to do.

3. **Unpack and run that CLI** from the project's root, then remove `"$cli_dir"`:

   ```sh
   tar -xzf "${cli_dir:?}"/autark8s-*-<os>-<arch>.tar.gz -C "${cli_dir:?}" &&
     "${cli_dir:?}"/bin/autark8s update &&
     rm -rf -- "${cli_dir:?}"
   ```

   - That run is `update` itself: what section 2 says from its step 2 on is what it does.
   - If `update` stops, `"$cli_dir"` stays: in a new shell, set `cli_dir=<printed path>` first, then run `"${cli_dir:?}"/bin/autark8s update --continue` or `--abort` instead of the `mise exec` commands it prints, and remove it with `rm -rf -- "${cli_dir:?}"` once the update ends.
   - If the path is unknown or the directory is gone before you resume, repeat steps 1 and 2 and unpack the archive (`tar -xzf "${cli_dir:?}"/autark8s-*-<os>-<arch>.tar.gz -C "${cli_dir:?}"`) first.

## 2. The update

1. **A clean tree:**
   - Commit or stash changes to tracked files.
   - Commit, stash (`git stash -u`) or move out every untracked file where an update writes: in `ansible/`, `dashboards/`, `kubernetes/`, `tofu/` and `topology/`, and `mise.toml`, `autark8s.yaml`, `AGENTS.md`, `.gitignore`, `.gitleaks.toml` and `.sops.yaml`. Other untracked files, and ignored ones, don't count, except mise's own under `.mise/` (step 2).
2. **Run it:**

   ```sh
   autark8s update
   ```

   - It moves the project to the newest full release GitHub lists. `--to <release>` names another, newer one, a release candidate too.
   - It takes each full release between the pinned one and the target, patches too, then the target: from v0.2.0 to v0.4.0, it takes v0.2.1, v0.3.0 and v0.4.0, with any other patch released between them.
   - It runs the target's CLI when the running one isn't it, after it has verified that CLI ([what it verifies](#what-update-verifies)).
   - It writes `.mise/autark8s.toml` (the release's versions of the tools the CLI runs and of mise) and makes `mise.toml` include it.
   - It also writes `.mise/conf.d/autark8s-completion.toml`, which sets up Tab completion and turns on mise's `experimental` setting.
   - It replaces both files whole: don't edit them.
   - Everything else in `mise.toml` stays.
   - If mise is older than required, `mise lock` stops and names it: update mise, then run `autark8s update --continue`.
   - A tool you pin in `[tools]` of `mise.toml` wins over the release's pin, with every option of it. The update leaves it and names it each time: remove the pin to go back to the release's version. It doesn't name a tool pinned by another file you include.
   - **Updating from before v0.2.0:** it puts `.mise/autark8s.toml` in place of the platform's `include`, and removes the tools archive: its alias, its download options, its release-age exemption and the starter's comments about it. It removes a string `prettier` pin in `[tools]` when it replaces the platform's `include`: pin it again to hold a version. Resolve conflicting release pins first.
   - The updater runs `mise lock` in the project on the update branch. It regenerates any untracked `mise.lock` (an untracked lock is disposable and can be regenerated with `mise lock`). An ignored lock stays outside Git. Otherwise the release commit includes the generated lock.
   - Mise can prune whole version folders in `.mise/locks/`. The updater checks for local files before running mise. Move any reported local dependency files outside the project. Remove ignore rules that cover `.mise/autark8s.toml`, `.mise/conf.d/autark8s-completion.toml` or files under `.mise/locks/`, and commit that edit yourself after the update: the release commit leaves it out. The release commit includes every dependency file mise wrote, changed or removed there, for the release's tools and your own: review them.

3. **What it refuses,** before it makes the branch or changes a file:
   - uncommitted changes to tracked files, which it lists;
   - untracked files where it writes, which it lists: `--abort` could not bring them back;
   - a pin on a folder (a development checkout, or a cluster's modules at a path): the project follows that checkout and can't be updated;
   - pins that name different releases: it lists each pin with its release. Make them name one, then run it again;
   - `--to` naming a release GitHub doesn't list, or an older one;
   - a release in the range that GitHub no longer lists: it names that release and the two it falls between;
   - when `v0.3.0` is the first step (starting on the last `v0.2` release), before verifying or branching: any cluster that still has retired `v0.1` DNS kustomization entries, or `dns.tf` beside `dns.infra.provider` or `DNS_DOMAIN`/`ACME_EMAIL` in `kubernetes/settings/dns-vars.yaml`.
4. **The branch:** `deps/autark8s`, made from `HEAD` and checked out; `deps/autark8s-1`, `-2`, … when the name is taken.
5. **One commit per version,** `chore(deps): update autark8s to vX.Y.Z`. Each commit moves every pin of its release, in every cluster: `mise.toml`, `.mise/autark8s.toml`, `ansible/requirements.yml`, each cluster's OpenTofu modules and each cluster's `OCIRepository`. A version whose release needs more also adds a file, writes a block or a setting into a file, as its notes say. Everything else in a file keeps its values and comments, though some versions also change a YAML file's blank lines and indentation. An adopter with another commit convention rewords the commits before merging.
   - **A missing `ansible/requirements.yml`** is written anew, as a new project has it, and the output says so. Collections of your own are not in it: add them again. `--abort` removes the file. Where git ignores that path, or `ansible` is a link, `update` writes nothing and says why.
   - **Updating through `v0.2.0`:** when `update` writes `kubernetes/settings/repo-vars.yaml` anew from `repo.url` in `autark8s.yaml`, hand-added comments, labels or extra documents are not kept, and `update` says so (git keeps the earlier text only if committed).
   - **The versions of the platform's core parts in your files:** the last commit, the target's, also raises the ones older than a new project's. They are the Ansible collections in `ansible/requirements.yml` and the `mikefarah/yq` image (tag, and digest when one is set) in each cluster's `apps/lgtm/alertmanager-patch.yaml`. Only where the starter has them: in that second file, the `render-configs` container. A container you added or renamed is yours, and so is the version of every app you deploy, Forgejo too, and every database's ([how we ship apps](../../design/apps.md)).
   - **The Ansible collections come from GitHub,** so that an install needs no Ansible Galaxy. An entry from Galaxy with one exact version, not newer than a new project's, becomes its GitHub repository at the commit of a release, with the version in a comment beside it. Your comments and the order stay. When it moves one, it also adds `community.library_inventory_filtering_v1`, which `community.general` depends on. Later updates compare that version, and change the commit and the comment together.
   - **The `ansible-deps` task gets `--no-deps`,** without which `ansible-galaxy` still asks Galaxy, when its command is the one `autark8s init` wrote, every collection of a new project comes from GitHub, and the list has none of your own. Otherwise `update` leaves the task and says what to change. With `--no-deps`, a collection you add needs its dependencies in the list too.
   - **The `ansible-deps` task names `ansible/collections` as its collections path,** so that `ansible-galaxy` does not warn about a folder the host commands do read. Only a command that is still the one `autark8s init` wrote changes, and an `ANSIBLE_COLLECTIONS_PATH` of your own wins. A `collections_path` in an `ansible.cfg` does not apply to this task, as it does not to the host commands.
   - **The OpenTofu providers of the platform's modules** (talos, libvirt and sops): the last commit also sets them, in `versions.tf` and `.terraform.lock.hcl` of each cluster whose modules come from a release, to the versions those modules need. It changes them in either direction, since the modules take one exact version of each. Your other providers, their checksums, the backend and your comments stay as they are, except a comment inside a lock entry that is replaced.
     - **A root with no lock file** gets a new project's when it needs no provider but these. Otherwise `update` names the providers to lock: run the `tofu init` it prints, and commit the file.
     - **It leaves a root, and says what to do,** when it can't change both files: one is a link or is used by another root, git does not track it, a file can't be read, or the versions are in another file or not written as plain values.
     - **Your own Renovate** should leave these three providers alone: a version the modules don't take stops `tofu init`.
   - **Your own Renovate** doesn't raise a collection pinned by a commit unless you give it a rule for that: `update` does.
   - It never lowers the version of a collection or of the `yq` image, and adds no other collection. To stay on an older version, set it back after each update.
   - It leaves, and names in its output, what it can't compare or what is yours: a range or a branch, a collection from another source, newer than a new project's on Galaxy, or with no version of its own or beside its commit, an image from another registry or name, and a file git does not track, unless the update already changed it for the release's pins.
6. **A version deployed on its own ends the update.** The merge moves the clusters straight to the branch's last version, skipping those between. A release that can't be skipped says so in its notes. `update` commits it and stops there, even when the target is later, and says why. Then:
   1. Merge the branch ([section 3](#3-merging-and-what-moves-when)).
   2. Deploy that release as its notes say.
   3. Run `autark8s update` again: it goes on from the merged state to the target.

   The same clean early end applies when `update` reaches the `v0.3.0` DNS migration gate after committing earlier versions (starting on `v0.1` or an earlier `v0.2` release): `update` finishes cleanly at the last `v0.2` release (clearing `.git/autark8s-update/`, offering the tool and dependency installs as step 8 describes, and printing the release-notes links); merge the branch, migrate those clusters, and then run `autark8s update` again.

7. **A stop:** a step or a commit of a version can need you or fail. `update` then stops: fix the cause, then `--continue` retries it and goes on, or `--abort` puts the project back on the branch and commit where `update` started and deletes the update branch. [When `update` stops](#when-update-stops) says how.
8. **The end:** `update` asks to run `mise install` and `mise run ansible-deps`, which install the tools and collections the new pins name; `--apply` answers for you without asking (`--yes` in a v0.1.0 CLI, which starts the update to v0.2.0). A refusal leaves the commits as they are and prints both commands. Then it prints each version's release-notes link.
9. **Read each version's notes.** What to run on clusters and hosts, and what a release changes for you, is there.

### Special cases

- **A release candidate** is taken only as the target, and makes every change its release makes. From a candidate, a later candidate or the release moves only the pins, unless it changes something the candidate didn't.
- **A patch of an older line** is a release like any other: `update` takes every full release between the pin and the target, in version order, so from v0.0.3 to v0.2.1 it takes v0.0.4 on the way. The target's CLI runs the update, so a target before v0.2.1 keeps that release's behaviour: it skips a patch of an older line made on that line's release branch, as v0.1.0 skips v0.0.4. `--to` can end at such a patch: with v0.2.0 out, `--to v0.1.1` takes v0.1.1. It can't end at a v0.0.x patch, as v0.0.x's CLI has no `update`: take one by hand, as its release notes say, or pass it on the way to a later release.

## When `update` stops

A step of a version can need you or fail: a file it could not merge, a step that exits with an error, or a commit hook that refuses the commit. `update` then stops with that version's changes in the working tree, uncommitted unless the commit hook was the only failure, and the versions before it committed on the branch. It exits with status 1, installs nothing and prints no release notes. Interrupting `update` (Ctrl-C, `SIGTERM` or `SIGHUP`) waits for any active mutating `git` command, prints `autark8s: interrupted` (with `: <reason>` when a step adds one), and exits `130` (or `0` if the work already finished). While applying a version, it stops before the next step and saves state so you can run the `--continue` or `--abort` command it prints; for an interrupted `mise install` or `mise run ansible-deps` after state is cleared, run those commands yourself (section 2, step 8). It prints the version, the branch, each file to fix with why (`conflict` for a merge it could not do, or the step's own words), and two commands, naming the CLI you started the update with; if a step fails after an earlier merge conflict, it prints `failed at <v>` instead of `stopped at <v>` and still lists the conflicted files:

```text
stopped at v0.2.2 on branch deps/autark8s; committed: v0.2.1
fix these files, then go on or give up:
  kubernetes/observability/apps/lgtm/alertmanager-patch.yaml: conflict
how to settle a conflict: https://autark8s.org/docs/latest/runbooks/update-a-project/
go on:   mise exec autark8s@v0.2.0 -- autark8s update --continue
give up: mise exec autark8s@v0.2.0 -- autark8s update --abort
```

1. **Fix the files.** In a file with a conflict, git's markers hold three versions of each part it could not merge: `<<<<<<< ours` is yours, `||||||| <release>` is the file as the release you came from shipped it, and `>>>>>>> <version>` as the version ships it. Keep what you need of both and delete the markers.
   - **`conflict: line <n> has …`** is a setting of yours that the version ended, in a file the update doesn't change. There are no markers: do what the line says. Only git-tracked non-Markdown files are searched, skipping `#` and `;` comment lines.
   - **`sops could not take out …`** says why: without the age key of one of the file's recipients, go on where that key is. For any other reason, such as a file that was edited without sops, sops' own message is above it.
2. **Go on** with the first command. Don't commit.
   - **After `stopped at` (or `failed at` when this version had already printed `stopped at`),** there is nothing to stage: it commits the version, with every other change to a tracked file, and goes on.
   - **After `failed at` for a version that had not printed `stopped at`,** it runs the version's steps again, commits the files they changed and whatever you staged, and goes on. It refuses, naming them, while a tracked file that no step changed has unstaged changes: `git add <file>` commits yours with the version, and `git stash push -- <file>` leaves it out, for `git stash pop` after the update. Name the files: a bare `git stash` takes the update's changes too. Your edit to a file that a step changed needs no staging and is committed with it, unless the step writes the file again, as it does `mise.lock`.
   - **Either way,** it names any file still unfixed, refuses a pin on a folder, and refuses when `HEAD` has moved since the stop; `git reset --soft <commit>`, the one it names, undoes your commits. A later version can stop again, and a version deployed on its own ends the update after `--continue` as it does after `update` (section 2, step 6).
3. **Or give up** with the second command. It discards the stopped version's changes: every file a step of that version changed or the stop named (including `conflict: line <n> has …` files), and your fixes to them, go back to what the last commit holds. It removes the files the version's steps created, checks out where the update started, and deletes the branch with its commits. It refuses, naming them, while any other tracked file differs from `HEAD`: commit, stash or undo your change first. A file still untracked at the stopped version stays, even one a step edited, unless a step created it.

- **Another `update` is refused** while one is stopped: it names the branch and the version, and prints the two commands. `--continue` and `--abort` with no update stopped are refused too, and take no `--to`.
- **Both run in the CLI of the release the update moves to,** as `update` does: an older CLI verifies the target's and hands the command to it.

## 3. Merging, and what moves when

What happens to the branch is yours: merge it, squash it, open a pull request, or leave it. `update` pushes nothing.

**Read the notes before you merge.** Where one says to sync a cluster before the merge, first finish a [Kubernetes upgrade](../procedures/upgrade-kubernetes.md) of it that is still open: that sync would otherwise [upgrade first](../../design/kubernetes-upgrades.md#what-sync-does-with-a-version) and then make the update's changes, and a stop is harder to read. Then sync on the update branch, with its tools (`mise install`). Make the edits it asks for first, and commit them with what sync wrote:

```sh
autark8s cluster sync <cluster>
git add kubernetes/ talos/ tofu/ topology/
git commit -m "chore: sync <cluster>"
```

- **Merge only after a sync that applied its plan,** or that said the cluster `matches its topology`. A sync you answered no to ends without an error too, and applied none of the plan. An applied sync may leave nothing to commit.
- **Until the merge, nobody syncs that cluster from `main`:** that puts back what `main` holds, and undoes your sync. To give the update up after it, do exactly that.

| What                                                | Moves when                                                                                                   |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| Every cluster's Kubernetes release                  | The branch is merged to the branch Flux follows (`main`): Flux fetches the new artifact on its next interval |
| Each cluster's OpenTofu modules and their providers | At `autark8s cluster sync <cluster>`: after the merge, unless the notes say before                           |
| The hosts' collection                               | `mise run ansible-deps` installs it; the hosts follow at their next `autark8s host` run                      |
| The tools                                           | `mise install` installs them                                                                                 |

Check: `mise run check`, then the release notes' own steps for each version.

## What `update` verifies

`update` writes the digests every cluster deploys, and runs a CLI, on your machine, before Flux checks anything. So it verifies a release first, and every check runs before a file changes.

- **The platform's artifact,** of every version in the range: the cosign signature on the digest `ghcr.io/a-h-i/autark8s/kubernetes:<version>` names, by the release workflow of `a-h-i/autark8s` run on that version's tag, at a commit GitHub shows on `main`, or on `release/vX.Y` for the version's own minor line. The digest written into each cluster's `OCIRepository` is the verified one.
- **The platform's OpenTofu modules,** of every version in the range, and of the release the project pins when the project pins them by `?digest=`: the cosign signature on the digest `ghcr.io/a-h-i/autark8s/tofu:<version>` names, by the same workflow. A module `source` on `ghcr.io` is pinned by that digest alone, `?digest=sha256:…`: OpenTofu refuses a source with both `?tag=` and `?digest=`. A source by digest must be the verified digest of the release the project pins, or `update` refuses it and lists it. A project made before v0.1.0 has its sources by `?tag=`; v0.1.0's commit replaces each with the verified `?digest=`.
- **The target CLI** before it runs. The same workflow must attest its build. Updates ending on a release that ships a tools archive also verify that archive.
- **A failed check** stops `update` with no branch made and every file as it was. It names the version, what failed and what cosign or GitHub said. No flag skips a check. A network that can't reach `ghcr.io` or `api.github.com` fails it too. **Don't go on with a release whose signature or attestation is refused:** someone else may have built it. If what cosign or GitHub said is about the network, fix that and run it again. Otherwise stay on the release you have, and report it privately, as [the security policy](../../SECURITY.md#reporting-a-vulnerability) says.
- **A cluster on a mirror:** its `OCIRepository` has no `verify` block, so its Flux checks nothing. For every version in the update range, patches included, `update` reads the digest the mirror's tag names, and writes it only when it equals the verified one on `ghcr.io`. The mirror must hold every version in the range, not only the ones a cluster deploys: when any digest differs, or the mirror can't be read for any version, it stops before any file changes. It warns at the start and at the end, naming the cluster and its artifact address: that cluster's Flux deploys each release unverified.
- **Modules on a mirror** keep their `?tag=`. `update` checks the mirror's tag the same way, and warns that OpenTofu fetches that cluster's modules unverified.
- **What it doesn't verify:** the Ansible collections, which `ansible-galaxy` fetches later and checks no signature of, and, on a mirror, what Flux deploys and OpenTofu fetches later.
