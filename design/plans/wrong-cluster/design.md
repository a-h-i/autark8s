# Design

Status: draft

The problem is in [#1065](https://github.com/a-h-i/autark8s/issues/1065). How a project's path becomes a name is open ([question 1](questions.md)). This page holds for every answer, and says where they differ.

## Goals

- Two projects never share a cluster's `kubeconfig`, `talosconfig` or `build/`, whatever their clusters are called.
- No page and no person spells the folder.
- Decrypted files stay in memory, readable only by their owner.

## The folder

```text
today  <runtime folder>/autark8s/<cluster>/
then   <runtime folder>/autark8s/<project>/<cluster>/
```

- **`<project>` is made from the project's folder, its links resolved.** A link that is pointed at another project later must not carry the first one's name.
- **One place makes it:** `Cluster` in `cli/internal/runtimedir`. Every command that writes a decrypted file already goes through it, and it already has the project's root, so no caller changes.
- **Every level it makes has mode 0700.**

**The sign-in kubeconfig has the same fault.** `cluster kubeconfig --oidc` writes `~/.config/autark8s/<cluster>/kubeconfig-oidc`, from the cluster's name alone. It gets the same `<project>` level ([question 3](questions.md)).

**With a hash in the name, a file says which project it is:** `<project>/project.txt` holds the project's path, in both places.

**Only if the path is escaped with `\` or kept as nested folders:** `tofu/modules/talos-vm/iso.tf:17` puts the build folder into a shell command as it is. An escaped name loses its backslashes there, so every project with a `-` in its path would fail to create a VM; a nested one fails with a space. The module then has to pass the folder in the command's `environment`, with a `tofu test` that applies the ISO's resource in such a folder. With the other names the module does not change.

## The pages

A page takes the folder from the path `cluster talosconfig` printed: `"${TALOSCONFIG%/*}/etcd.snapshot"`. The replace runbook already does this. It is right on macOS too, so the lines that set `XDG_RUNTIME_DIR` there go. No command is added ([question 2](questions.md)).

## An adopter who upgrades

| They have                                                  | What happens                                                                                                                                                                                      | What they do                                              |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| An open shell with `KUBECONFIG` or `TALOSCONFIG`           | It goes on using the old file, which may be another project's, until its certificate ends (12 hours by default) or the folder goes. A project still on an older CLI can still overwrite that file | Run the `eval` and the `export` again in every open shell |
| An etcd snapshot in the old folder                         | The restore page looks in the new folder, finds none and says `STOP`                                                                                                                              | Move it to the new folder, or to a place of their own     |
| A `cluster sync` that failed between an ISO and its upload | The ISO is not built again, and the upload looks for it in the new folder: each retry fails                                                                                                       | Run the sync to its end before the upgrade                |
| A shell profile with the path of `kubeconfig-oidc`         | It goes on using the old file, which does not expire                                                                                                                                              | Run the command again, and put the new path there         |
| A script that spells the old folder                        | It finds an old file or none                                                                                                                                                                      | Take the path from the command's output                   |
| Old files                                                  | On Linux they go when the last session ends, on macOS at a reboot or an eject. `kubeconfig-oidc` stays                                                                                            | Remove the old folder once nothing in it is needed        |

- **The CLI does not remove the old folder:** it may hold the only snapshot, or belong to a project still on the older CLI.
- **A release note is due,** with the steps above ([question 4](questions.md)).
- **`autark8s update` rewrites the two texts a project holds that spell the folder:** a rule in its `AGENTS.md` and a description in each `tofu/clusters/<cluster>/main.tf`. The new words name no path: "in memory, under `autark8s/` in the runtime folder". The step is registered under the release that carries the change (`cli/internal/update/snapshot.go`).

## Iterations

### 1. Two projects never share a cluster's files

- **Outcome:** two trial projects that both followed the quickstart each keep their own `demo`.
- **Holds:** the folder's name, for both kubeconfigs; every page, stage, workflow and project file in [findings.md](findings.md#every-place-that-spells-the-folder); the update step; the release note. Closes #1065.
- **Why one pull request:** without the pages, the new name breaks the snapshot step of four of them, since `talosctl` would write into a folder that is not there. No page changes before the fix.
- **Shown by:**
  1. **A test with two projects,** on the built command, both with a cluster `c` and one runtime folder: after both ran `cluster talosconfig`, the first path still holds the first project's endpoint, and each project's `tofu` got its own build folder. The same for `--oidc`. It fails today ([seen](findings.md#the-fault-with-two-projects)). It runs on every change.
  2. **A test of the name** for a path with a `-`, a space, a `:`, letters outside ASCII and more than 255 bytes, and for a link that is pointed at another project; and that `project.txt` gives the path back.
  3. **One live run with two clusters on `barn`,** recorded on #1065. Two `tests/e2e/run cluster --keep`, then the commands of both projects with one shared `XDG_RUNTIME_DIR`: fetch A's kubeconfig in shell A, B's in shell B, then in shell A read an object that exists only in A. With the CLI of `main`, shell A must reach B; with the fix, A.
  4. **In that run, `cluster sync` with the fix on a cluster made with `main`'s CLI** says that nothing changed.
- **Watch:**
  - Both copies of the fixture share one CA, so cluster B accepts A's certificate. Judge by an object, never by a refused sign-in.
  - Two runs need about 52 GiB of free memory (26 GiB each, `tests/e2e/lib.sh:312`), and `barn` had 51 on 2026-12-23: wait for other runs to end. With one cluster and a second project that is only files, the run shows shell A losing its cluster, not reaching the wrong one.
  - The stages keep their private runtime folder: it goes with the run, snapshot included. It is no longer needed against this fault.
  - [#1054](https://github.com/a-h-i/autark8s/pull/1054) and [#1081](https://github.com/a-h-i/autark8s/pull/1081) change the same pages and stages and add more. Start after they merge, and search again.
  - Two tests look for a left-over private folder with a pattern on the old path (`cluster_bootstrap_test.go:85`, `cluster_sync_test.go:123`): unchanged, they pass whatever is left.
  - No page loses its `KUBECONFIG=/dev/null` line: those are for #1061.

### 2. A failed command leaves no other cluster in the shell

[#1061](https://github.com/a-h-i/autark8s/issues/1061), an iteration of its own after this one ([decided](decisions.md#1065-and-1061-are-separate-iterations)). Designed when it is reached. What iteration 1 keeps open for it:

- The folder's path needs no decryption and no answer from the cluster, so a command that fails later can still name it.
- `cluster kubeconfig` still prints one `export` line and `cluster talosconfig` one path, and nothing else on stdout.
- A failed command does not touch the files in the folder. Whether it should is #1061's to say.
- The pages take the snapshot's folder from `TALOSCONFIG`. Whatever a failed `cluster talosconfig` leaves there must not lead to a folder a snapshot can be written to. Empty gives `/etcd.snapshot` and `/dev/null` gives `/dev/etcd.snapshot`, which only root can write.

## Calls made without the user

1. The links in the project's path are resolved.
2. The CLI leaves the old folder alone, and the release note says what to do.
3. The two-cluster run is done once by hand: the test covers the fault on every change, and a stage with two clusters would cost 52 GiB each time.

## Accepted

- A project removed and another made at the same path have the same folder: the path is what tells projects apart.
- A snapshot taken in one checkout is not in the folder of another checkout of the same project.
