# Iteration 1: nodes and the API server trust the roots

Status: approved 2026-12-18

The lines this serves: [design.md](../design.md), "1. Nodes and the API server trust the roots", and [outline.md](../outline.md). Size: ordinary. One pull request.

## Read first

- [docs/project/topology.md](../../../../docs/project/topology.md), the `autark8s.yaml` section, and [docs/project/talos.md](../../../../docs/project/talos.md).
- [design/settings-and-configuration.md](../../../settings-and-configuration.md).
- The READMEs of `tofu/modules/topology`, `tofu/modules/cluster` and `tofu/modules/talos-config`.
- The dev platform's [findings.md](../../dev-platform/findings.md), "A node's trusted roots reach the API server on Talos, tried".

## Files

| File                                                          | Responsible for                                                                                                                                                  |
| ------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cli/internal/check/home/share/schemas/project.schema.json`   | the key `trust.roots`: a list of at least one project-relative path, no absolute path, no `..`                                                                   |
| a new check beside `oidc-schema.sh`, named `trust-roots`      | each listed file exists, resolves inside the project, and holds one or more PEM blocks, every one a `CERTIFICATE` whose body is base64                           |
| `tofu/modules/topology`                                       | reading the listed files and giving their certificates as one output; a problem list like `dns_problems` for a missing file or a block that is not a certificate |
| `tofu/modules/cluster`                                        | passing that output to `talos-config`                                                                                                                            |
| `tofu/modules/talos-config`                                   | a new input, the PEM text, and one trusted roots document in the common patch when it is not empty                                                               |
| `tofu/tests/render`                                           | passing the topology's output on, as the cluster module does                                                                                                     |
| `fixture-projects/forgejo`                                    | `trust.roots` naming one throwaway certificate, committed without its key                                                                                        |
| `cli/internal/project/autark8s.yaml` and the projects' copies | the header line for the new key                                                                                                                                  |
| docs and the release note                                     | below                                                                                                                                                            |

## Steps

1. **The schema.** `trust.roots` is accepted; a typo such as `trust.root`, an empty list, an absolute path and a path with `..` are refused. Tests in `tests/scripts/check.bats` beside the other `topology-schema` cases, one per refusal.
2. **The check.** Tests in `check.bats`, one fixture tree each: a good file passes; a missing file, a symlink that leaves the project, a file with a `PRIVATE KEY` block beside the certificate, a file with no PEM block, and a block whose body is not base64 each fail, naming the file. A project with no `trust` key passes untouched.
3. **The topology module.** A new output holds the certificates of every listed file, in the order listed, with nothing but `CERTIFICATE` blocks kept. A missing file or a foreign block is a problem that fails a precondition with the file's name, as the DNS problems do. A project without the key gives an empty value. `tofu test` cases: two files, no key, a missing file, a file with a key block.
4. **The Talos document.** `talos-config` takes the text and renders one trusted roots document, named `autark8s-trust-roots`, on every node, control plane and worker. Empty text renders no document and no stray separator. `tofu test` cases: the document is present with the text unchanged byte for byte; absent when empty; the count of documents of the other cases is unchanged.
5. **The render root and the fixture.** The fixture names its root, the render root passes it through, and `talos-validate` shows `talosctl validate` accepting every rendered config. The cluster module's own fixtures get what its plan needs.
6. **The trial on a running cluster.** On a Talos cluster of the pinned version, started without a root: add the root, apply, and find the command that makes the API server read it. Record what was tried and what worked in the dev platform's `findings.md`, and whether a node's containerd took the root without a restart. This step ends in a finding, not code.
7. **The pages.** The setting in `docs/project/topology.md`; the document, and the step for a running cluster with the command from step 6, in `docs/project/talos.md`; the row in `design/settings-and-configuration.md`; the three modules' READMEs; `examples/reference` gets the header line only, and names no root. The dev platform's README drops its hand-written document for the setting.
8. **The release note,** one file: what the setting does, that a running cluster needs the step from the page, and that a project takes the release before it sets the key, since the older schema refuses it.
9. **The live run,** by hand, with its output in the pull request: a Talos cluster started with the fixture's root reaches an HTTPS issuer whose certificate that root signed; the same cluster started without it logs the certificate as unknown.

## What could bite

- **A PEM is multi-line text inside YAML built by a template.** The text goes in as a JSON string, as the module's other values do. Test: step 4's byte-for-byte case, with two certificates and a trailing newline.
- **A file with Windows line ends, or text before the first block.** Kept blocks are the blocks only; text outside them is dropped. Test in step 3.
- **A project's own patch with a trusted roots document of the same name** merges into the module's. The name is the module's own, and the page says so.
- **Every existing cluster shows a plan change** the first time a root is named, and the apply restarts nothing. The page and the release note say so.
- **The secret scan may match a certificate.** Step 5 shows `gitleaks` passing on the fixture's file.
- **The macOS job has no container runtime,** so nothing here may depend on the container half of `talos-validate`.

## Where it will be described

`docs/project/topology.md`, `docs/project/talos.md`, `design/settings-and-configuration.md`, the three module READMEs, the dev platform's `findings.md` and README. The plan's `design.md` and README lose what this iteration built, as [the conventions](../../../../CONTRIBUTING.md#from-idea-to-merged) say.

## Out of scope

Hosts, pods, the component, any Go reader of the roots, and anything that restarts an API server by itself.

## Decisions this plan makes

1. **The check is a shell check and does not parse X.509.** It checks paths, block types and base64. `design.md` says the check parses in Go; no Go code reads the roots until iteration 3, where `cluster sync` does and refuses what does not parse. This plan changes that line of `design.md`.
2. **One document for all roots,** named `autark8s-trust-roots`, not one per file.
3. **A file may hold several certificates.**
4. **`examples/reference` names no root:** it is a project on public CAs.
5. **The topology module refuses a bad file itself,** at plan time, besides the check.
