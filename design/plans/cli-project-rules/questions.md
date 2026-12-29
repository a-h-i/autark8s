# Open questions

For the maintainer. All five are about [one way to write YAML](yaml-writes.md).

## 1. What may a first edit do to lines nobody asked to change?

- **a. Nothing (recommended).** Costs the text editor, more than 450 lines, and a refusal for layouts it does not know.
- **b. Reformat the file.** Less code. The encoder alone changes the reference `ci.yaml` by +4 and -36 lines of 66: blank lines and aligned blocks go. Prettier, which the starter configures, writes the file differently again, so it can come back at each edit.

## 2. What happens to a layout the module can't change?

For example an entry that carries an anchor, a list that is an alias, or a file with mixed line ends. A list in brackets over several lines is **not** one of these: `cluster signal` changes it today, and that stays.

- **a. Refuse before anything is changed, and show a layout that works (recommended).** `cluster signal` does so today. The person lays out that entry and runs the command again, which then does all of it, its servers and secrets included.
- **b. Reformat that file through the library.** Fewer refusals, not none: an anchor that something else reads is as unclear to the library, and what it writes needs the same checks. Whether a file is reformatted then depends on its layout, which is what #1834 complains of, and two ways of writing have to be kept.

## 3. Which comments does a removal take?

What is beside and inside an entry goes with it, and a comment with a blank line below it stays. The question is the comment **directly above**. Today there are three answers, each held by a test:

| Command                                      | The comment directly above |
| -------------------------------------------- | -------------------------- |
| `vswitch cluster remove`, the kustomizations | Goes                       |
| `cluster signal remove`                      | Stays                      |
| `observability unset`                        | Stays                      |

- **a. By what is removed (recommended).** The comment goes with a thing that has a name of its own: a cluster, an admin, a VM, a resource. It stays above a setting that is unset and a plain value of a list, because there it often speaks of the setting or of the whole list. All three tests hold. It costs a choice the caller has to make at each removal.
- **b. It always goes.** One rule. `observability unset` and `cluster signal remove` then delete a comment they keep today.
- **c. It always stays.** Nothing a person wrote is lost. A note about a removed cluster then stands above the next one, and reads as if it were about that.

Under a and b, a heading written directly above the first entry goes with that entry. A blank line below it keeps it:

```yaml
clusters:
  # The clusters in Falkenstein.

  # Ann's.
  ci: { addresses: [] }
```

## 4. Which files are in?

Every option has the files a person edits that an ordinary command changes. Files the CLI writes whole and marks as not to be edited stay out of a to c: `generated/`, the files of the shared settings that say so, and `.sops.yaml`. The question is `update`.

- **a. All of its edits, rewritten on the module.** One way everywhere. About ten steps of old releases are written again, and an adopter sees nothing of most of them.
- **b. Mixed (recommended).** The steps that reformat a file today, and the two that add a block at the end of a cluster's file, are rewritten. The other edits by position keep their code, and go through the module's checks and save. Every step is then held to the same promise, at a smaller cost.
- **c. Leave `update` out.** 7.4b goes. The promise then covers ordinary commands only, and has to say so: an update goes on reformatting files, and can shorten a text at the end of a cluster's file.
- **d. Generated files too.** They have no comments of a person to keep. They would gain a replacement in one step, and nothing else.

## 5. How strict is the save about a file that changes meanwhile?

Two things are decided apart, which file it is and what happens if it changed ([the save](yaml-writes.md#the-save)).

- **a. Shared code, two strengths (recommended).** vSwitch files keep the guard they have, for the save and for the removal after a cancellation: one regular file, no links, claimed by a rename, never installed over another. Every other file is compared with what was read and then replaced by a rename; a symbolic link is followed. Costs: two strengths to keep and explain. For the other files, a save by someone else between the comparison and the rename is lost.
- **b. The guard for every file.** That gap closes everywhere. A project that links its `autark8s.yaml` is refused where it works today, the file system has to allow hard links, and for a moment the file is not there: a crash then leaves it in a temporary folder.
- **c. The plain replace for every file, vSwitch files included.** The least code. It loses exactly this:
  - An editor's save in the gap between the comparison and the rename is overwritten, with no message.
  - The original is not kept aside, so there is nothing to recover it from.
  - If links are followed there too, `hetzner vswitch delete` can delete, and the sync can change, a file outside the project that nobody named.
