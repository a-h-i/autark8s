# The autark8s CLI

The `autark8s` command creates and maintains autark8s projects. It is one Go module.

## Run it

```sh
cd cli
go run ./autark8s --help     # run from source
go build -o autark8s ./autark8s
go test ./...
```

The `go` check runs `gofmt`, `go vet` and the tests, with every other check: `mise run check`, the pre-push hook and CI.

## Layout

```
cli/
├── autark8s/
│   ├── main.go                  builds the command and runs it; nothing else
│   └── cmd/
│       ├── root.go              the autark8s command
│       ├── init.go              a command without subcommands: one file
│       ├── add/                 a command with subcommands: a folder
│       │   ├── add.go           the command itself
│       │   ├── host.go          one file per subcommand
│       │   ├── cluster_topology.go
│       │   ├── cluster_tofu.go
│       │   └── vswitch.go
│       └── flags/               the flags every command shares
└── internal/
    └── project/                 what the commands do to a project
```

## Where code goes

- **A command is one file in `cmd/`,** named after it.
- **A command with subcommands is a folder in `cmd/`,** named after it: the command in `<name>.go`, and each subcommand in a file of its own. A subcommand that gets subcommands becomes a folder inside it, the same way.
- **A command's file holds its wiring only:** its name, its help, its flags, and one call into `internal/`. What the command does to a project is in `internal/`, where it is tested without a command line.
- **A flag more than one command takes** is in `cmd/flags/`.
- **A component a cluster can add is one file in `internal/component/`,** named after it, and a line in that package's list. It says what it adds to which layer; `internal/kustomization/` does the editing, and `internal/topology/` answers what the topology says about a cluster.

## What every command holds to

- **It never overwrites a file.** A command that would write a file that exists stops and says so.
- **What it writes is valid.** A starter file passes its schema as written, and names only hosts, volume groups and IDs the project has. A command asks for the facts it cannot write a valid file without.
- **It finds the project by itself:** the nearest folder, from the working folder upwards, that holds `autark8s.yaml`. `--project <folder>` starts the search elsewhere.
