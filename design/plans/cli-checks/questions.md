# Questions

For the maintainer. A yes to all takes every recommendation.

1. **May two clusters both have exclusive VMs on one host?** OpenTofu gives cores out per cluster, so both get the same ones: cores 0 and 4 in [the test](findings.md#topology). A count of vCPUs does not see it, and nothing refuses it today.
   - **Recommended: refuse it,** in iteration 1. An exclusive core is then really exclusive. The cost: a project that does this today has to set one cluster's VMs to `shared` before it can sync.
   - **The alternative:** give cores out across clusters in the module. It allows more, but a change in one cluster can then move the cores of another's running VMs. Worth it once somebody needs it.
2. **Is a `libvirt_uri` that two hosts have refused?** `check` passes it today, and the plan then sends both hosts' VMs to one server.
   - **Recommended: yes.** No page, example or fixture project shares one. It happens when a host file is copied and only `address` is changed.
3. **Is there a third result, `NOT RUN`, that makes the command fail?**
   - **Recommended: yes.** Today some checks say `PASS` without having looked. The cost: a run with `--only` that passes today can fail, where the chosen check was missing its input.
4. **Are the numbers right?** 10 s and 3 attempts for GitHub, 1 minute for the signature, 2 minutes for the release, 60 s of silence for schemas, modules and providers.
   - **Recommended: yes.** Each rests on [a measurement](findings.md#downloads), but for the minute for the signature, which is a guess. They are constants, with no setting.
5. **Are concurrency groups left out?**
   - **Recommended: yes.** No two of the 25 checks were found that can't run together. The first such pair would bring them back.
6. **Is the rest of the runner as proposed?** A line as each check ends, findings in name order, inputs only when needed, and a line that names what still runs after 10 s without one.
   - **Recommended: yes.**
