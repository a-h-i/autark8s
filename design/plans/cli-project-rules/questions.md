# Questions for the maintainer

About [iteration 7](yaml-writes.md). Two are open.

## Open

Both are the maintainer's to answer.

### 1. Is the layer our own code, or the library `yamldoc` behind the same interface?

- **A. Our own, led by `yaml.v3`** (recommended). About 1,000 to 1,200 lines to keep. The parser that validates a file is the one that edits it. It read and wrote back 2,186 of the corpus's 2,187 layouts.
- **B. `gitlab.com/phpboyscout/go/yamldoc`.** We estimate 150 lines of ours. It makes the same promise with nearly the same comment rules, and did 61,752 of 61,987 edits on this repository's files as wanted. But it reads 987 of the 2,187 layouts: it follows YAML 1.2 where `yaml.v3` is lenient, such as a closing brace at its key's column. A command would then refuse a file that `autark8s check` takes. It is 35,800 lines by one author, begun in July 2026, and before 1.0.

The interface is the same for both, so B can replace A later without touching a command. [The measurements](yaml-writes-findings.md#what-the-libraries-can-keep).

### 2. How is the first cluster of an empty vSwitch written?

The layer writes a new value like the one before it. With none before it, it needs one default, for every file:

- **A. A block** (recommended). It is what `yaml.v3` writes for a map, and what an admin or a list of issuers looks like. The second cluster then follows the first.

  ```yaml
  clusters:
    ci:
      addresses: []
  ```

- **B. One line,** `ci: { addresses: [] }`, as the starter and the reference project have it. The layer would need a rule for when a value is short enough, or the caller would ask for it.

## Decided

By the maintainer on 2026-12-29, in his words as the lead passed them on.

### Do the four YAML faults on `main` get issues and small fixes now?

> One unified yaml module, which already exists. It becomes the owner. For encoding, editing and reading

[How the lead reads it](yaml-writes.md#what-the-maintainer-decided): no separate small fixes, and each fault is fixed in the iteration that moves its writer. One of the four, the undo of `cluster add`, he then accepted as [a limit](yaml-writes.md#an-accepted-limit-the-undo-of-cluster-add).

### 1. Is 7.1 built?

> yes, no untouched line changes, unknown layouts refused

**Since then:** he turned down [how it was built](yaml-writes.md#why-it-is-designed-again) on 2026-12-30. What he decided about lines stands. With the new design almost no layout is unknown.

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

### 3. Does the comment directly above a removed signal go too?

> yes same for signals

It is the same rule as for a removed cluster. `cluster signal remove` keeps such a comment today, so this changes what an adopter sees, in [7.9](yaml-writes.md#79-cluster-signal-and-host-pull). `observability unset` keeps its comment: it takes out a setting, not an entry of a list.

- **Turned down:** keeping it. The reviewer of the plan preferred that, because a comment someone wrote should not start to disappear until the maintainer chose it.

### 4. Does v0.2 get the fix of `admin remove` in a patch?

> yeah let's backport that fix to v0.2 if possible

**How the lead reads it:**

- A backport by hand, after [7.1](yaml-writes.md#71-the-layer-with-admin-remove) is on `main`. [The release flow](../../../docs/contributing/release-flow.md#8-backporting-a-fix) says to do that when a cherry-pick doesn't apply, and 7.1 rests on a module v0.2 doesn't have.
- First the fault is confirmed on the released v0.2 binary. By its code v0.2.4 has it.
- The branch gets the smallest fix that does the same, with 7.1's regression test, in a pull request that names 7.1's.
- Before the backport is opened, the supported line is checked. If v0.3 has shipped, [SECURITY.md](../../../SECURITY.md) limits v0.2 to security and data-loss fixes, until v0.4 ships or 90 days after v0.3's first release, whichever comes first. A malformed file a person can repair by hand is not by itself data loss, so the fix is first confirmed to qualify.
- If it doesn't qualify, or can't be done there, it is dropped, and the reason is recorded here.
- The save of `hetzner vswitch sync` (7.2) is looked at in the same way, if the supported line has that fault.

**Turned down:** no patch, and a fix on the v0.2 branch alone before `main` has one.
