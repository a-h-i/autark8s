# Security guarantees

What autark8s promises its adopters about security, and the test that proves each. A guarantee belongs in a test that `gate` runs, so this page only says where: the security board checks on every run of its `merged` scope that each test is still there and still asserts it (`.agents/skills/security-board/SKILL.md`, "The guards, on every `merged` run").

| Guarantee                                                                | Proved by                                                                                                                    |
| ------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------- |
| On Linux, the runtime folder is the owner's alone and on tmpfs           | `TestEveryLevelOfTheFolderIsTheOwnersAlone` and `TestOnLinuxTheFolderIsTheOwnersAloneAndOnTmpfs` (`cli/internal/runtimedir`) |
| Two projects with a cluster of the same name never share its folder      | `TestTwoProjectsNeverShareAClustersFolder` (`cli/internal/runtimedir`)                                                       |
| On macOS, a failed erase still ejects the disk it allocated              | `TestOnMacOSAFailedEraseEjectsTheDisk` (`cli/internal/runtimedir`)                                                           |
| A DNS driver gets its credentials on stdin, never as arguments           | `TestSyncPassesTheCredentialsOnStdinOnly` (`cli/internal/dns`)                                                               |
| Syncing an infrastructure zone twice changes nothing the second time     | `TestSyncMakesTheInfraZoneItsRecordsAndItsDelegationThenChangesNothing` (`cli/internal/dns`)                                 |
| No ADI driver mounts another provider's socket folder                    | `TestNoDriverMountsAnotherProvidersSocketFolder` (`cli/internal/entail`)                                                     |
| A DNS provider without its writer file gets no external-dns folder       | `TestADNSProviderWithoutItsWriterFileIsLeftOut` (`cli/internal/entail`)                                                      |
| An API server never takes a sign-in token as a `system:` user or group   | `system_names_refused` (`tofu/modules/talos-config/tests/configs.tftest.hcl`)                                                |
| What a VM wrote to its disk can't be read once the disk is deleted       | `without ssh, what was written to a deleted volume can't be read` (`mise-tasks/tests/manage-clusters/overwrite-volume`)      |
| The ADI bridge runs as non-root, with a read-only root and no escalation | No test yet: declared in `kubernetes/controllers/adi-bridge/deployment.yaml`                                                 |
| A published ADI image is signed and carries provenance for its digest    | No test yet: `.github/workflows/adi-release.yaml` signs and attests; nothing verifies a published digest                     |

- **A row is added with the change that makes the promise,** and names a test, not a line number.
- **"No test yet" is a gap,** and the board files it once.
