# Open questions

For the maintainer. All five are about [one way to write YAML](yaml-writes.md).

## 1. What may a first edit do to lines nobody asked to change?

- **a. Nothing (recommended).** Costs the text editor, about 450 lines, and a refusal for layouts it does not know.
- **b. Reformat the file once.** Less code, and later edits are quiet. The first diff is large: 36 of 67 lines of the reference `ci.yaml`. Blank lines and aligned columns are lost, and Prettier, which the starter configures, writes the file differently again.

## 2. What happens to a layout the module can't change?

For example a value with an anchor on it, or a list in brackets over several lines whose last entry goes.

- **a. Refuse, name the line, write nothing (recommended).** `cluster signal` does so today. The person edits one line by hand.
- **b. Reformat that file through the library.** The command always works. The result depends on the layout, which is what #1834 complains of, and two ways of writing have to be kept.

## 3. Which comments does a removal take?

Today `vswitch cluster remove` and the kustomizations take the comment above an entry, and `observability unset` keeps it. Tests hold both.

- **a. Two rules, by what is removed (recommended).** An entry that names a thing (a cluster, an admin, a resource) goes with the comment directly above it. A setting that is unset leaves the comment above it, because it often says why. This keeps today's tests, and costs the module a second verb.
- **b. One rule: the comment directly above always goes.** Simpler to explain. `observability unset` then deletes a comment it keeps today.
- **c. One rule: it always stays.** Nothing a person wrote is lost, and a note about a cluster stays above the next one.

## 4. Which files are in?

- **a. Files a person edits (recommended),** the steps of `update` that write them through the library included. Files the CLI writes whole and marks as not to be edited stay out: `generated/`, the shared settings and `.sops.yaml`. They have no comments of a person to keep, and writing them whole is what removes a stale entry.
- **b. Generated files too.** They would gain a replacement in one step, and nothing else.
- **c. Leave `update` out.** 7.4 is smaller. An adopter's files are then still reformatted at an update that moves a setting, and the old writer stays.

## 5. How strict is the save about a file that changes meanwhile?

The vSwitch save moves the file aside, checks it again and links the new one in. It refuses symbolic and hard links. The other writers check nothing, and most write in place.

- **a. One save for all: compare with what was read, then replace in one step (recommended).** It follows a symbolic link to its target, as `cluster signal` does. It gives up the last instant between the comparison and the replacement, and the vSwitch file's refusal of links.
- **b. The vSwitch save for all.** It closes that instant. The file is missing for a moment, a crash there leaves it in a temporary folder, and a project that links its `autark8s.yaml` is refused where it works today.
- **c. Each keeps its own.** Nothing changes for the vSwitch, and "every file is written the same way" is not true.
