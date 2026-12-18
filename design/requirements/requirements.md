# Requirements

What a cluster needs from the hosts and software that run it, in words that operators, reviewers and checks share. A cluster states its requirements in its topology file, under `requirements`, and a check holds the layers below it to them.

## 1. The words

- **Requirement:** a named property that something needs from whatever runs it.
- **Dimension:** the category a requirement belongs to, such as `data`. Dimensions are independent: a cluster picks a class in each.
- **Class:** the value a cluster picks in a dimension, such as `customer` for `data`.

A class is defined by what it demands of each layer below the cluster. Each demand names the check that enforces it, or says that a reviewer does.

## 2. The rules

| Rule                                            | Enforced by                                                                              |
| ----------------------------------------------- | ---------------------------------------------------------------------------------------- |
| Every cluster states a class in every dimension | The `topology-schema` check: `requirements` and each dimension in it are required fields |
| A class is one of those its dimension defines   | The same check                                                                           |
| What a class demands of the hosts holds         | A check per dimension, `requirement-<dimension>`                                         |

## 3. The dimensions

| Dimension         | Says                         | Classes                | Enforced by                  |
| ----------------- | ---------------------------- | ---------------------- | ---------------------------- |
| [`data`](data.md) | Whose data the cluster holds | `customer`, `internal` | The `requirement-data` check |

- **`data` is the only one.** How much data may be lost and how long a recovery may take, how much downtime is acceptable, how long data is kept and where it may be stored are real requirements with no dimension here. Nothing in the repo states or checks them: they are yours to decide per cluster and per app.
- **A local volume meets no requirement about recovery or retention.** A workload that has one brings its own way, such as backups to object storage ([topolvm.md](../storage/topolvm.md#1-why-local-volumes-and-what-they-cost)).

## 4. Why state them at all

- **A requirement written in the topology can be checked.** "This cluster holds customers' data" in someone's head protects nothing. In the cluster's file, it fails the check the day someone adds a host with an unencrypted drive.
- **The words stay the same across layers.** The cluster says `customer`; the check, the host files and a reviewer all mean the same thing by it.
- **The cost:** every cluster must pick a class, even when the answer is obvious, and a class too strict for a cluster costs it hosts it could otherwise use.

## 5. Adding a dimension

- **One file per dimension** in this folder: a short definition of each class, and one table per class with the layer, what it must do, and what enforces it.
- **A new dimension adds three things:** its file here, a field under `requirements` in `cli/internal/check/home/share/schemas/cluster.schema.json`, and a check of its own, `cli/internal/check/home/check.d/requirement-<dimension>.sh`. It changes no existing dimension.
- **No combined levels,** such as tiers. They hide what is required. If the same combination keeps recurring, it can get a name then.
- **A tolerance is a requirement's value,** not a separate idea: a recovery point of one hour says how much loss is acceptable.
