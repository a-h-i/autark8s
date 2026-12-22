# Writing runbooks

Three kinds of document live under `docs/`. Each answers one question.

| Folder             | Answers                     | A file is                                    |
| ------------------ | --------------------------- | -------------------------------------------- |
| `runbooks/`        | What do we want?            | A goal, and the path to it                   |
| `procedures/`      | How is this one thing done? | A step that several runbooks share           |
| `troubleshooting/` | What is wrong?              | What healthy looks like, and how to check it |

[Quickstart](../quickstart.md) is the other kind of page: from an empty folder to a first cluster. The runbooks assume that is done, but for the few that prepare it or vary it.

## A runbook has a goal

Before writing one, ask: when would we want this as the end result? "A new cluster" and "more capacity for a cluster" are goals. "An installed host" isn't: nobody wants a host that no cluster uses, so installing one is a step on the way to a goal.

- **Every runbook opens with its goal and its trigger,** right under the title:

  ```markdown
  - **The goal:** <what is true when it is done>
  - **Triggered by:** <what makes us do it>
  ```

- **The path follows the goal.** Start from what the goal needs first, and the steps fall into order. A step in the wrong place is a sign the runbook has the wrong goal.
- **A goal repeats.** Work done once, such as a first build, a migration or a proof, isn't a runbook: follow it once and keep what it taught.
- **Write it from a real run.** A goal nobody has reached gets a file that says so, and what is known: `Missing: no steps are recorded for this goal.` The files that say so are the list of what is left to write. Such a file is in `web-docs/nav.yaml`'s `exclude`, and no published page links to it, until its steps are written.

## A procedure does one thing to one thing

A step that two runbooks need moves to `procedures/`, so it is written once. It says what it needs before it starts and what it leaves behind, and it can be followed by itself.

## A step is a command and what to expect

- The command, the result that means it worked, and where to look when it didn't.
- No check that a script or playbook already makes.
- No account of how the tool works: the code and the design docs hold that.
- Written to the reader who runs it. What a coding agent may do is in the project's `AGENTS.md`, never in a page.

## Troubleshooting stands apart

A page there assumes nothing about how the system got into its state, and doesn't argue for a design: it says what healthy looks like, the commands that show it, and the causes seen. A cause that hasn't been seen goes under "Likely causes", and moves up when it is.
