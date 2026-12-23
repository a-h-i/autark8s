# Iteration 1: no page leads a reader into harm

Cut from `main`, for the pages v0.2.0 publishes. It is the documentation content of v0.2.1. The items are in [tracking.md](../tracking.md#iteration-1-no-page-leads-into-harm).

## Scenarios

- **Given** an operator on the restore page whose snapshot file is missing or empty, **when** they follow the page, **then** they reach a check that stops them before the command that wipes etcd, and the check says what to do next.
- **Given** an operator whose etcd does not run for a reason other than lost data, **when** they follow the restore page, **then** they are told to look at why before they wipe.
- **Given** an operator in a terminal on any of the four pages, **when** a step runs `autark8s cluster sync` to read a plan, **then** the page tells them to answer no at its prompt.
- **Given** a cluster of three whose lost control plane is first by name, **when** the operator opens the replace page, **then** the page tells them before its first command that this case is not covered yet, and no later command can run against another cluster's config.
- **Given** a control plane's VM that is `shut off`, or a host that does not answer, **when** the operator reads the entry page, **then** they find their case named, with what is known, what was not run, and what not to do.
- **Given** an operator on macOS, **when** a page names the folder of a snapshot, **then** the path is right for their machine.
- **Given** the runbooks' index, **when** a reader looks for the replace page, **then** it has a row.

## Two parts

- **1a, text only:** everything above. A limit that has no run behind it is stated as a limit, never as steps.
- **1b, after a run:** the replace page works with the first control plane lost, proven by `lost3` losing the first. It replaces 1a's limit line.

## Limits

- No change to a step that a stage runs, unless the stage changes with it and is run.
- The shape of the pages stays: the reshaping is iteration 2.
- The restore-with-snapshot and rebuild pages are not on `main`: their items go to the worker of iteration 0.
