# Open questions

For the maintainer, about [iteration 7](yaml-writes.md). Two are open. Neither holds up 7.1.

## 3. Does a comment above a removed signal go too?

He decided that the comment directly above a removed cluster [goes with it](#2-does-the-comment-directly-above-a-removed-cluster-go-with-it). `admin remove`, `host remove` and the entries `cluster sync` takes out do the same today. `cluster signal remove` keeps it, and the comment then stands above the next signal, as if it were about that one. It matters in [7.9](yaml-writes.md#79-cluster-signal-and-host-pull).

- **a. It goes (recommended).** Every command that removes an entry then follows the rule he chose for clusters. It costs a comment that stays today, such as a heading written directly above the first signal, and the person is not asked.
- **b. It stays.** Nothing is deleted that is kept today. It costs a second rule: an adopter has to know that signals differ from clusters, and a comment about a removed signal can read as if it were about the next one. It is little extra code, because `observability unset` keeps its comment and the module has to allow that anyway.

**The reviewer of this plan prefers b:** the decision was about clusters and doesn't settle signals, and a comment someone wrote should not start to disappear until he chooses that.

`observability unset` keeps its comment either way. It takes out a setting, not an entry of a list, and a comment there explains the setting.

## 4. Does v0.2 get the fix of `admin remove` in a patch?

With a comment beside `admins:`, removing the only admin, who has no age key, leaves an `autark8s.yaml` the next command can't read. By its code v0.2.4 has the fault; its released binary was not run. [The security policy](../../../SECURITY.md) gives the newest minor line fixes like this one. On `main` the fix is 7.2, the next iteration after 7.1. It rests on the new module, so a cherry-pick will hardly apply.

- **a. No patch.** The fix ships with the first minor release that has 7.2. It costs v0.2 a known fault until then. The next command fails, and moving `{}` up beside `admins:` repairs the file.
- **b. A backport by hand, after 7.2 is on `main` (recommended).** First the fault is confirmed on the released v0.2 binary. Then the v0.2 branch gets the smallest fix that does the same, with 7.2's regression test, in a pull request that names 7.2's. [The release flow](../../../docs/contributing/release-flow.md#8-backporting-a-fix) says to do this when a cherry-pick doesn't apply. It costs the wait for 7.2, and a second way of fixing it that only v0.2 has. If v0.3 ships first, v0.2 is the previous line, which the policy gives only security fixes and fixes for data loss.
- **c. A fix on the v0.2 branch alone, now.** It is the fastest. It costs a release fix that `main` doesn't have, against the release flow, where a fix lands on `main` first.

The same goes for the save of `hetzner vswitch sync` (7.3), if the supported line has that fault.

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
