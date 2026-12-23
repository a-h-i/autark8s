# Findings

Read and run on 2026-12-23 at `7a7810e2`, on Linux. Nothing was run on macOS.

## The fault, with two projects

Two copies of `fixture-projects/small`, each with its own `api_hostname`, one runtime folder, the real `sops` and `talosctl`, no cluster.

| Command                                                | CLI of `main`                                             | Scratch build with the new name                             |
| ------------------------------------------------------ | --------------------------------------------------------- | ----------------------------------------------------------- |
| `cluster talosconfig small` in one, then in two        | the same path twice                                       | two paths                                                   |
| `talosctl config info` in the shell of one             | `Endpoints: api.two.example.com`: **the other project's** | `Endpoints: api.one.example.com`                            |
| `cluster kubeconfig small --oidc` in one, then in two  | the same path twice, with the second project's server     | not built                                                   |
| `cluster talosconfig small` from a link to the project | the same path                                             | the same path as without the link, as the build resolves it |

- The scratch build's second project was in a folder with a space and a `:`. Its folder was `…trial\x20two\x3ax-p/small`, mode 0700 at each level, and `systemd-escape -u --path` gave the path back.
- **Not run:** `cluster kubeconfig` without `--oidc` with two projects, which needs two clusters that answer. It writes to the same folder (`cli/autark8s/cmd/cluster/access.go:127`).

## Names and lengths

- `systemd-escape --path` leaves `:`, `_` and `.` (but for a leading one), and writes any other byte as `\xNN`, each byte of a letter outside ASCII too (systemd 262).
- **It has no limit of its own:** a path of 386 characters gave a name of 384. Creating a folder with a 256-byte name fails with `File name too long`.
- **Lengths:** `/home/li/项目/我的家庭服务器集群配置仓库` gives 189 bytes, `/home/user/مشاريع/المنصة التجريبية` 183. The longest of the folders up to three levels under this workstation's repositories and worktrees gives 138.
- **systemd's own answer to a long unit name** is to cut it and add `_` and 16 hexadecimal digits of a hash (`unit_name_hash_long` in `src/basic/unit-name.c`, v262).
- **A `:` in the path of `KUBECONFIG`:** `kubectl config current-context` says `current-context is not set`, and `kubectl get` tries `localhost:8080`. A file that is gone gives the same. A backslash in the path works.
- **The project's root keeps its links:** `project.Root` uses `filepath.Abs` (`cli/internal/project/project.go:72`), which gave the link's path when run from a link.
- **macOS, from memory:** the CLI's RAM disk is HFS+, which ignores case. Two projects whose paths differ only in case, possible on a case-sensitive volume, would share a folder.

## The module and a backslash

- `tofu/modules/talos-vm/iso.tf:17` has `"${path.module}/build-iso.sh ${var.build_dir}/${var.vm.name}"`.
- The same form in a scratch root, OpenTofu 1.13.12, `build_dir` with `my\x2dproject`: the script got `myx2dproject`. With the folder in `environment` and `"$ISO_DIR"` in the command, it got the right one.
- The upload (`iso.tf:43`) takes the path as it is: the provider opens a plain path with `os.Open` (dmacvicar/libvirt v0.9.9, `internal/provider/volume_upload.go`). Read, not run.
- A new build folder should cause no plan for a VM that exists: `create` is under `ignore_changes` (`iso.tf:46-48`). Read, not run; the live run shows it.

## Every place that spells the folder

Searched in the whole repository, hidden files too, for `XDG_RUNTIME_DIR`, `runtime_dir`, `RuntimeDir`, `runtime folder`, `/run/user`, `/dev/shm`, `autark8s/<cluster>`, `autark8s/$`, `autark8s/%`, `autark8s/*`, `autark8s/` and a fixture's or the reference's cluster, `/kubeconfig`, `/talosconfig`, `.snapshot`, `KUBECONFIG`, `TALOSCONFIG`, `build_dir`, `XDG_CONFIG`; for callers of the Go package `runtimedir`; and in the repositories `autark8s.org` and `autark8s-r2-pkg-dir`.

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
| `docs/runbooks/move-a-control-plane.md`                                       | 23, 78                                                                                                                                 |
| `docs/runbooks/set-up-a-workstation.md`                                       | 107                                                                                                                                    |
| `docs/procedures/upgrade-talos.md`, `reboot-control-planes.md`                | 22; 35                                                                                                                                 |
| `docs/troubleshooting/control-plane-failed.md`                                | 21, 27                                                                                                                                 |
| `docs/concepts/talos-linux.md`                                                | 8                                                                                                                                      |
| `cli/autark8s/cmd/cluster/access.go`, and `docs/cli/autark8s.md` made from it | 54, 100, 103; 445, 447, 654                                                                                                            |
| `cli/internal/project/starter/AGENTS.md.tmpl`                                 | 20                                                                                                                                     |
| `cli/internal/project/tofu/main.tf.tmpl`                                      | 16, and the same line in the three clusters of `examples/reference` and of `fixture-projects/forgejo`, and in `fixture-projects/small` |
| `tofu/modules/cluster-host/variables.tf`                                      | 35                                                                                                                                     |

- `docs/runbooks/replace-a-lost-control-plane.md:22-23` takes it from the talosconfig's path and needs no change.
- `docs/concepts/secrets.md:29`, `docs/project/talos.md:87-89` and `docs/project/opentofu.md:64` name no cluster folder: read them again with the change.
- `web-docs/`, `docs/quickstart.md` and the two other repositories spell it nowhere.

**Spells it, for us**

| Where                                                                                                                                 | What                                              |
| ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| `tests/e2e/move.sh:143-144`, `move3.sh:170-171`, `restore.sh:45,46,82`                                                                | The snapshot, by the pages' commands              |
| `tests/e2e/lib.sh:391-393`                                                                                                            | The private runtime folder of every cluster stage |
| `.github/workflows/macos.yaml:78`                                                                                                     | The folder it expects on the RAM disk             |
| `design/secrets.md:18`                                                                                                                | The rule on decrypted values                      |
| Go tests in `cli/internal/{runtimedir,tofu,access}`, `cli/autark8s/main_test.go`, `cli/autark8s/cmd/cluster_{bootstrap,sync}_test.go` | The path they expect                              |

**On open branches:** #1054 and #1081 add `docs/procedures/start-etcd-from-a-snapshot.md`, `docs/runbooks/recover-every-control-plane-with-a-snapshot.md`, `tests/e2e/lost.sh` and a line in `tests/e2e/cluster.sh`, which spell it too.
