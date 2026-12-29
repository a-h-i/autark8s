# The CI runners and BuildKit in a user namespace: plan

**Goal:** the runners' pods and BuildKit run in a user namespace, by default from v0.3, and the release note tells an adopter how to update without losing CI.

**Tracked by:** [#1915](https://github.com/a-h-i/autark8s/issues/1915), which holds the outcome and what must keep holding. One iteration, one pull request.

It is built: [design/ci.md](../../ci.md#a-user-namespace) says how it works and why. What is left here is [the scenarios](iterations/1-user-namespaces-scenarios.md) it is reviewed against. The live proofs are comments on the issue.
