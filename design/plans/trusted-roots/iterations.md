# Trusted roots: iterations

The outline of [the plan](README.md), in the order it is built. None is built.

- **Iteration 1 comes first:** it settles the setting. 2 and 3 can then be built side by side; 4 and 5 follow 3.
- **Each iteration is one pull request** that changes the docs it affects and adds its release note.
- **Each "Done when" has two parts:** what the checks and tests show, and a named run on a live machine, by hand, with its evidence in the pull request. The dev platform's end-to-end run is not built, so nothing runs the live part by itself.
- **A caller that gets the bundle still reaches a public endpoint.** That is proven live once, in iteration 3, not for each caller.

| #   | Iteration                                            | Outcome                                                                                                                                                                                 | Holds                                                                                                                                                                                                                                                                                    | Done when                                                                                                                                                                                                                                  |
| --- | ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1   | Nodes and the API server trust the roots             | A new cluster whose project names a root discovers its sign-in issuer behind that root, with no other setting                                                                           | `trust.roots` with its schema and check; the topology module's reading of the files; the Talos module's trusted roots document; the fixture project naming a throwaway root; the adopter's pages for the setting; the step a running cluster needs; the release note                     | Checks: the module's tests show the document for a project with roots and none without, and the Talos validation accepts it. Live: a Talos cluster started with a root reaches an issuer behind it, and one started without does not       |
| 2   | Hosts trust the roots                                | A host's Alloy sends to an ingest route whose certificate comes from a private root                                                                                                     | The inventory's new group var; the `trust_roots` role and its place in the host playbook; its line on the hosts' pages                                                                                                                                                                   | Checks: the role's tests show a named root in the store and a dropped one gone, and a run with no roots changes nothing. Live: the host VM run, whose HTTPS stand-ins already use a throwaway certificate, shows a host trusting that root |
| 3   | Pods get a bundle, and state reaches a private store | A cluster's logs, metrics, traces and backups reach object storage behind a private root                                                                                                | The `trust-roots` component, all of it in the controllers layer; the roots written by `cluster sync`; trust-manager and the bundle; the patches of Loki, Mimir, Tempo, the Postgres backups and the OpenBao snapshot job; one fixture cluster taking the component; the component's page | Checks: the fixture cluster renders with each caller reading the bundle. Live: on the dev platform each of those callers writes to a store behind the root, and one still reaches a public endpoint                                        |
| 4   | Sign-in and routes behind a private root             | A person signs in to Grafana and Radar through an identity provider behind the root; a remote cluster's Alloy sends to the observability cluster; a new cluster's OpenBao takes sign-in | The patches of Grafana, Radar, OpenBao's first-time sign-in settings and Alloy on a cluster                                                                                                                                                                                              | Checks: the fixture renders each patch. Live: each sign-in works against the dev platform's identity provider, and a remote cluster's logs arrive                                                                                          |
| 5   | Flux and the registry behind a private root          | A cluster takes the platform's artifact and its images from parties behind the root                                                                                                     | The CA for Flux's artifact sources; zot's sync                                                                                                                                                                                                                                           | Designed when it is reached: the dev platform's end-to-end run decides what it needs first                                                                                                                                                 |

## What a builder must watch

1. **Nodes and the API server:**
   - A running API server reads a new root only when its pod is replaced, and nothing replaces it today.
   - An empty list renders no document at all, not an empty one.
   - The test-only render root reads the setting through the topology module, as a cluster does.
   - A project's own Talos patch of the same document name merges into it.
   - The old schema refuses the new key, so the release note says to take the release before setting it.
2. **Hosts:**
   - Alloy reads the store when it starts, so it restarts when the store changed.
   - The role owns one file in the store, so a project that names no root leaves none.
3. **Pods:**
   - Twelve callers replace their roots when given a CA, so the bundle always holds the public roots too.
   - Callers in the controllers layer need the bundle, and the configs layer starts only once controllers is ready: the bundle cannot sit in configs.
   - A strategic-merge patch replaces whole lists, such as Alloy's extra mounts.
   - A cluster that took the component early must get the patches a later iteration adds.
   - Mimir's and Tempo's CA settings are not confirmed at the pinned versions.
4. **Sign-in and routes:**
   - Which Grafana setting verifies the issuer's certificate is not confirmed.
   - OpenBao's sign-in settings are written once, when the cluster is new.
5. **Flux and the registry:**
   - `cluster bootstrap` adds keys to the `flux-system` Secret and never replaces it.
   - A CA in that Secret serves the Git source only; an artifact source takes its own reference.
