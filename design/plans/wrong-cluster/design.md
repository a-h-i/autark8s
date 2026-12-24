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
- **`project.txt` lies under `<path-hash>/`,** mode 0600, and holds the whole path and a newline. Every command that makes the folder writes it, as a new file renamed into place, since two commands can run at once. It is there because the name gives only its last part, and `项目` only `______`. No cluster can have its name, since a cluster's name has no dot.
- **One place makes the runtime folder:** `Cluster` in `cli/internal/runtimedir`. Every command that writes a decrypted file already goes through it, and it already has the project's root, so no caller changes. Every level it makes has mode 0700.
- **`cluster kubeconfig --oidc` gets the same levels** and its own `project.txt`: `~/.config/autark8s/<project-name>/<path-hash>/<cluster>/kubeconfig-oidc`. The rule for the two levels is written once, for both, and they have mode 0700 there too.
- **The OpenTofu module does not change:** no byte that a shell, `KUBECONFIG` or Helm reads as its own gets into the levels.

## The command

```sh
autark8s cluster runtime-folder <cluster>
```

- **It prints the cluster's runtime folder,** as a bare path and nothing else on stdout, as `cluster talosconfig` does. Like its neighbours `talosconfig` and `kubeconfig`, it is named after what it gives, in the words the docs use.
- **It makes the folder when it is missing,** so a page can write into it at once. On macOS that makes the RAM disk too, as the other commands do.
- **It needs no age key, no host and no cluster that answers.** It fails, with nothing on stdout, outside a project, for a cluster the topology doesn't have, and when the runtime folder is not in memory.
- **It has no `--oidc`.** That folder is on disk and must not be offered for a snapshot, no page needs it, and `cluster kubeconfig --oidc` prints the file's path.

**The pages use it, in one form:**

```sh
folder="$(autark8s cluster runtime-folder <cluster>)" &&
  talosctl -n <ip> etcd snapshot "$folder/etcd.snapshot"
```

- **Never as `"$(…)/etcd.snapshot"`:** when the command fails, that is `/etcd.snapshot`, and for a person who works as root every Secret lands on the disk.
- **It is right on macOS too,** so the lines that set `XDG_RUNTIME_DIR` there go.
- **The replace runbook,** which takes the folder from the talosconfig's path, changes to it as well, so that there is one way.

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

Iterations 1 and 2 deliver #1065. Both fit one v0.2 patch, and 2 is never released without 1.

**Why two:** once the pages ask the command, the folder can move without touching them. The change to where admin credentials are written is then a small one that can be read in full, and the pages are proven before it. The other order does not work: with the new folder first, the snapshot step of four pages writes into a folder that is not there. **What it costs:** two reviews.

### 1. A command says where a cluster's files are

- **Outcome:** an adopter takes and restores a snapshot with the same lines on Linux and on macOS, and no page spells the folder.
- **Holds:**
  - `cluster runtime-folder`, which prints today's folder, and its page in `docs/cli`.
  - Every page, stage, workflow and project text that spells the folder ([the list](findings.md#every-place-that-spells-the-folder)), the help of `talosconfig` and `kubeconfig` included.
  - **The update step:** `autark8s update` rewrites the rule in a project's `AGENTS.md` to "in memory, under `autark8s/` in the runtime folder", which stays true in iteration 2. It belongs here, with the template it follows. The description in `tofu/clusters/<cluster>/main.tf` changes in the template only: it has the cluster's name in its middle, which `RenameText` can't match, and nobody sets that variable by hand.
- **Release note:** `Added`, area `cli`: `autark8s cluster runtime-folder` prints the folder in memory that holds a cluster's files, without an age key; the runbooks use it, and `autark8s update` rewrites the rule in `AGENTS.md`. Nothing to do. A patch may carry it ([release branches](../../../docs/contributing/release-flow.md#7-release-branches)).
- **Shown by:**
  1. **A test of the command,** without an age key: it prints the folder `cluster talosconfig` writes to, and nothing on stdout when it fails.
  2. **`tests/e2e/run restore`,** which takes a snapshot and restores from it by the page's lines, and `tests/e2e/run lost3` for the replace runbook. `move` and `move3` use the same snapshot line.
  3. **The macOS job,** read before the merge, since it is advisory: with no RAM disk and no age key, the command makes the disk, and `cluster talosconfig` then writes to the folder it printed.
- **Watch:**
  - [#1054](https://github.com/a-h-i/autark8s/pull/1054) and [#1081](https://github.com/a-h-i/autark8s/pull/1081) change the same pages and stages and add more. Start after they merge, and search again.
  - The stages keep their private runtime folder: it goes with the run, snapshot included.
  - It is no workaround for #1065, and no page says that it helps there. No page loses its `KUBECONFIG=/dev/null` line: those are for #1061.
  - `docs/runbooks/set-up-a-workstation.md:113` says that the files go when the last session ends. With lingering on they stay until a reboot: say so while the page is open.

### 2. Two projects never share a cluster's files

- **Outcome:** two trial projects that both followed the quickstart each keep their own `demo`.
- **Holds:** the two levels and `project.txt`, in the runtime folder and under `~/.config`; the help of `kubeconfig --oidc`; `design/secrets.md`; a row in `.agents/review-boards/guarantees.md` that names test 1; the `Fixed` note with the upgrade steps. No page changes. Closes #1065.
- **Shown by:**
  1. **A test with two projects,** on the built command. Both folders are called `my-project`, both projects have the same `repo.url` and a cluster `c`, and they share one runtime folder. After both ran `cluster kubeconfig` (a stub `talosctl` answers with the endpoint of the talosconfig it is given), `cluster talosconfig` and `cluster kubeconfig --oidc`, each file of the first still holds the first's endpoint, and each project's `tofu` got its own build folder. It fails today ([seen](findings.md#the-fault-with-two-projects)). A fix that uses the name without the hash fails it too.
  2. **A test of the name** for a path with a `-`, a space, a `:`, a `;`, a comma, letters outside ASCII and more than 255 bytes, and for a link that is pointed at another project; and that `project.txt` gives the path back.
  3. **A test of the modes:** all four levels exist with 0755 first, and are 0700 afterwards; `project.txt` is 0600.
  4. **One live run with one cluster:** `tests/e2e/run cluster --keep` with `main`'s CLI, then with the fix `cluster kubeconfig` reaches that cluster and `cluster sync` says that nothing changed.
- **Not planned: a run with two clusters.** The fault is which file a path names, and test 1 shows it on every change. Two clusters need about 52 GiB (26 each, `tests/e2e/lib.sh:312`), and `barn` had 51 on 2026-12-23. A way in which a real kubeconfig differs from the stub's here would change that.
- **Watch:** two tests look for a left-over private folder with a pattern on the old path (`cluster_bootstrap_test.go:85`, `cluster_sync_test.go:123`): unchanged, they pass whatever is left.

### 3. A failed command leaves no other cluster in the shell

[#1061](https://github.com/a-h-i/autark8s/issues/1061), an iteration of its own after this one ([decided](decisions.md#1065-and-1061-are-separate-iterations)). Designed when it is reached. What iterations 1 and 2 keep open for it:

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
6. #1065 is two iterations, the command first.
7. No run with two clusters.
8. `autark8s update` leaves the description in a project's `main.tf` as it is.

## Accepted

- A project removed and another made at the same path have the same folder: the path is what tells projects apart.
- A snapshot taken in one checkout is not in the folder of another checkout of the same project.
- A project that is moved gets a new folder and leaves its snapshot in the old one, whose `project.txt` still says where it was.
- Two paths with the same 64 bits of hash and the same name would share a folder. That does not happen by accident, and nothing checks for it.
- On macOS, a project reached as `~/Repos/x` and as `~/repos/x` may get two folders. A snapshot taken in one shell is then not found in the other, and the restore page says `STOP`.
- The RAM disk on macOS has 64 MiB. Projects that overwrote each other's snapshot now each keep one, so it fills sooner, and a command that finds it full fails.
- `~/.config/autark8s/` keeps a folder for each checkout that ran `--oidc`. It holds no secret.
- A project that exists keeps the old folder in the description of `build_dir`.
