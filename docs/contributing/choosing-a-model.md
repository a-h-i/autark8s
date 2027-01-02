# Choosing a model

How to choose a model and provider for an agent working on autark8s, for anyone starting sessions or workers.

Provider quotas are a shared project resource. Pick the tier from the work, then rotate providers within that tier so one quota does not run dry while others sit idle.

## Tiers and models

This table is a starting point from judgement and vendors' descriptions, not yet measured on autark8s work.

| Tier     | Work                                                                              | `claude`                                       | `codex`                                      | `antigravity`      | `copilot`             | `dsh`          |
| -------- | --------------------------------------------------------------------------------- | ---------------------------------------------- | -------------------------------------------- | ------------------ | --------------------- | -------------- |
| Complex  | Open design, data loss, secrets, locks, final review, a bug that survived one fix | Opus (Fable only when the maintainer names it) | Astra                                        | Neon, then Carbon  | Other vendors' models | —              |
| Everyday | Building from an agreed plan, tests, mapping code, normal review                  | Sonnet                                         | Sol (Terra for screenshots and computer use) | Neon or Helium     | MAI Code              | DeepSeek Pro   |
| Small    | Searches, log reading, mechanical edits                                           | Haiku                                          | Luna                                         | Hydrogen or Helium | MAI Code Flash        | DeepSeek Flash |

- **Use each tool's own vendor models.** Copilot (`copilot`) is the exception: it carries its own quota across Claude, Codex and Antigravity (Gemini) families as well as MAI Code, so it can also fill another vendor's slot in any tier.
- **Neon ranks above Carbon** in Antigravity.
- **DeepSeek stays out of Complex** until it has shown itself on autark8s work.

## Picking a provider

1. **The work picks the tier.** Tasks are not split by provider: different families can do the same job.
2. **Quota never lowers the tier.** If no Complex model has quota left, risky work waits.
3. **Rotate by remaining quota.** Run `orca account list --json` and check `rateLimits`: pick the provider in that tier with the most quota left, and among similar ones the provider used longest ago.
4. **Spend DeepSeek sparingly.** `dsh` runs on a prepaid balance (`rateLimits.deepseek`) rather than a resetting quota, so every run costs money; use it occasionally, not in equal turns.

- **At a usage limit,** push the worker's branch first, then continue on another provider in the same tier until the limit resets.

## Reviews, proof and tracking

- **Review from another family than the builder.** Provider (whose quota) and family (whose model) are separate: Claude Opus inside Copilot spares the Claude quota, but it is still Claude and does not review a Claude build.
- **The proof stays the same whoever builds:** CI ([merging.md](merging.md)), the [live proof](live-proofs.md), and the review ([the-process.md](the-process.md#the-line-here)).
- **Record the build and review family and effort** in the pull request description ([CONTRIBUTING.md](../../CONTRIBUTING.md#commits-and-pull-requests)), so this table can be corrected from results.

## Model IDs and effort

This page names families, never versions. Check current IDs and supported effort levels before launching:

```sh
orca agent models --agent <name>
orca agent models --agent <name> --json
```

- **Only `claude` accepts bare family names** (`opus`, `sonnet`, `haiku`, `fable`). Other agents require an ID from `orca agent models`.
- **`--effort` requires `--model`** in `orca orchestration worker-start` and `orca agent launch`.
- **`dsh` model and effort work in Chat mode only:** `orca orchestration worker-start` takes a `provider/model` or bare model ID and optional `--effort` in Chat mode (pass `--surface chat` with `orca agent launch`).
- **Experiment from `low` to `xhigh`** (or the nearest level the model supports). The same word does not mean the same thing across families; if a launch refuses `--effort`, run the same command without it.

| Agent         | Listed effort levels                                                                        |
| ------------- | ------------------------------------------------------------------------------------------- |
| `claude`      | `low`, `medium`, `high`, `xhigh`, `max` (and `ultracode` in chat)                           |
| `codex`       | `low`, `medium`, `high`, `xhigh`, `max`; `ultra` on Astra/Sol/Terra; `persistent` on Astra  |
| `antigravity` | `low`, `medium`, `high`, `xhigh` (Neon, Helium, Hydrogen); `low`, `medium`, `high` (Carbon) |
| `copilot`     | None on most listed models (including MAI Code); `low` to `max` on a few                    |
| `dsh`         | `off`, `low`, `high`, `max` (no `medium` or `xhigh`)                                        |
