# Address rules in the CLI: plan

A plan, not a description of the repo: it holds what is not built yet.

**Goal:** a wrong subnet, gateway or address is refused where it is typed and by `autark8s check`, not first by OpenTofu.

**Tracked by:** [#2128](https://github.com/a-h-i/autark8s/issues/2128). One iteration, one pull request.

| File                                                                    | Holds                                                |
| ----------------------------------------------------------------------- | ---------------------------------------------------- |
| [outline.md](outline.md)                                                | What is wanted and why, and what is left out         |
| [decisions.md](decisions.md)                                            | Who owns the rules, where they are applied, the mask |
| [1-address-rules-scenarios.md](iterations/1-address-rules-scenarios.md) | The scenarios, the messages, the proofs              |
