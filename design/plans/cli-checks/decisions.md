# Decisions

What is only proposed is in [questions.md](questions.md).

## Checks and commands

### The facade is the interface for commands

- **Decided (the maintainer, 2026-12-31):** the rules live in `topology` and run in its existing validation. A command never names a check and never calls the runner.
- **Rejected:** checks that a command can call by name. A command would then have to know which checks matter to it.

### An outside tool's answer is a method of the facade

- **Decided (the maintainer, 2026-12-31):** when a command first needs one, it is a method of the facade, with its code in a package below. None is built now.

## The runner

### Checks run at once within a limit, and one collector prints

- **Decided (the maintainer, 2026-12-31):** reports never overwrite each other, and the other checks go on while a download waits.

## Downloads

### A download has a time limit, retries a little and ends in a clear error

- **Decided (the maintainer, 2026-12-31):** and the help and the docs say what needs the network.
- **Rejected:** a retry of ours around `cosign`, `flux`, `kubeconform` or `tofu`. Each has its own already, so three of ours would make nine attempts. OpenTofu's modules are the exception: it makes one attempt.
- **Rejected:** a time limit on the whole provider download. It would cut off a slow line that still moves.
