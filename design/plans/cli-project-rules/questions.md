# Open questions

For the maintainer. Both are about [iteration 7.1](yaml-writes.md#71-the-module-with-the-clusters-of-a-vswitch): `vswitch cluster add` and `remove`. What the later parts ask is [listed there](yaml-writes.md#questions-that-wait-with-them), and waits for 7.1.

## 1. Is 7.1 built?

- **a. Yes (recommended).** A first edit changes no line nobody asked to change. A layout the module can't keep is refused, with the place and what to write by hand. It is also the trial that shows whether the other files should follow. It costs:
  - **A text editor in `yamledit`.** It replaces about 230 lines of #1842, and may come out longer than they are.
  - **Two layouts #1842 takes today are refused:** a file that is not UTF-8, and a removed cluster whose entry has an explicit mapping key, `? ci`. Mixed line ends are refused by both.
  - **Two ways to edit one file, for a while.** `hetzner vswitch sync` goes on reformatting the file that `vswitch cluster add` keeps, until it is moved too.
  - **A decision on #1842 changes.** Its scenarios turned a text edit down for these two commands, and write the file as `sync` does. They expected this module to replace that later.
- **b. No.** #1842's way stays: a first edit reformats the file, and is refused when a comment or a value would be lost. Only [the four faults](yaml-writes.md#faults-to-fix-now) are fixed. It costs no new code. Blank lines and aligned blocks go, and Prettier, which the starter configures, writes the file differently again, so the change can come back at each edit.

There is no third way that reformats only the hard layouts: the result would fail the check that untouched lines stay, and mixed line ends would be refused all the same.

## 2. Does the comment directly above a removed cluster go with it?

What is beside and inside the entry goes, and a comment with a blank line below it stays. That a comment **inside** goes makes scenario 4 of #1842 clear, which names only those beside and directly above. #1842 does it already.

- **a. It goes (recommended).** It nearly always speaks of that cluster, and scenario 4 says so. It costs a heading written directly above the first cluster, which can't be told from that cluster's own comment. A blank line below the heading keeps it:

  ```yaml
  clusters:
    # The clusters in Falkenstein.

    # Ann's.
    ci: { addresses: [] }
  ```

- **b. It stays.** No comment above an entry is lost; those beside and inside still go. It costs a change to scenario 4, which is approved, and a note about a removed cluster that then stands above the next one and reads as if it were about that.
