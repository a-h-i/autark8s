# Writing and placing documentation

Where a documentation page goes, which pages the website shows, and how they are named. How to write a runbook, a procedure or a troubleshooting page: [runbook-writing-guide.md](runbook-writing-guide.md). How `web-docs/nav.yaml` works: [web-docs/README.md](../../web-docs/README.md).

## 1. Two audiences

- **People who use autark8s** read the website. Its pages are under `docs/` and `design/`, and `web-docs/nav.yaml` lists them.
- **People who work on autark8s itself** read the repo. Their pages are under `docs/contributing/`, listed in [CONTRIBUTING.md](../../CONTRIBUTING.md), and the website leaves the folder out.

A page for both audiences is written for the people who use autark8s.

## 2. The website's sections

Each section answers one kind of question. Put a page where its reader's question is.

| Section         | Folder                                                   | A page is                                                                                                                                                     | Example                |
| --------------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------- |
| Get started     | `docs/index.md`, `docs/quickstart.md`, `docs/tutorials/` | The platform overview, the one path from an empty folder to a first cluster, and the tutorials that go on from there                                          | Quickstart             |
| Project         | `docs/project/`                                          | One part of a project repository and how an adopter configures and manages it                                                                                 | `topology/`            |
| Capabilities    | `docs/capabilities/`                                     | One thing a cluster can do, switched on with one or more components through `autark8s cluster component add`, with what it needs from you and how to check it | CI runners             |
| Runbooks        | `docs/runbooks/`                                         | A goal, and the path to it, written from a real run                                                                                                           | Create a cluster       |
| Procedures      | `docs/procedures/`                                       | One step that several runbooks share                                                                                                                          | Install a host         |
| Troubleshooting | `docs/troubleshooting/`                                  | One symptom, and how to find its cause                                                                                                                        | The API is unreachable |
| Concepts        | `docs/concepts/`                                         | A term the other pages use, from outside autark8s or one of its own basic words, explained briefly, with how to tell which applies to your servers            | Consoles               |
| CLI             | `docs/cli/`                                              | A command, the tools that come with it, or a tool's settings; `autark8s` is generated from its help                                                           | `autark8s`             |
| Playbooks       | `docs/reference/playbooks/`                              | One host playbook, generated from it and its roles by `scripts/playbook-docs`: what it does and where it can stop                                             | `install`              |
| Architecture    | `design/`                                                | How a part works and why                                                                                                                                      | Secrets                |

**The quickstart and the tutorials are scenarios to try, not documentation.** The quickstart takes a newcomer from an empty folder to a running cluster on one server, by the shortest path that works. Each tutorial starts where the page before it ended, and adds one thing the reader can see. For all of them:

- A page explains a term only when a step needs it and as far as the step needs it, and never says anything untrue to be short.
- A step holds its own commands. It never sends the reader to another page to finish it.
- A new file is shown whole, and explained where the reader needs it.
- Further reading waits for "Where to go next" at the end, so that nothing leads off the path. Options, alternatives and the reasons for a design live on the pages they belong to.

Three tests settle most pages:

- **A capability or a runbook?** A capability switches on something a cluster can do. A runbook reaches a goal that changes hosts or clusters, such as one more host or a cluster recreated.
- **A runbook or a procedure?** A procedure is one step that more than one runbook takes. A runbook is the whole path to a goal.
- **A concept or architecture?** Architecture is how a part of autark8s works. A concept is a term its pages assume the reader knows: something outside autark8s, such as a console, or one of its basic words, such as a host.

## 3. What the website leaves out

`exclude` in `web-docs/nav.yaml` lists these:

- `docs/contributing/`: pages for people who work on autark8s itself.
- A runbook with no steps recorded, or a runbook or procedure whose steps have not been run: it stays out until its steps are written and run, and no page on the website links to it. A page whose steps have not been run says so at its top.
- `design/research/`: notes on tools and providers, with their sources.
- `design/assets/`: images and diagrams the pages use.
- `design/plans/`: plans for what is not built yet.
- `docs/releases/**`: the releases' update guides, notes and announcements, read on GitHub (see [web-docs/README.md](../../web-docs/README.md#where-pages-come-from)).

A page writes `@AUTARK8S_TAG@` where a release's tag goes, never a fixed one. The website builds only from published full release tags, never from `main`, and puts each release's tag in its place. The CLI's reference has it from `cli/gendocs`, which builds the command with the marker as its version.

Pages on `main` describe current behaviour only, because the website keeps one set of docs per minor line, built from that line's newest published full release ([The website's docs](release-flow.md#the-websites-docs)):

- **No version-history qualifiers** such as "from vX.Y.Z on" (version history belongs in `docs/releases/`), unless what the page describes depends on the release the reader is on or moves to, as in [update-a-project.md](../runbooks/update-a-project.md).
- **Update actions go in short side notes:** put what an adopter must do when updating from an older release in a short side note, outside the main current-behaviour bullets.

## 4. Names

- **A file name** is lowercase words joined by `-`, and says what the page is about: `dns-and-certificates.md`, `add-a-host-to-a-cluster.md`.
- **A page's label** follows [web-docs/README.md](../../web-docs/README.md#keys). A CLI page sets `label:` in `nav.yaml` only when its heading isn't the name the sidebar should show.
- **A page that moves or goes away** keeps its old URL with `was:` in `nav.yaml`, unless the next release is a new minor. For a removed page, add its old URL to `was:` on the page that replaces it.
- **`mise run check:web-docs` enforces this** against the newest published patch of the minor line that the highest `docs/releases/vX.Y.Z.md` belongs to (release candidates do not count, since the website does not publish them): every URL that patch published — live pages and existing `was:` entries alike — must still be a live page or a `was:`.
- **Across minor versions, `was:` is not required:** older minor lines remain published, and `autark8s.org` redirects missing `/docs/latest/<path>` URLs to the newest older version that has that page. `check:web-docs` skips the URL check when the next release is a new minor, detected from a `Breaking` note in `docs/releases/unreleased/` or an untagged `vX.Y.0` release-notes file. After a minor is released and until the first `Breaking` note lands on `main`, a page moved on `main` still needs `was:`, because until then the next release could still be a patch.

## 5. Code blocks

Every fenced code block in `docs/` and `design/` (including folders excluded from the website) must name a language (`AGENTS.md`, "Code blocks"), enforced by `mise run check:docs-fences`.

## 6. Order

- A section lists its pages in the order a reader takes them: the common case first, then the rest.
- A section or group with a folder has a `glob` over it, after the pages it lists by name, so a new page is on the website even before it is placed in the list.
- A section with an index page (`README.md`) lists every page in a table, with one line on what each is for. A page added to the section gets its row in the same change.

## 7. A capability page

A capability is shipped with autark8s, for adopters to switch on with little effort. Its page opens for a reader deciding whether to use it, then shows how:

1. **What it gives you,** in the reader's terms, not the parts' names: enough to decide whether to read on.
2. **Built from:** each project it uses, its name linking to the project's website, and its part here.
3. **Use it when** and **Skip it when:** the cases for it, and the honest cases against it.
4. **You need:** what the reader must bring that autark8s cannot, such as an account, a credential, a DNS zone or room on a node, each with the step that uses it.
5. **How it works:** how the parts fit together in a cluster, for the reader who has decided to use it.
6. **The steps,** numbered: add the components with `autark8s cluster component add`, set the settings, write the credentials, then push and check.

## 8. Alternatives to one step

When a step has two or more ways to do it and a reader needs only one, write them as a tab group, the default first. Don't use tabs for steps that follow one another, or for content every reader needs.

````md
<!-- tabs -->

**mise** (default)

```sh
mise use -g github:a-h-i/autark8s
```

**Release archive**

Get the archive from the releases.
<!-- /tabs -->
````

- A tab's label is a bold paragraph; the tab holds everything up to the next label.
- A tab holds any Markdown.
- GitHub shows the markers as nothing and the tabs as labelled sections, in order.

## 9. Diagrams

A diagram goes where a reader would otherwise build the picture in their head: what talks to what, what state a thing is in before and after a step, or which answer leads to which page.

- **A diagram replaces words.** The sentences nobody needs any more leave the page in the same change. What a reader who can't see it needs stays, and on a page under Architecture every distinct fact does ([section 11](#11-a-page-under-architecture-is-a-reference)). A diagram that makes nothing clearer than the text is left out.
- **A second one answers another question.** It stops helping when the reader has to compare the two to understand either, or no longer knows which one to follow: then one picture, a table or a page of its own serves better.
- **It shows one thing,** with the page's own terms as its labels. A picture that needs a legend is two pictures, or a table.
- **The page works without it.** A command, a value and a stop condition are in the text, never only in the diagram.
- **Where one helps:**
  - a concept page: the thing the term names;
  - a runbook: the state before, during and after, once;
  - a troubleshooting page: its questions in order;
  - an architecture page: the parts and what connects them.
- **Where it doesn't:** the steps of a runbook drawn as boxes. The numbered list is already that.
- **Format:** Mermaid in a fenced `mermaid` block where it can draw the picture, as the playbook pages do. Otherwise an SVG in `design/assets/`, with alt text that says what it shows, that reads on a light and on a dark background.

## 10. A page is light to read

A reader comes with one question, often in the middle of a task. A page that holds everything we know about its subject hides the answer. [The runbook guide](runbook-writing-guide.md#a-runbook-is-light-to-read) has what it means for steps. For a page under Architecture, [section 11](#11-a-page-under-architecture-is-a-reference) wins over this one.

The measure is the reader, never a count of links, sentences or items: what they need at this point, what they have to hold in their head, and whether they can find their place again. Some use a screen reader, or read in a second language.

- **A sentence earns its place** by changing what the reader does, decides or understands about the page's one subject. The rest leaves the page.
- **One point per bullet.** A bullet with a condition, an explanation and an exception is split, so that the reader can tell which part is theirs.
- **The common case comes first.** A rare one comes after it or has a page of its own, so that most readers need not read through it.
- **A link in the text is for what the reader needs at that point:** each one is a decision whether to leave. None goes back to the page they came from, except from a [stop](runbook-writing-guide.md#a-stop-says-how-to-stop-safely).
- **Next steps and related concepts go in a `Where to go next` list** at the end of the page: the pages this reader is likely to want next, not every related one. A page that has none leaves it out.
- **A page that outgrows its subject is cut or divided.** Commands, stop conditions and warnings about lost data stay.
- **A review says what the reader would miss or get wrong, and where.** "The warning in step 3 comes after the command it guards" can be judged and fixed. A number, or "too long" alone, can't: name what the reader doesn't need.

**How deep a page goes depends on what its reader came for:**

- **To do something** (get started, capabilities, runbooks, procedures, troubleshooting): only what the task needs.
- **To understand a term** (concepts): a brief explanation, and how to tell which case applies to them. How autark8s uses it, and why, is in `design/`.
- **To look something up** (project, CLI, playbooks): every field, flag and default, in tables.
- **To dig into how and why** (`design/`, and `design/research/` too, though it is not under Architecture): what section 11 says, at the length it needs.

Whoever hands a page to the maintainer has read it once as its reader would, and has fixed what stood in that reader's way.

## 11. A page under Architecture is a reference

These are the pages `web-docs/nav.yaml` lists under Architecture, all in `design/`. Maintainers look things up there. Adopters learn from them how things are done and why, safety above all.

- **Such a page is never made light by dropping a reason, a limit, a guarantee, a rejected alternative or a source.** Without the reason, a maintainer undoes a choice that still holds. Without the limit, an adopter relies on what was never promised.
- **It is made readable by its order,** so that one part can be read and understood alone: a summary before the detail, one subject per section under a heading that names it, and a table or a picture where it helps.
- **A page that is too much at once is divided, not shortened:** into sections, or into pages that link to each other. What it says twice may be said once, but every distinct fact stays in the text, also where a diagram shows it.
