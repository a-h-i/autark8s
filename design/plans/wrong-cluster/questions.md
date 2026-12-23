# Open questions

All are the maintainer's.

## 1. How does the project's path become a name?

The project is `/home/user/my-project`, its cluster `demo`. The evidence is in [findings](findings.md#five-ways-to-name-the-project).

|                                       | Escaped with `\`, as systemd does                                                                                | Escaped with `%`                                  | Nested folders                                                                                                                               | A hash                    | **The folder's name and a hash**          |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ----------------------------------------- |
| **Under `autark8s/`**                 | `home-user-my\x2dproject/demo`                                                                                   | `home+user+my-project/demo`                       | `home/user/my-project/demo`                                                                                                                  | `c7e2f75b53b97886/demo`   | `my-project-c7e2f75b53b97886/demo`        |
| **The name says which project it is** | The whole path, but for one that is cut                                                                          | The whole path, but for one that is cut           | The whole path                                                                                                                               | No                        | Its last part; `项目` gives only `______` |
| **With a file that holds the path**   | Not needed, but for one that is cut                                                                              | Not needed, but for one that is cut               | Not needed                                                                                                                                   | The whole path            | The whole path                            |
| **A name over 255 bytes**             | Needs a rule: cut and hash, or refuse. 4 bytes for each escaped one; no path measured here passed 255            | Needs the same rule. 3 bytes for each escaped one | Fits, up to 4096 bytes for the whole path on Linux                                                                                           | Fits                      | Fits, at most 81 bytes                    |
| **A `-` in the path**                 | The module must change, or no VM is created                                                                      | Works                                             | Works                                                                                                                                        | Works                     | Works                                     |
| **A space**                           | The module must change                                                                                           | Works                                             | The module must change                                                                                                                       | Works                     | Works                                     |
| **A `:`**                             | Must be escaped too, which systemd does not do                                                                   | Works, escaped                                    | `kubectl` can read another file: needs a rule                                                                                                | Works                     | Works                                     |
| **`;`, `$`, a quote, a comma**        | Works, once the module has changed                                                                               | Works                                             | Run as shell commands unless the module changes; Helm splits a path at a comma: needs a rule                                                 | Works                     | Works                                     |
| **Two projects in one folder**        | Never, but for a cut name (not in practice), and on macOS for paths that differ only in case                     | The same as escaped with `\`                      | Never one `kubeconfig`, but one can lie inside another's: `/a` with a cluster `b`, and `/a/b`. On macOS, also paths that differ only in case | Not in practice (64 bits) | Not in practice (64 bits)                 |
| **What the commands print**           | `kubeconfig`: in quotes when anything is escaped. `talosconfig`: a bare backslash, which `read` and `xargs` drop | As today                                          | As today, but for a space and the like                                                                                                       | As today                  | As today                                  |
| **How a page reaches the folder**     | `"${TALOSCONFIG%/*}"`                                                                                            | `"${TALOSCONFIG%/*}"`                             | `"${TALOSCONFIG%/*}"`, or spelled from the project's path on Linux                                                                           | `"${TALOSCONFIG%/*}"`     | `"${TALOSCONFIG%/*}"`                     |

- **"The module must change"** is one line in `iso.tf`, and it ships with the CLI. A new CLI with an older module then fails for such a path.
- **The same for all:** a project that is moved gets a new folder and leaves its snapshot in the old one, and another project put at the same path gets the old one's files.
- **On macOS, from memory:** a project reached as `~/Proj` and as `~/proj` may get two hashed names. That is a second folder, never another cluster's.

**Recommended: the folder's name and a hash, with a file that holds the whole path,** `my-project-c7e2f75b53b97886/project.txt`. It is the only readable one with no exception for any path, on a folder that holds admin credentials, and the module does not change. It was built in a scratch copy and run.

- **The file answers the reason against a hash,** that the name must lead back to its project: `cat` it in one folder, or `head autark8s/*/project.txt` for all of them. The CLI writes it, mode 0600, beside the clusters' folders. No cluster can have its name, since a cluster's name has no dot.
- **What it costs:** `echo $KUBECONFIG` alone does not tell two checkouts of one name apart, and there is one more file to write.
- **Left out:** refusing a folder whose file names another project. It would guard against two paths with the same 64 bits, which does not happen by accident.
- **The rule:** letters, digits, `.`, `_` and `-` of the last part stay, any other byte becomes `_`, cut at 64 bytes; then `-` and the first 16 hexadecimal digits of the whole path's SHA-256.
- **What would change it:** wanting the whole path in the name itself. Then escape with `%`, with cut and hash for a name that is too long.

## 2. Does a command print the folder?

| Option                                                      | What it costs an adopter                                                                                                             |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| **None: pages use `"${TALOSCONFIG%/*}"`**                   | A shell idiom to read. It needs `TALOSCONFIG` set by `cluster talosconfig` first, as every page that names the folder already has it |
| A command, such as `autark8s cluster runtime-dir <cluster>` | One more command to learn, kept for good. Clearer in a page, and needs no age key                                                    |
| Pages go on spelling it                                     | The name depends on where the project is, so a page can't give it, whatever the answer to question 1                                 |

**Recommended: no command.** `cluster talosconfig` already prints a path in the folder, the replace runbook already uses it this way, it works with today's CLI, and it is right on macOS.

- **Its weak point:** in a shell whose `TALOSCONFIG` is the person's own, such as `~/.talos/config`, the snapshot would land there, on disk. The pages set it just before.
- **What would change it:** a page that needs the folder where `cluster talosconfig` can't run. None was found.

## 3. Is the sign-in kubeconfig in scope?

`cluster kubeconfig --oidc` has the same fault in `~/.config/autark8s/<cluster>/kubeconfig-oidc` ([seen](findings.md#the-fault-with-two-projects)). #1065 does not name it. It lasts longer there: the file does not expire and survives a reboot.

- **In iteration 1 (recommended):** the goal does not hold without it. It is the same name in one more place, and adopters change their shells once.
- **Left out:** a smaller change, and a second upgrade step later. The goal then has to say "admin kubeconfig".

## 4. Which release, and what kind of note?

- **`Fixed`, in the next v0.2 patch (recommended):** a patch may ask of an adopter "a step in the notes", and no more ([release branches](../../../docs/contributing/release-flow.md#7-release-branches)). Running a command again in open shells and moving a snapshot are such steps. The note's body gives them.
- **`Breaking`, in v0.3.0:** the note gets a "What to do" of its own. Adopters keep the fault until then, and from its merge on, a v0.2 patch is made of cherry-picks and can't be `main` itself.

**What would change it:** counting the folder's path, which today's pages spell, as something adopters' scripts may rely on.
