# The autark8s CLI

The `autark8s` command creates and maintains autark8s projects. It is one Go module.

## Run it

```sh
cd cli
go run ./autark8s --help     # run from source
go build -o autark8s ./autark8s
go test ./...
```

Go tools find the module from `cli/`: open your editor there, or run its Go linters and language server from there. From the repo root, which has no `go.mod`, they report every import of the module as missing.

`mise run check` runs `go vet` and checks the formatting, `mise run unit:cli` runs the unit tests, `mise run unit:cli-race` runs every test under the race detector and `mise run 'integration:*'` the integration tests, a suite for each area in [tests/](tests/). The pre-push hook and a pull request run the unit tests and the integration tests; the race detector runs each night and on a manual start of the `check` workflow.

## Layout

```
cli/
├── autark8s/
│   ├── main.go                  builds the command, wires interruption, and runs it
│   ├── interrupt.go             handles Ctrl-C, SIGTERM and SIGHUP with a 3-second wait
│   └── cmd/
│       ├── root.go              the autark8s command
│       ├── init.go              a command without subcommands: one file
│       ├── cluster/             a command with subcommands: a folder
│       │   ├── cluster.go       the command itself
│       │   ├── add.go           a subcommand: one file
│       │   └── access.go        or one file for a few that belong together
│       ├── add/, admin/, host/, repo/, secret/, vswitch/
│       │                        the other commands with subcommands
│       ├── tofu/                the tofu command, in a folder because `cluster tofu` runs it too
│       ├── completion/          offers a project's own names and the words the CLI takes when the shell completes a command's line
│       ├── flags/               the flags every command shares
│       ├── interact/            the rules every command follows for prompts, flags and `--apply`
│       └── report/              prints the files a command wrote, relative to the project's root
├── gendocs/                     writes docs/cli/autark8s.md from the commands' help: `mise run cli-docs`
├── tests/                       integration test suites (`hostremove/`, `ingest/`, `update/`) and `updatejourney/`, the program behind `mise run update-journey`
└── internal/                    what the commands do: a package per subject, described in its package comment
    ├── project/                 creates a project, its hosts and its clusters, and finds the one a path is in
    ├── component/               the components a cluster can add, one file each
    ├── topology/                reads a project's topology, and says where its folders are
    ├── release/                 names a release's artifacts, reads GitHub and the registry, and verifies them
    ├── update/                  moves a project to a newer release
    ├── check/                   runs the checks, which it holds as scripts in home/
    ├── terminal/                the two output streams, filtered, and the raw ones for the programs that need them
    └── …
```

## Where code goes

- **A command is one file in `cmd/`,** named after it.
- **A command with subcommands is a folder in `cmd/`,** named after it: the command in `<name>.go`, and each subcommand in a file of its own. A subcommand that gets subcommands becomes a folder inside it, the same way.
- **A command's file holds its wiring only:** its name, its help, its flags, and one call into `internal/`. What the command does to a project is in `internal/`, where it is tested without a command line.
- **A command takes the project's files from `internal/model`,** changes them in memory and saves them; `update` reads old layouts by itself. A rule across files goes in `internal/topology`, what a setting means in `internal/project`, and a rule that has to ask a DNS driver in `internal/dns`, since `model` can't import that. Rejected: the facade in `project` itself, beside its SSH, `sops` and templates.
- **A flag more than one command takes** is in `cmd/flags/`.
- **An argument that names something of the project** is completed by `cmd/completion/`: the command sets `ValidArgsFunction: completion.Names(<kind>)`, or `completion.Repeated(<kind>)` where it takes several names without duplicates; a flag's value takes the same through `cmd.RegisterFlagCompletionFunc`, or a helper of its own such as `completion.VM`.
- **A command names the files it wrote with `cmd/report/`:** `created` and `changed` lines, each path relative to the project's root, so the output is the same from any folder.
- **A command with a plan of steps shows and runs it with `cmd/planrun/`.** What it says of a change comes from the strategies ([how plans are built](../design/cluster-plans.md)).
- **A component a cluster can add is one file in `internal/component/`,** named after it, and a line in that package's list. It says what it adds to which layer; `internal/kustomization/` does the editing, and `internal/topology/` answers what the topology says about a cluster.

## A command's help

The help is the command's reference: `--help` prints it, and `mise run cli-docs` writes it into [docs/cli/autark8s.md](../docs/cli/autark8s.md), which the `cli-docs` check keeps current.

- **`Short`:** one line, on every command.
- **`Long`, on every command that runs:** what it changes in the project, which files, and what it leaves to the reader. A command that only groups others has `Short` alone.
- **`Long` is Markdown that reads well in a terminal:** paragraphs split by a blank line, lists as `- ` lines, file names, commands and values in backticks. No columns lined up with spaces.
- **`Example`, on every command that runs:** one to three invocations, each on one line, indented two spaces, with the reference project's names (`production`, `ci`, `epyc-7502`). Each runs as written, in order, in a project that has what the command needs.
- **A flag's description:** lowercase, no full stop, the default in parentheses when it is computed.

## What every command holds to

- **It is `autark8s <noun> <verb>`,** and the project's own verbs, such as `check`, sit at the top, so `autark8s <noun> --help` lists what can be done to one thing. A provider's API is a noun of its own, such as `hetzner`. Rejected: the verb first, which lists nothing for one cluster; and a command for each step or script, which makes every flow as long as its steps.
- **`<noun> prove` reads the live host or cluster,** where `check` reads the project's files.
- **It never replaces a file that exists.** A command that would write a new file where one exists stops and says so. The project's shared files it edits in place: `autark8s.yaml` gains or loses the entries the command is about, a cluster's `kustomization.yaml` files gain a component's entries and keep the rest, and `.sops.yaml` is rewritten from `autark8s.yaml`.
- **What it writes is valid.** A starter file passes its schema as written, and names only hosts, volume groups and IDs the project has. A command asks for the facts it cannot write a valid file without.
- **It decides from the files, not from what a run just changed.** A command that was interrupted finishes when it runs again.
- **It writes all or nothing.** A command that fails leaves nothing behind, or what it needs to go on.
- **Each format has one owner in `internal/`:** the project's folders and the host files in `topology`, the module sources and the releases in `release`.
- **It asks through `interact`,** which owns `--apply`, the terminal check and the answer.
  - **Every value has a flag or an argument,** and a prompt only fills one that is missing. Outside a terminal a missing one is an error, so a script never hangs. The error names all that are known to be missing: `dns provider add` asks for the driver first, since the driver says what else it takes.
- **It prints to `cmd.OutOrStdout()` and `cmd.ErrOrStderr()`,** and gives the same two to a script or a tool it runs. `internal/terminal` owns both streams, set once on the root command: a control character shows as `?`, line breaks, tabs and ordinary Unicode stay, and a carriage return before a line break is dropped. The `lint:terminal-output` check refuses `os.Stdout`, `os.Stderr` and `fmt.Print` in the CLI's other non-test Go code (leaving out `internal/tool/tooltest/`, `gendocs/`, `genflows/`, `tests/` and comment lines starting with `//`).
  - **Text from a host, a provider or a file inside a line of ours goes through `printable.Text`:** the stream can't tell its line break from ours.
  - **What needs the stream as it is asks for it with `terminal.Raw`:** `ansible-playbook`, `tofu plan` and `tofu apply`, the `autark8s` of another release that `update` starts, the orange line of `host capacity`, the bell of `hetzner auction watch` and the secret of `host passphrase`, which is printed as it is. `autark8s tofu` and `cluster tofu` become `tofu`. What Ansible and OpenTofu print is not filtered, text of a host or a provider in it included.
  - **A tool whose output is captured for an error runs without colour,** such as `tofu init -no-color`: its colours would show as `?[31m`.
- **It runs the project's pinned tools, or stops with an error,** never whatever is on `PATH` in their place. A project whose `mise.toml` mise refuses, such as an untrusted one, stops the command with mise's error.
  - Cancelling a command sends SIGTERM to a tool whose output the command reads. Streaming runs (`tofu` plan, apply and init, `ansible-playbook`) end by themselves: a second interrupt would make `tofu` quit without saving its state.
  - `interrupt.go` handles `Ctrl-C`, `SIGTERM` and `SIGHUP` (when not already ignored) process-wide with a 3-second wait, waits for `tool.Attached` commands (including mutating `git` commands in `update`), and exits `130` (or `0` when the work finished).
- **It finds the project by itself:** the nearest folder, from the working folder upwards, that holds `autark8s.yaml`. `--project <folder>` starts the search elsewhere.
