# Open questions

For the maintainer, about [iteration 7](yaml-writes.md). Two are open. Neither holds up 7.1.

## 3. Does a comment above a removed signal go too?

He decided that the comment directly above a removed cluster [goes with it](#2-does-the-comment-directly-above-a-removed-cluster-go-with-it). `admin remove`, `host remove` and the entries `cluster sync` takes out do the same today. `cluster signal remove` keeps it, and the comment then stands above the next signal, as if it were about that one. It matters in [7.9](yaml-writes.md#79-cluster-signal-and-host-pull).

- **a. It goes (recommended).** Every command that removes an entry follows one rule. It costs a comment that stays today, such as a heading written directly above the first signal.
- **b. It stays.** Nothing changes for an adopter. The module then needs a choice about comments, for this one command.

`observability unset` keeps its comment either way. It takes out a setting, not an entry of a list, and a comment there explains the setting.

## 4. Does v0.2 get the fix of `admin remove` in a patch?

v0.2.4 has the fault: with a comment beside `admins:`, removing the only admin, who has no age key, leaves a file no command can read. [The security policy](../../../SECURITY.md) promises the newest minor line fixes like this one. The fix is 7.2, which needs 7.1 and #1842 first, so it can't be copied to the v0.2 branch alone.

- **a. No (recommended).** It ships with the first minor release that has 7.2. Nothing is lost without a word: the next command fails, and moving `{}` up beside `admins:` repairs the file. It costs v0.2 a known fault until then, and a line in its notes that says how to repair it.
- **b. Yes, as a change of its own on the v0.2 branch:** the encoder puts the comment after the empty value. It was tried and reads back. It costs a fix that never lands on `main`, against [the release flow](../../../docs/contributing/release-flow.md#8-backporting-a-fix), and is the separate small fix his first answer turned down.

## Decided

By the maintainer on 2026-12-29, in his words as the lead passed them on.

### Do the four YAML faults on `main` get issues and small fixes now?

> One unified yaml module, which already exists. It becomes the owner. For encoding, editing and reading

[How the lead reads it](yaml-writes.md#what-the-maintainer-decided): no separate small fixes, and each fault is fixed in the iteration that moves its writer.

### 1. Is 7.1 built?

> yes, no untouched line changes, unknown layouts refused

A first edit changes no line nobody asked to change. A layout the module can't keep is refused, with the place and what to write by hand. #1842's way, which reformats the file, was turned down.

### 2. Does the comment directly above a removed cluster go with it?

> yes, it goes

What is beside and inside the entry goes too. A heading directly above the first cluster can't be told from that cluster's own comment, and a blank line below the heading keeps it:

```yaml
clusters:
  # The clusters in Falkenstein.

  # Ann's.
  ci: { addresses: [] }
```
