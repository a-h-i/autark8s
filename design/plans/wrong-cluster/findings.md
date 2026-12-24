# Findings

Read and run on 2026-12-23 at `7a7810e2`, and the chosen shape on 2026-12-24 at `d1d6020f`, on Linux. Nothing was run on macOS.

## The fault, with two projects

Two copies of `fixture-projects/small`, each with its own `api_hostname`, one runtime folder, the real `sops` and `talosctl`, no cluster.

| Command                                                | CLI of `main`                                             | Scratch build, name escaped                                 |
| ------------------------------------------------------ | --------------------------------------------------------- | ----------------------------------------------------------- |
| `cluster talosconfig small` in one, then in two        | the same path twice                                       | two paths                                                   |
| `talosctl config info` in the shell of one             | `Endpoints: api.two.example.com`: **the other project's** | `Endpoints: api.one.example.com`                            |
| `cluster kubeconfig small --oidc` in one, then in two  | the same path twice, with the second project's server     | not built                                                   |
| `cluster talosconfig small` from a link to the project | the same path                                             | the same path as without the link, as the build resolves it |

- The scratch build's second project was in a folder with a space and a `:`. Its folder was `…trial\x20two\x3ax-p/small`, mode 0700 at each level, and `systemd-escape -u --path` gave the path back.
- **The name and the hash joined in one level were built later,** in a second scratch copy, with `project.txt`. Five projects, two of them called `my-project` in different folders, and paths with a space and a `:`, with Chinese letters and with a part of 200 bytes, each got a folder of its own, mode 0700. `talosctl` read each project's endpoint, `project.txt` gave the path back, and a link gave the same folder. The CLI's tests were not judged there.
- **`cluster kubeconfig` without `--oidc`,** run on 2026-12-24 with the CLI of `main`, two projects in folders called `my-project`, and a stub that answers `talosctl kubeconfig` with the endpoint of the talosconfig it is given: the shell of `a` read `https://api.b.example.com:6443`. No run had two real clusters.

## The chosen shape

`autark8s/<project-name>/<path-hash>/<cluster>/`, built in a scratch copy of the CLI for the runtime folder and for `--oidc`, with `project.txt` and `cluster runtime-folder`. Seven copies of `fixture-projects/small`, each with its own `api_hostname`; all commands ran in every project before anything was read back.

| Checked                                   | Result                                                                                                                                                                                                                                                                        |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The name says which project it is         | Its last part. `项目` gives only `______`                                                                                                                                                                                                                                     |
| The file that holds the path              | `project.txt` gave the resolved path back in all seven, mode 0600                                                                                                                                                                                                             |
| A name over 255 bytes                     | A last part of 200 bytes was cut to 64. Longest level: 64 bytes. A whole path over 255 bytes was not run: only its hash is used                                                                                                                                               |
| A `-` in the path                         | Works, `my-project`                                                                                                                                                                                                                                                           |
| Space, `:`, `;`, `$(…)`, a quote, a comma | One project folder with all of them: `a_b_c_d_touch_INJECTED___touch_INJ2__q`. The script of a local-exec in the form of `iso.tf:17` got one argument, the right one, and no command ran. `kubectl` read the right server, and `helm template -f` a values file in the folder |
| Two projects in one folder                | Two `my-project` got two hashes. `talosctl config info` and `kubectl config view` gave each project its own endpoint, `--oidc` included, and `cluster tofu` its own `TF_VAR_build_dir` (a stand-in for `tofu` printed it)                                                     |
| What the commands print                   | As today: a bare path, and an `export` line without quotes                                                                                                                                                                                                                    |
| How a page reaches the folder             | `cluster runtime-folder`, with no age key, gave the folder `cluster talosconfig` wrote to                                                                                                                                                                                     |
| A link pointed at another project         | The first project's folder before, the second's after                                                                                                                                                                                                                         |
| A last part with a leading dot, `.x`      | Works; plain `ls` does not show it                                                                                                                                                                                                                                            |
| A project called as its cluster, `small`  | The old `autark8s/small/kubeconfig` and the new `autark8s/small/<path-hash>/` lay side by side, also after the CLI of `main` wrote there again                                                                                                                                |
| Modes in the runtime folder               | 0700 at every level                                                                                                                                                                                                                                                           |
| The command when it fails                 | Exit 1 and nothing made or printed on stdout: a cluster that does not exist, outside a project, a runtime folder on a disk                                                                                                                                                    |

**Not run:** macOS, where two paths that differ only in case share the name level and not the hash; two live clusters; `cluster kubeconfig` without `--oidc` (the third review ran it on a build of this shape, with a stub `talosctl`, and each project kept its own endpoint); a VM, whose ISO the module builds and uploads; a project that is moved; the CLI's own tests on the scratch build.

## A project has no name of its own

- `autark8s.yaml` holds only `observability`, `trust`, `dns`, `state`, `repo`, `admins` and `clusters` (`cli/internal/check/home/share/schemas/project.schema.json`; `Settings`, `cli/internal/project/project.go:34-55`).
- The nearest is `repo.url` (`project.go:43-46`): it is optional, can change, and is the same in two checkouts.

## Five ways to name the project

What the decision rests on. None of the five is the shape that was chosen.

**A path in the module's shell command,** `"${path.module}/build-iso.sh ${var.build_dir}/${var.vm.name}"` (`tofu/modules/talos-vm/iso.tf:17`), tried in a scratch root of the same form with OpenTofu 1.13.12:

| Build folder                                     | What the script got                         |
| ------------------------------------------------ | ------------------------------------------- |
| escaped, `…my\x2dproject/…`                      | `…myx2dproject/…`: the wrong folder         |
| nested, `…/my-project/…`                         | the right one                               |
| nested, `…/my project/…`                         | two arguments, which `build-iso.sh` refuses |
| `my-project-3f9a1c2b7d60e415/…`                  | the right one                               |
| escaped with `%`, `home+user+my%20project%3Ax/…` | the right one                               |
| nested, `a;touch INJECTED;b/…`                   | `…/a`, and the `touch` ran                  |
| each of these, in the command's `environment`    | the right one                               |

- The upload (`iso.tf:43`) takes the path as it is: the provider opens a plain path with `os.Open` (dmacvicar/libvirt v0.9.9, `internal/provider/volume_upload.go`). Read, not run.
- The review of this plan showed that a `tofu test` with the mocked provider catches the first row without a VM.

**A `:` in `KUBECONFIG`:** `kubectl` reads it as a list. With a nested path `…/a:b/demo/kubeconfig`, run from a folder that has a `b/demo/kubeconfig`, `kubectl config current-context` gave that other file's context. With no such file it finds no config and tries `localhost:8080`, as it does for a file that is gone. A backslash works.

- `kubectl` and `talosctl` both read a config under a folder with `%20` and `%3A`.
- **Quotes around the path in the module are not enough:** OpenTofu puts the path in first, so a `$(…)` in it still runs (the review's run). The `environment` is.

**A comma:** `helm -f` splits a path there: `open …/a: no such file or directory`. `cluster bootstrap` gives Helm a values file (`cli/internal/bootstrap/install.go:140`).

**Lengths:** a name is at most 255 bytes (`File name too long` at 256).

- `systemd-escape --path` writes each byte of a letter outside ASCII as `\xNN`, and leaves `:`, `_` and `.` but for a leading one (systemd 262). It has no limit: a path of 386 characters gave a name of 384.
- `/home/li/项目/我的家庭服务器集群配置仓库` gives 189 bytes, `/home/user/مشاريع/المنصة التجريبية` 183. The longest of the folders up to three levels under this workstation's repositories and worktrees gives 138.
- systemd's own answer to a unit name that is too long is to cut it and add `_` and 16 hexadecimal digits of a hash (`unit_name_hash_long` in `src/basic/unit-name.c`, v262).
- `kubectl` and `talosctl` both read their config in nested folders 626 bytes deep.

**Two projects in one nested folder:** a project `/a` with a cluster `b` and a project `/a/b` with a cluster `build` both use `a/b/build`. A cluster may be called `build` (`cluster.schema.json:82`). By reading; two projects never get one `kubeconfig` this way.

**macOS, from memory:** the CLI's RAM disk is HFS+, which ignores case. Two project paths that differ only in case would share an escaped or a nested folder there, and not a hashed one.

## Other facts the design rests on

- **The project's root keeps its links:** `project.Root` uses `filepath.Abs` (`cli/internal/project/project.go:72`), which gave the link's path when run from a link.
- **A new build folder changes nothing for a VM that exists:** a provisioner's command is not in the state, and `create` is under `ignore_changes` (`iso.tf:46-48`). Run on 2026-12-24 in a copy of the module with a mocked provider: an apply, then a plan with another `build_dir`, gave `No changes`, and a plan with another MTU gave one change. No test in `tofu/modules/talos-vm/tests/` holds it: they plan with one `build_dir`. Not run on a real VM.
- **An ISO built before the change is not built again after it:** the build step is in the state, and only a new system disk replaces it (`iso.tf:13-28`). Run in a scratch root of that form, without libvirt: after a failed upload and a change of folder the apply failed again, and it passed once the ISO's folder was moved to the new one.
- **`RenameText` replaces fixed strings** (`cli/internal/update/rename_text.go`). The description in a project's `main.tf` has the cluster's name in its middle: `$XDG_RUNTIME_DIR/autark8s/small/build`.
- **A command group prints its help and exits 0 for a subcommand it doesn't have:** `cluster runtime-folder small` with today's CLI, and `host nosuch`. A page's line on an older CLI then goes on with the help text as the folder, and `talosctl` finds no such folder.
- **With lingering on** (`loginctl enable-linger`), systemd keeps the user's manager, and so `/run/user/<uid>`, after the last session ends. From memory and the man page.

## Every place that spells the folder

Searched in the whole repository, hidden files too, for `XDG_RUNTIME_DIR`, `runtime_dir`, `RuntimeDir`, `runtime folder`, `/run/user`, `/dev/shm`, `autark8s/<cluster>`, `autark8s/$`, `autark8s/%`, `autark8s/*`, `autark8s/` and a fixture's or the reference's cluster, `/kubeconfig`, `/talosconfig`, `.snapshot`, `KUBECONFIG`, `TALOSCONFIG`, `build_dir`, `XDG_CONFIG`; for callers of the Go package `runtimedir`; and in the repositories `autark8s.org` and `autark8s-r2-pkg-dir`.

Iteration 1 changes the places that spell it. Iteration 2 changes `runtimedir.go`, `oidc.go`, the help of `--oidc`, `design/secrets.md`, the guarantees and the Go tests.

**Makes or uses it**

| Where                                                                                                        | What                                                           |
| ------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------- |
| `cli/internal/runtimedir/runtimedir.go:40,59`                                                                | `Cluster` names it; `Private` makes a folder in it for one run |
| `cli/autark8s/cmd/cluster/access.go:75,127`                                                                  | `talosconfig`, `kubeconfig`                                    |
| `cli/internal/tofu/tofu.go:148`                                                                              | `build/`, given to OpenTofu as `TF_VAR_build_dir`              |
| `cli/internal/access/access.go:43,145`, `cli/autark8s/cmd/cluster/{sync.go:209,prove.go:42,bootstrap.go:64}` | Private folders                                                |
| `cli/internal/access/oidc.go:70`                                                                             | The sign-in kubeconfig, in `~/.config`                         |
| `tofu/modules/talos-vm/iso.tf:17,43`                                                                         | Builds the ISO in `build/<vm>/` and uploads it                 |

`cli/internal/doctor/doctor.go:156` reads the runtime folder only, not a cluster's.

**Spells it, for an adopter**

| Where                                                                         | Lines                                                                                                                                  |
| ----------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `docs/runbooks/restore-etcd-from-a-snapshot.md`                               | 21, 43, 58, 63, 99                                                                                                                     |
| `docs/runbooks/move-a-control-plane.md`                                       | 23, 78, 81                                                                                                                             |
| `docs/runbooks/set-up-a-workstation.md`                                       | 107                                                                                                                                    |
| `docs/procedures/upgrade-talos.md`, `reboot-control-planes.md`                | 22; 35                                                                                                                                 |
| `docs/troubleshooting/control-plane-failed.md`                                | 21, 27                                                                                                                                 |
| `docs/concepts/talos-linux.md`                                                | 8                                                                                                                                      |
| `cli/autark8s/cmd/cluster/access.go`, and `docs/cli/autark8s.md` made from it | 54, 100, 103; 445, 447, 654                                                                                                            |
| `cli/internal/project/starter/AGENTS.md.tmpl`                                 | 20                                                                                                                                     |
| `cli/internal/project/tofu/main.tf.tmpl`                                      | 16, and the same line in the three clusters of `examples/reference` and of `fixture-projects/forgejo`, and in `fixture-projects/small` |
| `tofu/modules/cluster-host/variables.tf`                                      | 35                                                                                                                                     |

- `docs/runbooks/replace-a-lost-control-plane.md:22-23` takes it from the talosconfig's path. It goes on working, and changes to the command so that the pages have one way.
- `docs/concepts/secrets.md:29`, `docs/project/talos.md:87-89` and `docs/project/opentofu.md:64` name no cluster folder: read them again with the change.
- `web-docs/`, `docs/quickstart.md` and the two other repositories spell it nowhere.

**Spells it, for us**

| Where                                                                                                                                 | What                                                           |
| ------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| `tests/e2e/move.sh:143-144`, `move3.sh:170-171`, `restore.sh:45,46,82`                                                                | The snapshot, by the pages' commands                           |
| `tests/e2e/lib.sh:391-393`                                                                                                            | The private runtime folder of every cluster stage              |
| `.github/workflows/macos.yaml:78`                                                                                                     | The folder it expects on the RAM disk                          |
| `design/secrets.md:18`                                                                                                                | The rule on decrypted values                                   |
| `.agents/review-boards/guarantees.md`                                                                                                 | Names the test of the runtime folder. A new promise gets a row |
| `cli/internal/update/snapshot.go`                                                                                                     | Where the update step for the two project texts goes           |
| Go tests in `cli/internal/{runtimedir,tofu,access}`, `cli/autark8s/main_test.go`, `cli/autark8s/cmd/cluster_{bootstrap,sync}_test.go` | The path they expect                                           |

`tests/e2e/lost3.sh:80` takes it from the talosconfig's path, by the replace runbook's commands, and changes with them.

**On open branches:** #1054 and #1081 add `docs/procedures/start-etcd-from-a-snapshot.md`, `docs/runbooks/recover-every-control-plane-with-a-snapshot.md`, `tests/e2e/lost.sh` and a line in `tests/e2e/cluster.sh`, which spell it too.
