# Design

Status: draft

The problem is in [#1065](https://github.com/a-h-i/autark8s/issues/1065). The design is written with the recommended answer to each of the [open questions](questions.md).

## Goals

- Two projects never share a cluster's `kubeconfig`, `talosconfig` or `build/`, whatever their clusters are called.
- The folder's name says which project it belongs to.
- No page and no person spells the folder.
- Decrypted files stay in memory, readable only by their owner.

## The folder

```text
today  <runtime folder>/autark8s/<cluster>/
then   <runtime folder>/autark8s/<project>/<cluster>/

/home/user/my-project, cluster demo  →  /run/user/1000/autark8s/home-user-my\x2dproject/demo/
```

- **`<project>` is the project's folder, its links resolved,** escaped as `systemd-escape --path` does. A link that is pointed at another project later must not carry the first one's name.
- **`:` is escaped too,** as `\x3a`. systemd leaves it, but `KUBECONFIG` is a list split at `:`, so `kubectl` would find no config. `systemd-escape -u --path` still reads the name back.
- **A name over 255 bytes is cut and ends in a hash of the whole path,** as systemd does with a unit name that is too long ([question 1](questions.md)).
- **One place makes the name:** `Cluster` in `cli/internal/runtimedir`. Every command that writes a decrypted file already goes through it, and it already has the project's root, so no caller changes.
- **Each level has mode 0700:** `autark8s/`, `<project>/` and `<cluster>/`.

**The sign-in kubeconfig has the same fault.** `cluster kubeconfig --oidc` writes `~/.config/autark8s/<cluster>/kubeconfig-oidc`, from the cluster's name alone. It gets the same `<project>` level ([question 3](questions.md)).

## The OpenTofu module

`tofu/modules/talos-vm/iso.tf` puts the build folder into a shell command without quotes, so the shell drops the backslash: `my\x2dproject` becomes `myx2dproject`, the ISO is built there, and the upload doesn't find it. Every project with a `-` in its path would fail to create a VM. The module passes the folder in the command's environment and quotes it.

A release pins the CLI and the modules together, so an adopter gets both at once. A new CLI with older modules fails at the upload, so it creates no VM.

## The pages

A page takes the folder from the path `cluster talosconfig` printed: `"${TALOSCONFIG%/*}/etcd.snapshot"`. The replace runbook already does this. It is right on macOS too, so the lines that set `XDG_RUNTIME_DIR` there go. No command is added ([question 2](questions.md)).

## An adopter who upgrades

| They have                                          | What happens                                                                                                                                                                                      | What they do                                              |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| An open shell with `KUBECONFIG` or `TALOSCONFIG`   | It goes on using the old file, which may be another project's, until its certificate ends (12 hours by default) or the folder goes. A project still on an older CLI can still overwrite that file | Run the `eval` and the `export` again in every open shell |
| An etcd snapshot in the old folder                 | The restore page looks in the new folder, finds none and says `STOP`                                                                                                                              | Move it to the new folder, or to a place of their own     |
| A shell profile with the path of `kubeconfig-oidc` | It goes on using the old file, which does not expire                                                                                                                                              | Run the command again, and put the new path there         |
| A script that spells the old folder                | It finds an old file or none                                                                                                                                                                      | Take the path from the command's output                   |
| Old files                                          | On Linux they go at logout, on macOS at a reboot or an eject. `kubeconfig-oidc` stays                                                                                                             | Remove the old folder once nothing in it is needed        |

- **The CLI does not remove the old folder:** it may hold the only snapshot, or belong to a project still on the older CLI.
- **A release note is due,** as `Breaking`, since there is a step to take: the steps above.
- **`autark8s update` rewrites the two texts a project holds that spell the folder:** a rule in its `AGENTS.md` and a description in each `tofu/clusters/<cluster>/main.tf`.

## Iterations

### 1. Two projects never share a cluster's files

- **Outcome:** two trial projects that both followed the quickstart each keep their own `demo`.
- **Holds:** the folder's name, for both kubeconfigs; the module's quoting; every page, stage, workflow and project file in [findings.md](findings.md#every-place-that-spells-the-folder); the release note. Closes #1065.
- **Why one pull request:** the name without the quoting breaks `cluster sync`, and without the pages it breaks the snapshot step of four of them, since `talosctl` would write into a folder that is not there.
- **Shown by:**
  1. **A test with two projects,** on the built command, both with a cluster `c` and one runtime folder: after both ran `cluster talosconfig`, the first path still holds the first project's endpoint, and each project's `tofu` got its own build folder. The same for `--oidc`. It fails today ([seen](findings.md#the-fault-with-two-projects)).
  2. **The cluster stages, in a project folder with a `-`.** Today's is `/tmp/e2e.<random>/project`, whose escaped name has no backslash, so the stage would pass with the module broken. The rename stays.
  3. **One live run with two clusters,** recorded on #1065. Two `tests/e2e/run cluster --keep`, then the commands of both projects with one shared `XDG_RUNTIME_DIR`: fetch A's kubeconfig in shell A, B's in shell B, then in shell A read an object that exists only in A. Once with the CLI of `main`, where shell A must reach B, and once with the fix, where it must reach A.
- **Watch:**
  - Both copies of the fixture share one CA, so cluster B accepts A's certificate. Judge by an object, never by a refused sign-in.
  - Two runs need about 52 GiB of free memory (26 GiB each, `tests/e2e/lib.sh:312`).
  - The stages keep their private runtime folder: it goes with the run, snapshot included. It is no longer needed against this fault.
  - [#1054](https://github.com/a-h-i/autark8s/pull/1054) and [#1081](https://github.com/a-h-i/autark8s/pull/1081) change the same pages and stages and add more. Start after they merge, and search again.
  - Two tests look for a left-over private folder with a pattern on the old path (`cluster_bootstrap_test.go:85`, `cluster_sync_test.go:123`): unchanged, they pass whatever is left.
  - No page loses its `KUBECONFIG=/dev/null` line: those are for #1061.

### 2. A command that fails leaves no other cluster in the shell

- **Outcome:** after a failed `cluster kubeconfig` or `cluster talosconfig`, the next command reaches the named cluster or none ([#1061](https://github.com/a-h-i/autark8s/issues/1061)).
- **Designed when it is reached:** its open questions need a discovery of their own. That discovery also says whether `cluster kubeconfig` asking a control plane that runs is a pull request of its own: it is about a command that fails without need, not about a wrong cluster.
- **Why next, and not in iteration 1:** another cause (what a failed command prints), another proof (a command that fails), and open questions #1065 would wait for.
- **Why not a plan of its own:** neither fix gives the goal alone, and the maintainer decided they are built together. Both go into one release, so an adopter's shells and pages change once.

**What iteration 1 keeps open for it:**

- The folder's path needs no decryption and no answer from the cluster, so a command that fails later can still name it.
- `cluster kubeconfig` still prints one `export` line and `cluster talosconfig` one path, and nothing else on stdout.
- A failed command does not touch the files in the folder. Whether it should is #1061's to say.
- The pages take the snapshot's folder from `TALOSCONFIG`. Whatever a failed `cluster talosconfig` leaves there must not lead to a folder a snapshot can be written to. Empty gives `/etcd.snapshot` and `/dev/null` gives `/dev/etcd.snapshot`, which only root can write.

## Calls made without the user

1. The links in the project's path are resolved.
2. `:` is escaped, one character more than `systemd-escape` does.
3. The CLI leaves the old folder alone, and the release note says what to do.
4. The two-cluster run is done once by hand: the test covers the fault on every change, and a stage with two clusters would cost 52 GiB each time.

## Left to the builder

- How the name is made in Go, and which hash.
- The size of the two clusters in the live run.
