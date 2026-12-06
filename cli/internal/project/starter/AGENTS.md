# AGENTS.md

Instructions for coding agents working in this autark8s project. The platform's documentation is at [github.com/a-h-i/autark8s](https://github.com/a-h-i/autark8s/blob/main/README.md).

## What this repository is

Everything this project's hosts and clusters run is described here; the rest comes from the autark8s release that `mise.toml` pins.

1. `autark8s.yaml` holds the project's settings, and `topology/` what each host offers and which cluster runs on which hosts.
2. Ansible installs the hosts and sets them up to run VMs.
3. OpenTofu creates the VMs, which run Talos Linux, and bootstraps each cluster.
4. Flux applies `kubernetes/` from `main` to each cluster, so every merge to `main` is a deploy.

## Safety rules

- **Root:** never run `sudo`, `su`, `run0` or `pkexec`. Give the person the exact command, then check the result once they have run it.
- **Secrets:** never generate, write, decrypt, print or read the value of a secret: not from a `*.sops.yaml`, not from a cluster (`kubectl get secret -o yaml`), not from disk (`~/.ssh/`).
  - You may write everything around a secret: the manifests that use it, and the keys it must hold. A SOPS file's keys are plain text, so you can see what a file holds without decrypting it.
  - A new secret file is yours to create, with `autark8s-secret-skeleton`: it writes the file encrypted, with the keys you name and empty values. The person fills them in with the `sops edit` command it prints. Never add a key to an encrypted file with an editor.
  - The autark8s scripts may encrypt and decrypt, and you may run them. They keep decrypted values in memory, under `$XDG_RUNTIME_DIR/autark8s/<cluster>/`. Never copy a value out of there.
  - Never run `ansible-inventory --list` or print a host's variables: the inventory decrypts each host's secrets into them.
  - Public keys are not secrets: SSH `authorized_keys` entries and age recipients.
- **Clusters and hosts:** reading is fine. Anything that changes one needs the person's explicit OK first:
  - `tofu apply`;
  - `talosctl apply-config`, `upgrade` or `reset`;
  - `kubectl apply`, `edit` or `delete`, and suspending Flux;
  - `ansible-playbook` against a host.
- **Never remove a `prevent_destroy`** to get an apply through. Never force-push `main`.
- **Commit and push only when asked.** A merge to `main` is a deploy.

## Where to look

| You are about to                                                                                  | Follow                                                                                            |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| Do a task that has a runbook: a new app, a new cluster, one more host, a new observability tenant | [the runbooks](https://github.com/a-h-i/autark8s/blob/main/docs/runbooks/README.md), step by step |
| Do one step several runbooks share: install a host, upgrade Talos, add an admin                   | [the procedures](https://github.com/a-h-i/autark8s/blob/main/docs/procedures/README.md)           |
| Find out what is wrong                                                                            | [troubleshooting](https://github.com/a-h-i/autark8s/blob/main/docs/troubleshooting/README.md)     |
| Learn what a file or field of this project means                                                  | [the project's files](https://github.com/a-h-i/autark8s/blob/main/docs/project/)                  |

A tool's `--help`, or its header, says what it does and how to call it.

## Reading a cluster or a host

Do these yourself; don't ask the person to run them and paste the output.

- **Kubernetes:** `eval "$(autark8s-kubeconfig <cluster>)"`, then `mise exec -- kubectl get ...`. Leave out `--oidc`: it opens a browser and waits.
- **Talos:** `talosctl --talosconfig "$(autark8s-talosconfig <cluster>)" ...`, for reads such as `get`, `logs` and `dmesg`.
- **Capacity:** `autark8s-host-capacity` shows what each host has and what its VMs are allocated, from the files alone.
- **A host:** `ssh root@<host>` uses the person's SSH agent. You never see the key.
- **Your setup:** `autark8s-doctor` says what is missing on this machine.

If one of these fails for lack of a key or of access, say so once and name the command. Don't work around it.

## How to work

- **Look at precedent first.** Before adding a patch or a setting, read how the other clusters and apps here already do the same thing.
- **Settle what is hard to reverse before building:** which cluster hosts it, its names, its hostname. Offer two or three options with what each costs, and ask.
- **Dry runs are yours.** Run `mise run check`, `kustomize build`, `kubectl diff` and `autark8s-tofu <cluster> plan -out=<file>` yourself. Then ask for one OK that covers every apply.
- **Secrets the person must supply:** create every file first with `autark8s-secret-skeleton`, then ask for all the values in one message. Per file: its path, its keys, where each value comes from, and the `sops edit` command.
- **A breaking merge:** say when a merge to `main` would break a running cluster the moment Flux applies it.
- **Nothing proves a change live but the cluster.** The checks are static. After an apply, verify what a user would see, for every kind of user: the admin's path, a plain member's, and no sign-in at all. Look at logs, public URLs and Flux's status before you say it works.
- **Reports:** the first line says what state the work is in: uncommitted, committed, pushed, or applied. End with at most one explicit question.
