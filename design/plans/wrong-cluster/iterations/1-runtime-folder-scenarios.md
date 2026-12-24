Status: draft

# A command says where a cluster's files are

Iteration 1 of [the plan](../design.md#1-a-command-says-where-a-clusters-files-are). The command is `autark8s cluster runtime-folder <cluster>`.

## Scenario

**The command makes the folder when it is missing, and prints it**

- **Given** a project with a cluster `c` that has no folder yet, a runtime folder in memory, and no age key
- **When** I run `autark8s cluster runtime-folder c`
- **Then** the folder `<runtime folder>/autark8s/c` exists, and stdout is its path and a newline, nothing else

## How it is shown

By a unit test of the command that the builder writes from this scenario ([decided](../decisions.md#unit-tests-show-it-and-no-live-run)). `Proven live: no`, with that reason.

## Not covered

- **The tmpfs check and the RAM disk on macOS:** the command gets them from the runtime folder code the other commands use, tested in `cli/internal/runtimedir/runtimedir_test.go`.
- **No `--oidc`:** no page and no adopter relies on a flag that is not there.
- **The pages, stages and project texts, and the step of `autark8s update`:** review reads them against [the list](../findings.md#every-place-that-spells-the-folder). The update step's own tests are the builder's.
