# Design

Status: approved 2026-12-24

The problem is in [#1065](https://github.com/a-h-i/autark8s/issues/1065). Why it is built this way is in [decisions.md](decisions.md).

## Goals

- Two projects never share a cluster's `kubeconfig`, `talosconfig` or `build/`, whatever their clusters are called.
- Decrypted files stay in memory, readable only by their owner.

## The folder

```text
today  <runtime folder>/autark8s/<cluster>/
then   <runtime folder>/autark8s/<project-name>/<path-hash>/<cluster>/

       autark8s/my-project/c7e2f75b53b97886/project.txt        /home/user/my-project
       autark8s/my-project/c7e2f75b53b97886/demo/kubeconfig
```

- **`<project-name>` is the last part of the project's folder,** since a project has no name of its own ([findings](findings.md#a-project-has-no-name-of-its-own)). ASCII letters, digits, `.`, `_` and `-` stay, any other byte becomes `_`, and it is cut at 64 bytes. It is there to be read, and tells nothing apart.
- **`<path-hash>` tells projects apart:** the first 16 hexadecimal digits of the SHA-256 of the project's whole path.
- **Both come from the path with its links resolved.** A link that is pointed at another project later must not carry the first one's folder.
- **`project.txt` lies under `<path-hash>/`,** mode 0600, and holds the whole path and a newline. Every command that makes the folder writes it, as a new file renamed into place, since two commands can run at once. It is there because the name gives only its last part, and `项目` only `______`. No cluster can have its name, since a cluster's name has no dot.
- **One place makes the runtime folder:** `Cluster` in `cli/internal/runtimedir`. Every command that writes a decrypted file already goes through it, and it already has the project's root, so no caller changes. Every level it makes has mode 0700.
- **`cluster kubeconfig --oidc` gets the same levels** and its own `project.txt`: `~/.config/autark8s/<project-name>/<path-hash>/<cluster>/kubeconfig-oidc`. The rule for the two levels is written once, for both, and they have mode 0700 there too.
- **The OpenTofu module does not change:** no byte that a shell, `KUBECONFIG` or Helm reads as its own gets into the levels.

## An adopter who upgrades

Iteration 1 moves nothing. This is for iteration 2.

| They have                                                  | What happens                                                                                                                                                                                      | What they do                                                                                                                                              |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| An open shell with `KUBECONFIG` or `TALOSCONFIG`           | It goes on using the old file, which may be another project's, until its certificate ends (12 hours by default) or the folder goes. A project still on an older CLI can still overwrite that file | Run the `eval` and the `export` again in every open shell                                                                                                 |
| An etcd snapshot in the old folder                         | The restore page looks in the new folder, finds none and says `STOP`                                                                                                                              | Move it to the new folder only if they know which project took it, since the old folder was shared. Otherwise take a new one while the cluster is healthy |
| A `cluster sync` that failed between an ISO and its upload | The ISO is not built again, and the upload looks for it in the new folder: each retry fails                                                                                                       | Run the sync to its end before the upgrade. After it: move this project's `build/<vm>/` to `build/` in the new folder, and sync again                     |
| A shell profile with the path of `kubeconfig-oidc`         | It goes on using the old file, which does not expire                                                                                                                                              | Run the command again, and put the new path there                                                                                                         |
| A script that spells the old folder                        | It finds an old file or none                                                                                                                                                                      | Take the folder from `cluster runtime-folder`, or the file from the command that makes it                                                                 |
| Old files                                                  | On Linux they go when the last session ends, or at a reboot for a user with lingering on; on macOS at a reboot or an eject. `kubeconfig-oidc` stays                                               | Remove the old **files**, not the folder: see below                                                                                                       |

- **The old files are `kubeconfig`, `talosconfig`, `build/`, a snapshot and `kubeconfig-oidc`, directly in `autark8s/<cluster>/`.** For a project whose folder is called as a cluster, such as `demo`, `autark8s/demo/` is also the new `<project-name>` level. The two live side by side ([seen](findings.md#the-chosen-shape)), but removing the folder would remove the new files too. The release note names the files, `etcd-before-move.snapshot` among them, and both places: `$XDG_RUNTIME_DIR` on Linux, `/Volumes/autark8s-runtime` on macOS.
- **The CLI does not remove the old files:** they may be the only snapshot, or belong to a project still on the older CLI.
- **The release note is `Fixed`, in the next v0.2 patch,** with the steps above in its body.
- **`autark8s update` has nothing to do for it:** iteration 1 has already taken the folder out of the project's texts.

## Iterations

Iterations 1 and 2 deliver #1065. Iteration 1 is built: the pages ask `autark8s cluster runtime-folder` for the folder ([secrets](../../secrets.md#1-the-rules)), so iteration 2 moves it without touching them. Both fit one v0.2 patch, and 2 is never released without 1.

### 2. Two projects never share a cluster's files

- **Outcome:** two trial projects that both followed the quickstart each keep their own `demo`.
- **Holds:** the two levels and `project.txt`, in the runtime folder and under `~/.config`; the help of `kubeconfig --oidc`; `design/secrets.md`; a row in `.agents/review-boards/guarantees.md` that names the test of two projects; the `Fixed` note with the upgrade steps. No page changes. Closes #1065.
- **Shown by unit tests of `Cluster`, whole, with `base` swapped.** `base` keeps its own tests. `Cluster` calls it through a package variable, `var base = findBase`, which a test sets to a function that returns a temporary folder, and puts back in a cleanup, as the tests do for `goos` and `volumes`. There is no `findmnt` answer and no project ([decided](decisions.md#unit-tests-show-it-and-no-live-run)). `Proven live: no`, with that reason.
  1. **Two projects:** two roots with the same last part and one cluster name give two folders. A fix that uses the name without the hash fails it.
  2. **The name,** for a last part with a `-`, a space, a `:`, a `;`, a comma, letters outside ASCII and more than 64 bytes, and for a link that is pointed at another project.
  3. **`project.txt`** gives the path back.
  4. **The modes:** every level exists with 0755 first, and is 0700 afterwards; `project.txt` is 0600.
- **What the swap costs:** tests that set a shared variable can't run in parallel ([#1130](https://github.com/a-h-i/autark8s/issues/1130)).
- **The `--oidc` place** has no `base` to swap and gets no test of its own: it uses the same rule for the two levels, and review reads it.
- **A sync after the upgrade changes nothing:** `build_dir` is in no value a plan compares. No module test holds that today; it was [run once](findings.md#other-facts-the-design-rests-on) on the module with a mocked provider.
- **Watch:** two tests look for a left-over private folder with a pattern on the old path (`cluster_bootstrap_test.go:85`, `cluster_sync_test.go:123`): unchanged, they pass whatever is left.

### 3. A failed command leaves no other cluster in the shell

[#1061](https://github.com/a-h-i/autark8s/issues/1061), an iteration of its own after this one ([decided](decisions.md#1065-and-1061-are-separate-iterations)). Designed when it is reached. What iterations 1 and 2 keep open for it:

- The folder's path needs no decryption and no answer from the cluster, so a command that fails later can still name it.
- `cluster kubeconfig` still prints one `export` line and `cluster talosconfig` one path, and nothing else on stdout.
- A failed command does not touch the files in the folder. Whether it should is #1061's to say.
- The pages no longer take the snapshot's folder from `TALOSCONFIG`, so whatever a failed `cluster talosconfig` leaves there, `/dev/null` included, can't send a snapshot elsewhere.

## Calls made without the user

The maintainer approved the plan with them.

1. `<project-name>` is the last part of the project's folder, made safe and cut at 64 bytes; `<path-hash>` is 16 digits long.
2. The links in the project's path are resolved.
3. `project.txt` stays, under `<path-hash>/`.
4. The CLI leaves the old files alone, and the release note says what to do.
5. `autark8s update` rewrites the description of `build_dir` in a project's `main.tf`, unless its line was edited ([why](decisions.md#update-rewrites-the-description-of-build_dir)).

## Accepted

- A project removed and another made at the same path have the same folder: the path is what tells projects apart.
- A snapshot taken in one checkout is not in the folder of another checkout of the same project.
- A project that is moved gets a new folder and leaves its snapshot in the old one, whose `project.txt` still says where it was.
- Two paths with the same 64 bits of hash and the same name would share a folder. That does not happen by accident, and nothing checks for it.
- On macOS, a project reached as `~/Repos/x` and as `~/repos/x` may get two folders. A snapshot taken in one shell is then not found in the other, and the restore page says `STOP`.
- The RAM disk on macOS has 64 MiB. Projects that overwrote each other's snapshot now each keep one, so it fills sooner, and a command that finds it full fails.
- `~/.config/autark8s/` keeps a folder for each checkout that ran `--oidc`. It holds no secret.
