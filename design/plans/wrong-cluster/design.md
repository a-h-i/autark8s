# Design

Status: draft

The problem is in [#1065](https://github.com/a-h-i/autark8s/issues/1065). Why it is built this way is in [decisions.md](decisions.md).

## Goals

- Two projects never share a cluster's `kubeconfig`, `talosconfig` or `build/`, whatever their clusters are called.
- No page and no person spells the folder.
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
- **`project.txt` lies under `<path-hash>/`,** mode 0600, and holds the whole path: the name gives only its last part, and `项目` only `______`. No cluster can have its name, since a cluster's name has no dot.
- **One place makes the runtime folder:** `Cluster` in `cli/internal/runtimedir`. Every command that writes a decrypted file already goes through it, and it already has the project's root, so no caller changes. Every level it makes has mode 0700.
- **`cluster kubeconfig --oidc` gets the same levels** and its own `project.txt`: `~/.config/autark8s/<project-name>/<path-hash>/<cluster>/kubeconfig-oidc`. The rule for the two levels is written once, for both.
- **The OpenTofu module does not change:** no byte that a shell, `KUBECONFIG` or Helm reads as its own gets into the levels.

## The command

```sh
autark8s cluster runtime-folder <cluster>
```

- **It prints the cluster's runtime folder,** as a bare path and nothing else on stdout, as `cluster talosconfig` does. Like its neighbours `talosconfig` and `kubeconfig`, it is named after what it gives, in the words the docs use.
- **It makes the folder when it is missing,** so a page can write into it at once. On macOS that makes the RAM disk too, as the other commands do.
- **It needs no age key, no host and no cluster that answers.** It fails, with nothing on stdout, outside a project, for a cluster the topology doesn't have, and when the runtime folder is not in memory.
- **It has no `--oidc`.** That folder is on disk and must not be offered for a snapshot, no page needs it, and `cluster kubeconfig --oidc` prints the file's path.

**The pages use it:** `talosctl -n <ip> etcd snapshot "$(autark8s cluster runtime-folder <cluster>)/etcd.snapshot"`. It is right on macOS too, so the lines that set `XDG_RUNTIME_DIR` there go. The replace runbook, which takes the folder from the talosconfig's path, changes to it as well, so that there is one way.

## An adopter who upgrades

| They have                                                  | What happens                                                                                                                                                                                      | What they do                                                                              |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| An open shell with `KUBECONFIG` or `TALOSCONFIG`           | It goes on using the old file, which may be another project's, until its certificate ends (12 hours by default) or the folder goes. A project still on an older CLI can still overwrite that file | Run the `eval` and the `export` again in every open shell                                 |
| An etcd snapshot in the old folder                         | The restore page looks in the new folder, finds none and says `STOP`                                                                                                                              | Move it to the new folder, or to a place of their own                                     |
| A `cluster sync` that failed between an ISO and its upload | The ISO is not built again, and the upload looks for it in the new folder: each retry fails                                                                                                       | Run the sync to its end before the upgrade                                                |
| A shell profile with the path of `kubeconfig-oidc`         | It goes on using the old file, which does not expire                                                                                                                                              | Run the command again, and put the new path there                                         |
| A script that spells the old folder                        | It finds an old file or none                                                                                                                                                                      | Take the folder from `cluster runtime-folder`, or the file from the command that makes it |
| Old files                                                  | On Linux they go when the last session ends, on macOS at a reboot or an eject. `kubeconfig-oidc` stays                                                                                            | Remove the old **files**, not the folder: see below                                       |

- **The old files are `kubeconfig`, `talosconfig`, `build/`, a snapshot and `kubeconfig-oidc`, directly in `autark8s/<cluster>/`.** For a project whose folder is called as a cluster, such as `demo`, `autark8s/demo/` is also the new `<project-name>` level. The two live side by side ([seen](findings.md#the-chosen-shape)), but removing the folder would remove the new files too. The release note names the files.
- **The CLI does not remove the old files:** they may be the only snapshot, or belong to a project still on the older CLI.
- **The release note is `Fixed`, in the next v0.2 patch,** with the steps above in its body.
- **`autark8s update` rewrites the two texts a project holds that spell the folder:** a rule in its `AGENTS.md` and a description in each `tofu/clusters/<cluster>/main.tf`. The new words name no path: "in memory, under `autark8s/` in the runtime folder". The step is registered under the release that carries the change (`cli/internal/update/snapshot.go`).

## Iterations

### 1. Two projects never share a cluster's files

- **Outcome:** two trial projects that both followed the quickstart each keep their own `demo`.
- **Holds:** the two levels and `project.txt`, in the runtime folder and under `~/.config`; `cluster runtime-folder`; every page, stage, workflow and project file in [findings.md](findings.md#every-place-that-spells-the-folder); the update step; the release note. Closes #1065.
- **Why one pull request:** without the pages, the new name breaks the snapshot step of four of them, since `talosctl` would write into a folder that is not there. No page changes before the fix.
- **Shown by:**
  1. **A test with two projects,** on the built command, both with a cluster `c` and one runtime folder: after both ran `cluster talosconfig`, the first path still holds the first project's endpoint, and each project's `tofu` got its own build folder. The same for `--oidc`. It fails today ([seen](findings.md#the-fault-with-two-projects)). It runs on every change.
  2. **A test of the name** for a path with a `-`, a space, a `:`, a `;`, a comma, letters outside ASCII and more than 255 bytes, and for a link that is pointed at another project; and that `project.txt` gives the path back.
  3. **A test of the command,** without an age key: it prints the folder `cluster talosconfig` writes to, and nothing on stdout when it fails.
  4. **One live run with two clusters on `barn`,** recorded on #1065. Two `tests/e2e/run cluster --keep`, then the commands of both projects with one shared `XDG_RUNTIME_DIR`: fetch A's kubeconfig in shell A, B's in shell B, then in shell A read an object that exists only in A. With the CLI of `main`, shell A must reach B; with the fix, A.
  5. **In that run, `cluster sync` with the fix on a cluster made with `main`'s CLI** says that nothing changed.
- **Watch:**
  - Both copies of the fixture share one CA, so cluster B accepts A's certificate. Judge by an object, never by a refused sign-in.
  - Two runs need about 52 GiB of free memory (26 GiB each, `tests/e2e/lib.sh:312`), and `barn` had 51 on 2026-12-23: wait for other runs to end. With one cluster and a second project that is only files, the run shows shell A losing its cluster, not reaching the wrong one.
  - The stages keep their private runtime folder: it goes with the run, snapshot included. It is no longer needed against this fault.
  - [#1054](https://github.com/a-h-i/autark8s/pull/1054) and [#1081](https://github.com/a-h-i/autark8s/pull/1081) change the same pages and stages and add more. Start after they merge, and search again.
  - Two tests look for a left-over private folder with a pattern on the old path (`cluster_bootstrap_test.go:85`, `cluster_sync_test.go:123`): unchanged, they pass whatever is left.
  - A command that fails inside `"$(…)/etcd.snapshot"` leaves `/etcd.snapshot`, which only root can write, and `talosctl` then fails; `ls "$(…)/"` lists `/`. A page that goes on to use the folder more than once sets a variable with `&&` first.
  - No page loses its `KUBECONFIG=/dev/null` line: those are for #1061.

### 2. A failed command leaves no other cluster in the shell

[#1061](https://github.com/a-h-i/autark8s/issues/1061), an iteration of its own after this one ([decided](decisions.md#1065-and-1061-are-separate-iterations)). Designed when it is reached. What iteration 1 keeps open for it:

- The folder's path needs no decryption and no answer from the cluster, so a command that fails later can still name it.
- `cluster kubeconfig` still prints one `export` line and `cluster talosconfig` one path, and nothing else on stdout.
- A failed command does not touch the files in the folder. Whether it should is #1061's to say.
- The pages no longer take the snapshot's folder from `TALOSCONFIG`, so whatever a failed `cluster talosconfig` leaves there, `/dev/null` included, can't send a snapshot elsewhere.

## Calls made without the user

1. `<project-name>` is the last part of the project's folder, made safe and cut at 64 bytes; `<path-hash>` is 16 digits long.
2. The links in the project's path are resolved.
3. `project.txt` stays, under `<path-hash>/`.
4. The command is `cluster runtime-folder`, it makes the folder, and it has no `--oidc`.
5. The CLI leaves the old files alone, and the release note says what to do.
6. The two-cluster run is done once by hand: the test covers the fault on every change, and a stage with two clusters would cost 52 GiB each time.

## Accepted

- A project removed and another made at the same path have the same folder: the path is what tells projects apart.
- A snapshot taken in one checkout is not in the folder of another checkout of the same project.
- A project that is moved gets a new folder and leaves its snapshot in the old one, whose `project.txt` still says where it was.
- Two paths with the same 64 bits of hash and the same name would share a folder. That does not happen by accident, and nothing checks for it.
