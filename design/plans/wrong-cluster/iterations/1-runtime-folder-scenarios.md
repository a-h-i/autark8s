Status: draft

# A command says where a cluster's files are

Iteration 1 of [the plan](../design.md#1-a-command-says-where-a-clusters-files-are). The command is `autark8s cluster runtime-folder <cluster>`.

In each scenario the project has a cluster `c`, and the runtime folder is in memory unless it says otherwise. Read scenario 4 on its own: it keeps a snapshot, which holds every Secret, off the disk.

## Scenarios

**1. The command prints the folder, with no age key**

- **Given** no age key, no host and no cluster that answers
- **When** I run `autark8s cluster runtime-folder c`
- **Then** it succeeds, and stdout is `<runtime folder>/autark8s/c` and a newline, nothing else

**2. The folder is ready to write into**

- **Given** the cluster has no folder yet
- **When** I run the command
- **Then** the folder it prints exists, and it and `autark8s/` above it have mode 0700

**3. A snapshot taken earlier is still there**

- **Given** I wrote `etcd.snapshot` into the folder the command printed
- **When** I run the command again
- **Then** it prints the same folder, and the file is there, unchanged

**4. A runtime folder on a disk is refused**

- **Given** the runtime folder is on a disk
- **When** I run the command
- **Then** it fails and says the folder is not on tmpfs, stdout is empty, and nothing is made in the runtime folder

**5. A wrong place or a wrong name gives no folder**

- **Given** I am outside a project, or I name a cluster the topology does not have
- **When** I run the command
- **Then** it fails and says which of the two is wrong, stdout is empty, and nothing is made in the runtime folder

## How they are shown

By unit tests of the command, and by nothing else ([decided](../decisions.md#unit-tests-show-it-and-no-live-run)). `Proven live: no`, with that reason.

- **The builder writes the tests from these scenarios,** and the reviewer compares them with the approved text. No separate acceptance tests are written, and nothing stops the builder changing a test.
- **No new harness is needed.** The command's tests already make a throwaway project and answer for `findmnt` (`project` and `command` in `cli/autark8s/main_test.go`).

## Not covered

- **macOS, where the command makes the RAM disk:** the tests of the runtime folder hold that, and the command adds nothing to it.
- **No `--oidc`:** no page and no adopter relies on a flag that is not there.
- **The pages, stages and project texts, and the step of `autark8s update`:** review reads them against [the list](../findings.md#every-place-that-spells-the-folder). The update step's own tests are the builder's.
