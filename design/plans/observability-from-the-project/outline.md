# Outline

Status: approved 2026-12-29

**Problem:** nothing in a project says where its telemetry goes. A person picks each cluster's Alloy writer by hand, in a file they own, and a cluster without one crash-loops and never syncs ([#639](https://github.com/a-h-i/autark8s/issues/639)). A host refuses to be set up until someone makes up a password for an ingest the project may not have ([#1040](https://github.com/a-h-i/autark8s/issues/1040)).

**Outcome:** the project states its ingest once, or states none, and each cluster states the signals it sends. One command states, changes or drops the ingest. `autark8s cluster sync` derives each cluster's Alloy from that, and a host's Alloy follows the same fact. A project without an ingest sends nothing and runs no Alloy (a host has it installed, with its service off), and a cluster made by `cluster add` needs no Alloy edit to sync. A cluster or a host of the project signs in to the project's own ingest with a token it renews itself, so no password is kept for it, at the writer or at the ingest (maintainer, 2026-12-29). The project states how long each signal is kept, for its clusters and for its hosts, and a cluster may state its own; and the stated ingest brings the LGTM stack to its cluster, as it brings Alloy. v0.3 may wait for both (maintainer, 2026-12-29).

**Must hold:** no breaking change in what lands in v0.2, which is the clusters' part; the hosts' part lands in v0.3 and may break, with a release note (maintainer, 2026-12-27). A project on v0.2 moves over with `autark8s update`, and its clusters apply the same manifests afterwards. A project that takes the release and has not yet moved is stopped by the commands and pointed to the update, and nothing of it changes before.

**How we will know:** a project made by `init` and `cluster add`, bootstrapped with a worker and no other edit, has every Flux layer Ready; the worker is [#418](https://github.com/a-h-i/autark8s/issues/418). The reference project and the fixtures build the same manifests before and after the update. No adopter reports #639 or #416 again.

**Out of scope:** moving the other derived files that predate [the `generated/` rule](../../the-project-model.md#what-follows-from-the-model); removing Alloy's package from a host; rotating the password of an ingest outside the project, which stays a password kept by hand; a private CA and client certificates for writers; an ingest in more than one cluster.
