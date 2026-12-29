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
- A file in the CLI's runtime folder is named through `autark8s cluster runtime-folder`, never by a spelled path. Set a variable and chain the use to it: `folder="$(autark8s cluster runtime-folder <cluster>)" &&`. Written as `"$(…)/file"`, a failed command leaves `/file`, on disk.
- No account of how the tool works: the code and the design docs hold that.

## A runbook is light to read

A runbook is followed by someone doing the work, often under pressure. It is a checklist, not the record of what we learned while writing it.

- **What doesn't change what the reader does leaves the page.**
- **It doesn't state what the reader obviously has.** Nobody moves a control plane without a cluster and a host to move it to, so no section lists them.
- **It doesn't repeat what a command says itself.** Where a command's refusal needs a next step, the page gives it where the command is.
- **One [stop](#a-stop-says-how-to-stop-safely), stated once near the top,** for any result that is not what a step says.
- **No link the reader must follow to go on,** but the hand-off to a procedure the step uses. Each link is one more decision, and a reader who leaves has to find their place again.
- **A picture where the reader would otherwise build one in their head,** such as what runs before, during and after. [The documentation guide](documentation-guide.md#9-diagrams) says when, and when a second one helps.
- **A change that makes a page longer says what the new words let the reader do.** A review says [what the reader would miss or get wrong](documentation-guide.md#10-a-page-is-light-to-read).

## A runbook knows where its knowledge ends

- **It covers the case that was run,** and its opening says which. A reader outside it gets a [stop](#a-stop-says-how-to-stop-safely), never a branch nobody ran.
- **It doesn't invent recovery steps for a fault nobody has seen.** Once it is seen, it gets a troubleshooting page that says what was seen. A guard against a known way to lose data stays, seen or not: the warning rule below decides.
- **It says when there is no way back.** Some failures have already taken the data: every control plane gone and no snapshot, or the last copy unreadable. The page says so in a line, names what is left (restore a backup, install again), and stops.
  - It is like the death of someone close. However much it hurts, at some point all that is left to do is to put their things in a box and go on. More steps don't bring anyone back, and they keep the reader from what can still be done.
  - Our normal operations do their best not to cause data loss, unless erasing is the intent, as with a wipe or an install. That is a rule for what our steps and commands do, not a promise to bring back what a failure took. Keeping an app's data through the loss of a host or a cluster is the app's part, with [replicas](../runbooks/add-an-app.md) and backups outside the cluster.
  - A command refuses only while something better can be done first, and names it. Where nothing can, it does what is still possible and says what is lost.
  - "Out of scope" is a full answer.
- **It doesn't decide what is the operator's to decide.** Their workloads, data and environment are theirs: the page says where to look and leaves the judgement. "Inspect the cluster: its nodes, deployments and pods", not a rule for which of their pods to delete.
- **It doesn't say how another system behaves** unless a step depends on it and a run showed it.
- **A warning stands wherever ignoring it can lose data or leave the reader with no way on,** and only there: among many, the one that matters is missed. A review that asks for a sentence says which of the two it prevents.

## A stop says how to stop safely

Someone who sees something unexpected needs to know at once what not to touch and where to go. A stop says both, in this order:

1. **What to leave alone and what to keep.**
2. **Which of our pages comes next.** Where none covers the case, that there are no steps for it yet.

On a recovery page, for example:

```markdown
**If a step shows something else, stop there.** Change nothing, and keep every VM, disk and snapshot. Stay logged in: a logout can delete a snapshot in the runtime folder. If you are still in step 1, go back to [a control plane has failed](../troubleshooting/control-plane-failed.md) and answer its questions again. If they lead you back here, or from step 2 on, there are no steps for your case yet: leave everything as it is.
```

- **A step whose safe action differs from the page's stop has its own.** Where nothing has to be kept, "stop, and look at the failed check" is enough. After the merge in [Adding an app](../runbooks/add-an-app.md), the app and its volumes stay in place, since removing the app deletes them.
- **It sends the reader back only while the page has changed nothing.** After that, the page they return to can lead to a second sync, wipe or bootstrap, so the stop has its own words on what to keep.
- **Follow the link as the stopped reader would, from each step.** It can lead back to the same page, or to a command the stop forbids, such as a second wipe.
- **"Nothing is lost" and the like stand only where they are true at every step the stop covers.** A reader decides on them what may be thrown away.
- **A stop, a condition or a warning is never removed to make a page smoother.** A stop with nowhere to go is a gap in our pages: the change that finds it says so.
- **A stop never sends the reader to GitHub Discussions.** They need to know now what to leave alone, and an answer there takes time. Only [a control plane has failed](../troubleshooting/control-plane-failed.md) keeps a link, for a reader who has answered all its questions. Beside it stands what never to post there: a snapshot or a secret.

## Troubleshooting stands apart

A page there assumes nothing about how the system got into its state, and doesn't argue for a design: it says what healthy looks like, the commands that show it, and the causes seen. A cause that hasn't been seen goes under "Likely causes", and moves up when it is.

## Recovery pages

A recovery page is read in an outage, possibly at night, by someone who is one wrong command from losing data. The rules above hold for it, and so do these. They cover the runbooks that recover or move a control plane, the procedures those use, and the entry page that leads to them.

### On every recovery page

These prevent damage, and hold without exception:

- **One decision per code block.** A command that makes a change and the check after it are two blocks, and a command that asks stands alone: a pasted block runs past the point where the reader should stop.
- **What guards a command stands above it:** the warning, and what must be true. Below it, it is read too late.
- **A command that asks is answered on the page.** Where the step makes the change, the page lists what the command should show: yes when it does, otherwise no and stop. Where the change must not be made, the answer is no. A question the page doesn't mention invites a yes.
- **Every "don't" says what to do instead,** even if that is to change nothing.
- **After a command: "Expected".** Without it the reader can't tell when to stop. What nobody knows is asked in review, never guessed on the page.

These let a tired reader follow, also one who uses a screen reader or reads in a second language:

- **The first screen tells them whether this is their page, and what not to do.** Its sentences are short. Each link there is one more decision before anything is done, so it has those that lead a reader away safely, "Not sure?" and the stop's, and few others.
- **A step asks them to hold in their head only what that step needs.**
- **Each value is explained where it is first needed,** with the file that holds it. It never comes from the API while the API is down.
- **A term the reader may not know,** such as etcd's or Talos's, is explained just enough to take the step without leaving the page.
- **The machine that runs the VMs is a "host",** as on every other page, and isn't explained again.
- **No test name, issue number or history.** A limit stays only where it changes what the reader does, in their words: "done once, by hand". What a test ran is in [dev-platform-tests.md](dev-platform-tests.md).
- **A time names its scale:** "about 5 minutes on a small cluster".

### A recovery runbook

Its file name is a verb, then the case in the entry page's words: `recover-every-control-plane-with-a-snapshot`.

It opens with these five bullets, always in this order, so that a reader who opened the wrong page sees it here. Each says only what that takes:

```markdown
- **The goal:** <what is true when it is done>
- **Triggered by:** <the case, in the entry page's words: how many control planes, what is gone, snapshot or not>. Not sure? <link to the entry page>
- **Don't:** <the mistake that costs the most here, and what to do instead>
- **You lose:** <what does not come back, or nothing>
- **Time:** <how long, and on what scale>
```

- **Step 1 only checks.** It covers everything the recovery needs, and a failed check stops the reader before anything has changed.
- **A step that can't be undone has a gate** directly above it: it says so, and lists what must be true.
- **A hand-off to a procedure** says how many steps to do, in which shell, and which step to come back to. The procedure's last line sends the reader back.
- **The last step** says when the recovery is done, then what is left for the reader to do.

### The entry page

The entry page is the troubleshooting page that leads each case to its runbook.

- **Its first screen** says who it is for, then whether there is time, and what not to do until the case is known.
- **Then it asks questions,** in an order where each needs only the answers before it. A question has its command, and under it every answer the command can give.
- **Every answer leads somewhere:** a page, the next question, or a passage on the same page.
- **A link to a runbook says what is lost and how long it takes.** It is the last moment to notice a wrong choice.
- **A case nobody has run** says "not tested" first, then what is known and what not to do. It gives no recovery steps.
- **The "Healthy" section comes last:** this reader already knows that the cluster isn't healthy.
