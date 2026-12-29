# Open questions

For the maintainer. All three are about [iteration 7.1](yaml-writes.md#71-the-module-with-the-clusters-of-a-vswitch): `vswitch cluster add` and `remove`. What the later parts ask is [listed there](yaml-writes.md#questions-that-wait-with-them), and waits for 7.1.

## 1. May a first edit change lines nobody asked to change?

- **a. No (recommended).** Costs a text editor in `yamledit`. It replaces about 230 lines of #1842, and may come out longer than they are. Some layouts are refused.
- **b. Yes, the file is reformatted.** Costs nothing: #1842 does this, and refuses when a comment or a value would be lost. Blank lines and aligned blocks go, and Prettier, which the starter configures, writes the file differently again. If this is the answer, 7.1 is not built, and the four faults are all that is left of the iteration for now.

## 2. What happens to a layout the module can't change?

For example a file with mixed line ends.

- **a. It is refused, and the adopter edits by hand (recommended).** The message gives the line and the reason. Costs the adopter that edit. For these two commands it is the whole job, because they change one file and nothing else.
- **b. The library reformats that file.** Fewer refusals, not none: what it writes needs the same checks. Costs two ways of writing to keep, and whether a file is reformatted then depends on its layout.

## 3. Which comments go with a removed cluster?

What is beside and inside the entry goes with it, and a comment with a blank line below it stays. The question is the comment **directly above**.

- **a. It goes (recommended).** It nearly always speaks of that cluster, and #1842 does this. Costs a heading written directly above the first cluster, which can't be told from that cluster's own comment. A blank line below the heading keeps it:

  ```yaml
  clusters:
    # The clusters in Falkenstein.

    # Ann's.
    ci: { addresses: [] }
  ```

- **b. It stays.** Nothing a person wrote is lost. Costs a note about a removed cluster that then stands above the next one, and reads as if it were about that.
