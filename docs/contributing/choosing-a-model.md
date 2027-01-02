# Choosing a model

How to choose a model and provider for an agent working on autark8s, for anyone starting sessions or workers.

Provider quotas are a shared project resource; rotate providers within the task's tier so one does not run dry while others sit idle. This table is a starting point from judgement and vendors' descriptions, not yet measured on autark8s work.

| Tier     | Work                                                                              | `claude`                                       | `codex`                                      | `antigravity`      | `copilot`             | `dsh`          |
| -------- | --------------------------------------------------------------------------------- | ---------------------------------------------- | -------------------------------------------- | ------------------ | --------------------- | -------------- |
| Complex  | Open design, data loss, secrets, locks, final review, a bug that survived one fix | Opus (Fable only when the maintainer names it) | Astra                                        | Neon, then Carbon  | Other vendors' models | —              |
| Everyday | Building from an agreed plan, tests, mapping code, normal review                  | Sonnet                                         | Sol (Terra for screenshots and computer use) | Neon or Helium     | MAI Code              | DeepSeek Pro   |
| Small    | Searches, log reading, mechanical edits                                           | Haiku                                          | Luna                                         | Hydrogen or Helium | MAI Code Flash        | DeepSeek Flash |

- **A Complex risk wins over the task's kind:** building from a plan that can lose data is Complex.
- **Native models first** is our choice; Copilot (`copilot`) is the exception because its quota also covers Claude, Codex and Antigravity (Gemini) models alongside MAI Code.
- **DeepSeek stays out of Complex** until it has shown itself on autark8s work.

## Picking a provider

- **The work picks the tier, never the quota.** Tasks are not bound to a provider, and if no Complex model has room, risky work waits.
- **For a review, filter out the builder's family first** across every provider — Claude Opus on Copilot is still Claude, and `auto` is not a choice — then compare quotas.
- **Compare `rateLimits` from `orca account list --json`** (keep raw output local): for each provider take the fullest window that applies to the model you would use, and pick the provider with the most room. When providers are close, skip the one used last; treat a missing reading as unknown and take one with a reading unless none has room.
- **Spend DeepSeek sparingly:** `dsh` can draw on a prepaid balance (`rateLimits.deepseek`), so a run can cost money; use it occasionally, not in equal turns.
- **At a usage limit,** the worker commits and pushes what it has. Start the replacement on another provider in the same tier with `--task` and `--retry-of`, giving it the branch, what is left to do and the last check.
- **The merge bar stays the same for every family** ([merging.md](merging.md)), and the pull request records which family and effort built and reviewed it ([CONTRIBUTING.md](../../CONTRIBUTING.md#commits-and-pull-requests)) so this table can be corrected from results.

## Model IDs and effort

This page names families, never versions. Look up current IDs and `efforts` (`chatEfforts` in Chat) before launching:

```sh
orca agent models --agent <name> --json
```

- **Pick an ID from that catalog** (`claude` also lists bare family names: `opus`, `sonnet`, `haiku`, `fable`).
- **`--effort` requires `--model`** in `orca orchestration worker-start` and `orca agent launch`. Experiment from `low` to `xhigh` or the nearest listed level — the same word does not mean the same across families — and retry without `--effort` if a launch rejects it.
- **`dsh` takes `--model` (`provider/model` or bare model ID) and optional `--effort` in Chat mode:** bot-started workers use Chat when supported; otherwise follow the agent's Chat preference (or `--surface chat` on `orca agent launch`).
