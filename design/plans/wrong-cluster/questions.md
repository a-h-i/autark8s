# Open questions

All are the maintainer's.

## 1. How does the project's path become a name?

The project is `/home/user/my-project`, its cluster `demo`. Each row was run or read in [findings](findings.md#four-ways-to-name-the-project).

|                                        | Escaped, as systemd does                                              | Nested folders                                                               | A hash                  | **The folder's name and a hash**                            |
| -------------------------------------- | --------------------------------------------------------------------- | ---------------------------------------------------------------------------- | ----------------------- | ----------------------------------------------------------- |
| **Under `autark8s/`**                  | `home-user-my\x2dproject/demo`                                        | `home/user/my-project/demo`                                                  | `3f9a1c2b7d60e415/demo` | `my-project-3f9a1c2b7d60e415/demo`                          |
| **Tells a person which project it is** | The whole path, but for one that is cut                               | The whole path                                                               | No                      | Its last part. Two checkouts of one name differ by the hash |
| **A name over 255 bytes**              | Needs a rule: cut and hash, or refuse. 15 Chinese characters take 180 | Fits, up to 4096 bytes for the whole path                                    | Fits                    | Fits                                                        |
| **A `-` in the path**                  | The OpenTofu module must quote it, or no VM is created                | Works                                                                        | Works                   | Works                                                       |
| **A space**                            | The same                                                              | The same                                                                     | Works                   | Works                                                       |
| **A `:`**                              | Must be escaped too, which systemd does not do                        | `kubectl` splits the path there, and can read **another file**: needs a rule | Works                   | Works                                                       |
| **Two projects in one folder**         | Never                                                                 | One can lie inside another's: `/a` with a cluster `b`, and `/a/b`            | Not in practice         | Not in practice                                             |
| **What the commands print**            | Now in quotes, for most paths                                         | As today, but for a space and the like                                       | As today                | As today                                                    |

**Recommended: the folder's name and a hash.** It has no path that fails and none that needs a rule, on a path that holds admin credentials. It changes the CLI only, not the module, and what the commands print looks as it does today. The name's part keeps letters, digits, `.`, `_` and `-`, writes any other byte as `_`, and is cut at 64 bytes; the hash is 16 hexadecimal digits of the whole path's SHA-256.

- **What it costs:** the name does not lead back to the whole path. The talosconfig in the folder names the cluster's API, which tells two clusters apart.
- **What would change it:** needing to read the whole path from the name. Then nested folders, with the cluster's own files in a folder no project path can reach, and `:` escaped.
- **A hash alone** has the same strengths, and gives up the name for nothing.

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
