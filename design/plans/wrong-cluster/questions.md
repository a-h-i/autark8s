# Open questions

All are the maintainer's. [design.md](design.md) is written with the recommended answers.

## 1. What happens to a path whose escaped name is over 255 bytes?

A letter outside ASCII takes 8 to 16 bytes once escaped, so this is not only about deep folders: `/home/li/` and 15 Chinese characters already take 189 bytes ([findings](findings.md#names-and-lengths)).

| Option                                         | What it costs an adopter                                                                              |
| ---------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| **Cut the name and end it in a hash**          | Nothing to do. The name shows the start of the path, but does not lead back to it                     |
| Refuse, and say to move the project            | Every cluster command stops working after the upgrade, for a project that works today, until it moves |
| Spread the name over folders inside each other | Nothing to do, and the name stays whole. A second layout, which nobody meets until it matters         |

**Recommended: cut and hash,** only for a name that does not fit. It is what systemd itself does with a unit name that is too long (`unit_name_hash_long`), so it stays within "as systemd does", but it touches the decision "not hashed". A 128-bit hash is enough.

**Would change it:** wanting every name to lead back to its project without exception. Then spread.

## 2. Does a command print the folder?

| Option                                                      | What it costs an adopter                                                                                                             |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| **None: pages use `"${TALOSCONFIG%/*}"`**                   | A shell idiom to read. It needs `TALOSCONFIG` set by `cluster talosconfig` first, as every page that names the folder already has it |
| A command, such as `autark8s cluster runtime-dir <cluster>` | One more command to learn, kept for good. Clearer in a page, and needs no age key                                                    |
| Pages go on spelling it                                     | Impossible to type: the name depends on where the project is, and has a backslash                                                    |

**Recommended: no command.** `cluster talosconfig` already prints a path in the folder, the replace runbook already uses it this way, it works with today's CLI, and it is right on macOS.

**Its weak point:** in a shell whose `TALOSCONFIG` is the person's own, such as `~/.talos/config`, the snapshot would land there, on disk. The pages set it just before.

**Would change it:** a page that needs the folder where `cluster talosconfig` can't run. None was found.

## 3. Is the sign-in kubeconfig in scope?

`cluster kubeconfig --oidc` has the same fault in `~/.config/autark8s/<cluster>/kubeconfig-oidc` ([seen](findings.md#the-fault-with-two-projects)). #1065 does not name it. It lasts longer there: the file does not expire and survives a reboot.

- **In iteration 1 (recommended):** the goal does not hold without it. It is the same name in one more place, and adopters change their shells once.
- **Left out:** a smaller change, and a second upgrade step later. The goal then has to say "admin kubeconfig".

## 4. Is the release note `Breaking`?

**Recommended: yes.** The rule is "something the adopter must do before or after the upgrade", and open shells and a kept snapshot are that. The pull request's title then has `!`. As `Fixed`, the note could not carry its steps under "What to do".
