# DNS user journeys and command tree

Status: command tree approved 2026-12-31

What an adopter types and sees, for [#2082](https://github.com/a-h-i/autark8s/issues/2082). How it is built and in which order is in [design.md](design.md), and why in [decisions.md](decisions.md). The transcripts show what a command says and asks; their exact words are the builder's.

## Choices behind the tree

- **`--params` vs typed flags:** a single `--params` bag hides options from `--help`, shell Tab completion (`cli/autark8s/cmd/flag_completion_test.go`), and missing-flag errors. **Alternative:** every prompt has a named flag; dynamic driver settings use repeatable `--setting key=value`. **Cost:** driver settings are not top-level flags (they come from `describe` at runtime).
- **`cluster dns add` creating an unknown _provider_ inline:** tempting, but it mixes admin-only `mise.toml`/`mise.lock` edits, rollback, and _two_ credential sets on one stdin into a cluster command. **Alternative:** `cluster dns add` creates unknown _zones_ in `autark8s.yaml`, defaults `--provider` when only one exists, and refuses an unknown provider with the exact `autark8s dns provider add` command. **Cost:** one extra command when a zone sits at a brand-new provider.
- **Infra-only clusters need a path with no app zone:** a cluster serves Grafana and Radar under `<cluster>.<dns.infra.zone>` even with `dns.app_zones: []`. **Alternative:** `cluster dns list` always shows the infra zone, `cluster add` defaults `--api-hostname` and names the exact `cluster dns writer add` command, and `cluster sync` names that command when the writer file is missing. **Cost:** adopters still see `cluster dns writer` for infra-only clusters (and credential rotation).
- **Separate `dns infra set` on day one:** `dns infra set` is merged (unreleased), but forces a new project to run two commands (`dns provider add` then `dns infra set --provider`). **Alternative:** keep `dns infra set` for later edits, and add `--infra-zone`, `--infra-parent` and `--set-infra` (and a prompt on the first provider) to `dns provider add`. **Cost:** two commands can set `dns.infra`.
- **Single-zone `cluster dns add` vs variadic `<zone>...`:** one `<zone>` per call keeps `--provider`, `--parent`, `--writer`, and `--credentials` unambiguous. Adding a second zone is one short call with no credentials prompt.

## Command tree

```text
autark8s dns
  infra
    set [--zone <domain>] [--provider <name>] [--parent <zone>] [--apply]
  provider
    add <name> --driver <driver> [--setting <k=v>]... [--image <repo>]
               [--credentials <path|->] [--infra-zone <domain>] [--infra-parent <zone>]
               [--set-infra] [--apply]
    list
  zone
    add <zone> --provider <name> [--parent <zone>] [--apply]
    list
    remove <zone> [--apply]

autark8s cluster dns
  add <cluster> <zone> [--provider <name>] [--parent <zone>]
      [--writer <principal>] [--credentials <path|->] [--same-credentials] [--apply]
  remove <cluster> <zone> [--apply]
  list [cluster]
  writer
    add <cluster> [<provider>] [--writer <principal>]
        [--credentials <path|->] [--same-credentials] [--apply]
    remove <cluster> <provider> [--apply]
    list [cluster]
```

### Existing and planned commands

| Command                                     | Status                                   | Why                                                                                                                                                                                                 |
| ------------------------------------------- | ---------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `autark8s dns infra set`                    | **Built**, unreleased; `--parent` is new | Changes `dns.infra.zone`, `dns.infra.provider` or `dns.infra.parent` later; `dns provider add` handles the initial set.                                                                             |
| `autark8s dns provider add`                 | **New**                                  | A provider, with its pin, its settings and its credentials. Takes `--infra-zone`, `--infra-parent` and `--set-infra` so a new project gets DNS in one command.                                      |
| `autark8s dns provider list`                | **New**                                  | Shows providers, drivers, credential paths, and declared capabilities.                                                                                                                              |
| `autark8s dns zone {add,list,remove}`       | **New**                                  | Manages `dns.zones` in `autark8s.yaml` without hand edits.                                                                                                                                          |
| `autark8s cluster dns writer add`           | **New**                                  | A cluster's writer: its identity and its credentials, or new credentials in place of the old.                                                                                                       |
| `autark8s cluster dns writer {list,remove}` | **New**                                  | Lists writer status without decrypting secrets; removes `dns.writers.<p>`, the file, and the `kustomization.yaml` entry together (avoiding `refuseMissingWriters` in `cli/internal/entail/dns.go`). |
| `autark8s cluster dns {add,remove,list}`    | **New**                                  | Zone-first flow: adds missing zone to `autark8s.yaml`, adds to `dns.app_zones`, sets up writer if missing, and writes entailed files (`--files-only` behavior).                                     |
| `autark8s secret new`                       | **Stays**                                | Unchanged for non-DNS secrets; removed from DNS docs' main path.                                                                                                                                    |

### What `cluster add` and `cluster sync` should do and say

- **`cluster add <name>`:**
  - When `dns.infra.zone` is set, default `--api-hostname` to `k8s.<name>.<dns.infra.zone>` (prompt shows default in a terminal; script/agent may omit `--api-hostname`).
  - Stay offline and credential-free (keep atomic rollback on failure).
  - Under `next:`, when `dns.infra.provider` is set, print:
    - `give <name> DNS for its API, Grafana, and Radar: autark8s cluster dns writer add <name> <provider>`
    - `add an app zone (and set up its writer at the same time): autark8s cluster dns add <name> <zone>`
  - When `dns.infra.provider` is unset, print `configure DNS: autark8s dns provider add <provider> --driver <driver> --set-infra` (or make the printed API record manually).
- **`cluster sync <cluster>`:**
  - Replace the passive missing-writer note (`it has no kubernetes/<cluster>/controllers/dns-<p>.sops.yaml...`) with the exact command:
    `dns: no external-dns or DNS-01 solver for main: run \`autark8s cluster dns writer add ci main\``(dropping`or DNS-01 solver` when the cluster has no ACME issuer).
  - Emit an `info` line when `dns-<p>.sops.yaml` exists, the driver declares `writer-grants`, and `dns.writers.<p>` is unset:
    `info: dns.writers.main is unset; grant zones automatically with \`autark8s cluster dns writer add ci main --writer <principal>\` (leave unset if the writer already has its rights)`.
  - Missing `dns.infra.zone` at provider ([#2153](https://github.com/a-h-i/autark8s/issues/2153)) prints one clear refusal naming zone, provider, and action. When `dns.infra.parent` is stated and the driver of `dns.infra.provider` has `zones` ([#2154](https://github.com/a-h-i/autark8s/issues/2154)), sync creates and delegates it before `<cluster>.<dns.infra.zone>`.

## How prompts, flags, and stdin work

Every prompt maps to a flag. Input modes across all mutating commands:

| Mode       | Stdin                    | Flags                                                | Confirmation                        | Exit codes                                                 |
| ---------- | ------------------------ | ---------------------------------------------------- | ----------------------------------- | ---------------------------------------------------------- |
| **Human**  | TTY                      | optional; missing values prompted (secrets hidden)   | preview + `[y/N]`                   | `0` ok or declined; `1` refused/error                      |
| **Agent**  | pipe (`--credentials -`) | all non-secret flags + `--credentials -` + `--apply` | preview printed; `--apply` required | `0` ok (or dry-run without `--apply`); `1` missing/refused |
| **Script** | `/dev/null`              | all flags + `--credentials <file>` + `--apply`       | preview printed; `--apply` required | `0` ok (or dry-run without `--apply`); `1` missing/refused |

- **Several secrets on one stdin:** `--credentials -` reads **one** JSON or YAML mapping of field names (from ADI `describe`) to string values:
  ```sh
  printf '{"access_key_id":"%s","secret_access_key":"%s"}\n' "$KEY_ID" "$SECRET" |
    autark8s dns provider add main --driver route53 --credentials - --apply
  ```
- **Multi-line secret on one stdin:** encode the file's exact bytes (including trailing newline) in JSON via `jq` or `yq`, or as a YAML block scalar `|`:
  ```sh
  jq -n --rawfile key gcp-key.json '{credentials_json: $key}' |
    autark8s dns provider add gcp --driver google --setting project_id=my-proj --credentials - --apply
  ```
- **No command ever needs two credential mappings on one stdin** (because `cluster dns add` never creates a new provider).
- **Files passed to `--credentials <path>`:** parsed with the same single-mapping rule, encrypted in memory with `sops`, verified encrypted before writing, and followed by:
  `warning: delete <path> once you no longer need it; autark8s encrypted its values into <dest>`.
- **Unknown keys** in a file or on stdin are refused **without echoing the key** (in case a pasted value parsed as one), listing only the names `describe` returned.
- **Credential types** (ADI 1.2 `describe`, [#2097](https://github.com/a-h-i/autark8s/pull/2097)): if stdin/file supplies fields of one type (e.g. `role_arn`), prompts complete that type and non-TTY errors name what that type lacks; mixing two types fails. In a terminal with none given, offer a numbered choice (default: first type).
- **Exit status when refusing:** if any flag/setting/credential is missing outside a terminal, print **all** missing items in one error and exit `1` without touching files.

## Friction count: main journey

Main journey: **new project with Route 53 + first cluster `ci` (API, Grafana, Radar) + first app zone `apps.example.com` (created under `example.com`) until `cluster sync --apply` finishes.** (Excludes `cluster add ci`, which runs in all three columns; `cluster add` also stops needing `--api-hostname` under Proposed.)

| Metric                             | Today (`docs/project/dns.md`)                                                                                                                                                                                                                                                     | The earlier three commands                                                                                                         | Proposed                                                                                                                       |
| ---------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| Commands typed                     | **8** (`dns infra set`, `mise install`, 2× `secret new`, 2× `sops edit`, `sync`, `sync --apply`)                                                                                                                                                                                  | **6** (`provider add`, `infra set`, `dns-writer add`, `sync`, `sync --apply` + `mise` already inside)                              | **4** (`provider add --set-infra`, `cluster dns add`, `sync`, `sync --apply`); **3** in a terminal if confirming inside `sync` |
| Hand-edited YAML/TOML blocks       | **4 blocks / 3 files** (`dns.providers`, `dns.zones`, 8 lines in `mise.toml`, `dns.app_zones`+`dns.writers`)                                                                                                                                                                      | **3 blocks / 2 files** (`dns.zones`, `dns.app_zones`, `dns.writers`)                                                               | **0**                                                                                                                          |
| Interactive `sops edit` sessions   | **2**                                                                                                                                                                                                                                                                             | **0**                                                                                                                              | **0**                                                                                                                          |
| autark8s-specific facts to look up | **10** (alias+prefix+regex+minor pin, `dns/<name>.sops.yaml`, setting keys, cred keys, `controllers/dns-<p>.sops.yaml`, `external-dns/dns-<p>`, `parent` must also be in `dns.zones`, provider before infra, `infra.example.com` must pre-exist, `dns.writers` vs `rfc2136` omit) | **6** (command order, `dns.zones`+`parent` rule, `dns.app_zones`, `dns.writers`, writer path/reuse, `infra.example.com` pre-exist) | **2** (driver name `route53`, `infra.example.com` must pre-exist unless the project states its parent)                         |

## What autark8s can and cannot do itself

From `adi/proto/autark8s/adi/v1/adi.proto`, `adi/sdk/server.go`, and the four built-in drivers (`adi/drivers/*`):

| Operation                                                                                 | `route53` | `azure` | `google` | `rfc2136` | Used by autark8s?                                                                                                                    |
| ----------------------------------------------------------------------------------------- | --------- | ------- | -------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Read/write records (`records-list`, `records-apply`)                                      | Yes       | Yes     | Yes      | Yes       | Yes (`cluster sync`, bridge)                                                                                                         |
| Describe keys (`describe`, ADI 1.2, [#2097](https://github.com/a-h-i/autark8s/pull/2097)) | Yes       | Yes     | Yes      | Yes       | The commands below                                                                                                                   |
| Make/read/delete zones (`zones`)                                                          | Yes       | Yes     | Yes      | **No**    | `zone-get`/`zone-ensure` yes; `zone-delete` never called                                                                             |
| Grant/list/revoke writer rights (`writer-grants`)                                         | Yes       | Yes     | Yes      | **No**    | `writer-grant-list`/`writer-grant` yes; `writer-revoke` never called                                                                 |
| Create/delete writer identities (`writers`)                                               | **No**    | **No**  | **No**   | **No**    | Protocol defines `WriterEnsure` (returning `credentials`), but `adi/sdk/server.go` returns `unsupported` and no driver implements it |

**What the adopter still does outside autark8s:**

- **All providers:** create the project's admin account/credentials and each cluster's writer identity/credentials (cloud IAM user/role, Azure SP, GCP service account, or per-cluster TSIG key). `route53` refuses IAM roles in `dns.writers` and caps IAM user inline policies (~7 zones). `google` needs manual `roles/dns.reader` on the project for pre-existing zones not created by the driver. `azure` grants `DNS Zone Contributor` on the zone (which allows zone deletion by the writer).
- **`dns.infra.zone` (e.g. `infra.example.com`):** make and delegate it at the parent registrar/provider before the first sync (unless `dns.infra.parent` names a zone of `dns.zones` and the driver can make zones: then sync makes and delegates it).
- **Existing app zones (no `parent`) and all `rfc2136` zones:** create the zone on the provider/server first, and for `rfc2136` configure AXFR + TCP dynamic update + scoped `update-policy` for each cluster's TSIG key.
- **Cleanup after removal:** delete zones, delegations, external-dns records, and revoke writer grants at the provider (until/unless opt-in remote cleanup is ever added).

## Journeys

Journeys added beyond the minimum: **parent auto-add** inside Journey 3 (because `project.DNS.check()` requires `parent` to be a key in `dns.zones`) and **`--same-credentials` variant** inside Journey 2 (common lab path, carries an important warning). Left out: ACME issuers ([#1676](https://github.com/a-h-i/autark8s/issues/1676)), `dns provider remove`, driver pin bumps (`autark8s update`), and `v0.1`/`dns.tf` migration (existing `v0.2` runbook).

---

### 1. New project gets DNS (provider + domain)

**Start:** Fresh project from `autark8s init`, no `dns.providers`, placeholder or empty `dns.infra.zone`. Route 53 admin access key created in AWS; `infra.example.com` created and delegated in AWS.
**Goal:** `main` pinned/locked/installed, `dns/main.sops.yaml` written, `dns.infra` set.

**Human (terminal):**

```text
$ autark8s dns provider add main --driver route53
pinning autark8s-dns-route53 (latest 0.3) in mise.toml, locking, installing...
driver autark8s-dns-route53 0.3.0 (ADI 1.2; capabilities: zones, writer-grants, atomic-batch)
region (AWS region, us-east-1 when absent) [us-east-1]:
credential type:
  1) access key (access_key_id, secret_access_key)
  2) role (role_arn, web_identity_token_file)
choose [1]: 1
access_key_id (hidden): ********
secret_access_key (hidden): ********
set main as dns.infra.provider? [Y/n] y
dns.infra.zone: infra.example.com
parent zone to create and delegate it from (blank if infra.example.com already exists):
would update mise.toml and mise.lock (autark8s-dns-route53 0.3)
would create dns/main.sops.yaml
would add dns.providers.main in autark8s.yaml
would set dns.infra.zone to infra.example.com
would set dns.infra.provider to main
info: make sure infra.example.com exists at main and is delegated before the first cluster sync
apply these changes? [y/N] y
wrote dns/main.sops.yaml
changed autark8s.yaml
next: add a cluster (`autark8s cluster add <name>`) or an app zone (`autark8s dns zone add <zone> --provider main`)
```

**Agent (pipe + flags, no terminal):**

```sh
printf '{"access_key_id":"%s","secret_access_key":"%s"}\n' "$KEY_ID" "$SECRET" |
  autark8s dns provider add main --driver route53 \
    --infra-zone infra.example.com --set-infra \
    --credentials - --apply
```

Prints the same `would ...` preview, writes `dns/main.sops.yaml` and `autark8s.yaml`, prints `next: ...`, exits `0`. Without `--apply`: dry run, writes nothing, exits `0` (undoes `mise.toml`/`mise.lock` if this run added the pin).

**Script (file + flags, no terminal):**

```sh
autark8s dns provider add main --driver route53 \
  --setting region=eu-central-1 \
  --infra-zone infra.example.com --set-infra \
  --credentials /run/secrets/r53-admin.yaml --apply </dev/null
```

Same output plus `warning: delete /run/secrets/r53-admin.yaml once you no longer need it; autark8s encrypted its values into dns/main.sops.yaml`. Exit `0` on success, `1` if flags/credentials are missing or invalid (lists every missing item in one error).

_If `infra.example.com` does not exist yet and its parent `example.com` is at `main`:_ answer `example.com` to the parent prompt, or give `--infra-parent example.com`. The preview then has `would add dns.zones.example.com (provider: main) to autark8s.yaml` and `would set dns.infra.parent to example.com`, in place of the `info:` line, and the first `cluster sync` creates and delegates the domain's zone. Later, `autark8s dns infra set --parent example.com --apply` does the same. A driver that can't make zones is not asked for a parent, and the flag is refused.

---

### 2. First cluster comes up (API, Grafana, Radar — no app zones)

**Start:** Journey 1 done. No clusters yet. Writer IAM user `arn:aws:iam::123456789012:user/autark8s-ci` and its access key created in AWS.
**Goal:** `ci` exists, has its writer file and `dns.writers.main`, `ci.infra.example.com` is created and delegated with `k8s.ci.infra.example.com`, and `external-dns-main` is rendered.

**Human (terminal):**

```text
$ autark8s cluster add ci --host xeon-w2145
api_hostname [k8s.ci.infra.example.com]:
...
next:
  give ci DNS for its API, Grafana, and Radar: autark8s cluster dns writer add ci main
  add an app zone (and set up its writer at the same time): autark8s cluster dns add ci <zone>

$ autark8s cluster dns writer add ci main
driver autark8s-dns-route53 0.3.0 (capabilities: zones, writer-grants, atomic-batch)
writer identity for dns.writers.main (optional; leave blank for a pre-granted writer or Route 53 role): arn:aws:iam::123456789012:user/autark8s-ci
credential type:
  1) access key (access_key_id, secret_access_key)
  2) role (role_arn, web_identity_token_file)
choose [1]: 1
access_key_id (hidden): ********
secret_access_key (hidden): ********
would create kubernetes/ci/controllers/dns-main.sops.yaml
would set dns.writers.main in topology/clusters/ci.yaml
would create kubernetes/ci/controllers/generated/external-dns-main/kustomization.yaml
would create kubernetes/ci/controllers/generated/bridge.yaml
write these changes to ci? [y/N] y
wrote kubernetes/ci/controllers/dns-main.sops.yaml
changed topology/clusters/ci.yaml
next: run `autark8s cluster sync ci` to create ci.infra.example.com, k8s.ci.infra.example.com, and grant dns.writers.main

$ autark8s cluster sync ci
dns:
  ci.infra.example.com:
    make the zone ci.infra.example.com at main
    create A k8s.ci.infra.example.com -> 198.51.100.13
    delegate ci.infra.example.com from infra.example.com at main, to the name servers it is made with
    grant arn:aws:iam::123456789012:user/autark8s-ci the right to write ci.infra.example.com
...
apply these changes? [y/N] y
commit and push these files: Flux applies them
```

_Lab / single-account variant:_ `autark8s cluster dns writer add ci main --same-credentials` skips the credential prompt, decrypts `dns/main.sops.yaml` (needs admin age key), and prints:
`warning: --same-credentials copies values only; any file-path credential (such as web_identity_token_file or an external_account JSON file) is not copied into the cluster`.

**Agent (pipe + flags, no terminal):**

```sh
autark8s cluster add ci --host xeon-w2145 </dev/null
printf '{"access_key_id":"%s","secret_access_key":"%s"}\n' "$CI_KEY_ID" "$CI_SECRET" |
  autark8s cluster dns writer add ci main \
    --writer arn:aws:iam::123456789012:user/autark8s-ci \
    --credentials - --apply
autark8s cluster sync ci --apply </dev/null
```

Exit `0` when all three succeed.

**Script (file + flags, no terminal):**

```sh
autark8s cluster dns writer add ci main \
  --writer arn:aws:iam::123456789012:user/autark8s-ci \
  --credentials /run/secrets/r53-ci.yaml --apply </dev/null
autark8s cluster sync ci --apply </dev/null
```

Prints `warning: delete /run/secrets/r53-ci.yaml...`, exits `0`. With a writer file in place, `--writer` alone changes the identity and asks for no credentials. Omit `--writer` for a pre-granted writer or Route 53 role (no error; sync prints the quiet `info:` line).

---

### 3. Cluster gets an app zone the project does not know yet

**Start:** Journey 1 done; cluster `ci` exists, **with or without** `dns-main.sops.yaml`. Neither `example.com` nor `apps.example.com` is in `autark8s.yaml`.
**Goal:** `example.com` and `apps.example.com` in `autark8s.yaml`, `apps.example.com` in `ci`'s `dns.app_zones`, writer created if missing, entailed files written, `cluster sync --apply` creates and delegates `apps.example.com`.

**Human (terminal, `ci` has no writer yet):**

```text
$ autark8s cluster dns add ci apps.example.com
apps.example.com is not in autark8s.yaml; add it? [Y/n] y
provider [main] (only provider):
parent zone to create and delegate it from (blank if apps.example.com already exists): example.com
info: example.com is not in autark8s.yaml; it will be added at main (assumed to exist there)
ci has no writer for main; set up kubernetes/ci/controllers/dns-main.sops.yaml now
writer identity for dns.writers.main (optional): arn:aws:iam::123456789012:user/autark8s-ci
credential type:
  1) access key (access_key_id, secret_access_key)
  2) role (role_arn, web_identity_token_file)
choose [1]: 1
access_key_id (hidden): ********
secret_access_key (hidden): ********
would add dns.zones.example.com (provider: main) to autark8s.yaml
would add dns.zones.apps.example.com (provider: main, parent: example.com) to autark8s.yaml
would add apps.example.com to dns.app_zones in topology/clusters/ci.yaml
would set dns.writers.main in topology/clusters/ci.yaml
would create kubernetes/ci/controllers/dns-main.sops.yaml
would create kubernetes/ci/controllers/generated/external-dns-main/kustomization.yaml
would create kubernetes/ci/controllers/generated/bridge.yaml
apply these changes? [y/N] y
changed autark8s.yaml
changed topology/clusters/ci.yaml
wrote kubernetes/ci/controllers/dns-main.sops.yaml
next: run `autark8s cluster sync ci` to create apps.example.com, delegate it, and grant dns.writers.main
```

_If `ci` already has `dns-main.sops.yaml` (e.g. from Journey 2):_ skips writer prompts completely and prints `info: reusing writer kubernetes/ci/controllers/dns-main.sops.yaml`.

**Agent (pipe + flags, no terminal):**

```sh
printf '{"access_key_id":"%s","secret_access_key":"%s"}\n' "$CI_KEY_ID" "$CI_SECRET" |
  autark8s cluster dns add ci apps.example.com \
    --provider main --parent example.com \
    --writer arn:aws:iam::123456789012:user/autark8s-ci \
    --credentials - --apply
autark8s cluster sync ci --apply </dev/null
```

**Script (file + flags, no terminal):**

```sh
autark8s cluster dns add ci apps.example.com \
  --provider main --parent example.com \
  --writer arn:aws:iam::123456789012:user/autark8s-ci \
  --credentials /run/secrets/r53-ci.yaml --apply </dev/null
autark8s cluster sync ci --apply </dev/null
```

_Note:_ if `example.com` is in `autark8s.yaml` at a _different_ provider than `--provider`, `cluster dns add` still works (`parent` uses its own provider). If `example.com` is _missing_ and no `--parent` is passed, `apps.example.com` is added alone (assumed to exist already at `main`). If the project has **no** provider named `main`, the command refuses:
`dns provider "main" does not exist: run \`autark8s dns provider add main --driver <driver>\` first`.

---

### 4. Second zone at the same provider (no credentials asked again)

**Start:** Journey 3 done (`ci` already has `dns-main.sops.yaml` and `dns.writers.main`).
**Goal:** `ci` also writes `staging.example.com` at `main`.

**Human (terminal):**

```text
$ autark8s cluster dns add ci staging.example.com --parent example.com
info: reusing provider main (only provider)
info: reusing writer kubernetes/ci/controllers/dns-main.sops.yaml
info: dns.writers.main already set (arn:aws:iam::123456789012:user/autark8s-ci); sync will grant staging.example.com
would add dns.zones.staging.example.com (provider: main, parent: example.com) to autark8s.yaml
would add staging.example.com to dns.app_zones in topology/clusters/ci.yaml
would update kubernetes/ci/controllers/generated/bridge.yaml
would update kubernetes/ci/controllers/generated/external-dns-main/patches.yaml
apply these changes? [y/N] y
changed autark8s.yaml
changed topology/clusters/ci.yaml
next: run `autark8s cluster sync ci` to create staging.example.com, delegate it, and grant dns.writers.main
```

_Route 53 caveat:_ `info:` line warns when a user approaches ~7 inline policies (`IAM allows 2,048 chars of inline policies per user, about 7 zones`).

**Agent / Script (identical; no credentials needed):**

```sh
autark8s cluster dns add ci staging.example.com --provider main --parent example.com --apply </dev/null
autark8s cluster sync ci --apply </dev/null
```

Passing `--credentials` when `dns-main.sops.yaml` already exists replaces it (preview prints `replaces kubernetes/ci/controllers/dns-main.sops.yaml`). Without `--credentials`, the existing file is untouched.

---

### 5. Zone at a second provider

**Start:** Project has `main` (`route53`). Now `eu.example.org` lives in Google Cloud DNS (`gcp`).
**Goal:** Add `gcp`, add `eu.example.org` to `ci` with its own GCP writer.

**Human (terminal):**

```text
$ autark8s dns provider add gcp --driver google
...
project_id: my-gcp-proj
credentials_json (path of JSON file): /run/secrets/gcp-admin.json
warning: delete /run/secrets/gcp-admin.json once you no longer need it; autark8s encrypted its values into dns/gcp.sops.yaml
...
# dns.infra.provider is already set (main), so dns.infra is left alone and not prompted
apply these changes? [y/N] y
wrote dns/gcp.sops.yaml
changed autark8s.yaml
next: add a zone with `autark8s cluster dns add <cluster> <zone> --provider gcp`

$ autark8s cluster dns add ci eu.example.org --provider gcp
# multiple providers exist, so --provider is required (or prompted in a terminal)
info: if eu.example.org existed before autark8s created it, grant the writer roles/dns.reader on project my-gcp-proj
writer identity for dns.writers.gcp (optional): autark8s-ci@my-gcp-proj.iam.gserviceaccount.com
credentials_json (path of JSON file): /run/secrets/gcp-ci.json
warning: delete /run/secrets/gcp-ci.json once you no longer need it; ...
would add dns.zones.eu.example.org (provider: gcp) to autark8s.yaml
would add eu.example.org to dns.app_zones in topology/clusters/ci.yaml
would set dns.writers.gcp in topology/clusters/ci.yaml
would create kubernetes/ci/controllers/dns-gcp.sops.yaml
would create kubernetes/ci/controllers/generated/external-dns-gcp/kustomization.yaml
...
apply these changes? [y/N] y
next: run `autark8s cluster sync ci`
```

**Agent (multi-line JSON piped on stdin):**

```sh
jq -n --rawfile key gcp-admin.json '{credentials_json: $key}' |
  autark8s dns provider add gcp --driver google --setting project_id=my-gcp-proj --credentials - --apply
jq -n --rawfile key gcp-ci.json '{credentials_json: $key}' |
  autark8s cluster dns add ci eu.example.org --provider gcp \
    --writer autark8s-ci@my-gcp-proj.iam.gserviceaccount.com \
    --credentials - --apply
autark8s cluster sync ci --apply </dev/null
```

**Script (mapping files, no terminal):**

```sh
autark8s dns provider add gcp --driver google --setting project_id=my-gcp-proj \
  --credentials /run/secrets/gcp-admin.yaml --apply </dev/null
autark8s cluster dns add ci eu.example.org --provider gcp \
  --writer autark8s-ci@my-gcp-proj.iam.gserviceaccount.com \
  --credentials /run/secrets/gcp-ci.yaml --apply </dev/null
autark8s cluster sync ci --apply </dev/null
```

If `eu.example.org` sits _between_ two zones of `main` (sandwich) or duplicates `<cluster>.<dns.infra.zone>` at another provider, `cluster dns add` refuses before writing any file (using the existing `project.CheckSharedNames` / sandwich rule).

---

### 6. Second cluster shares a zone

**Start:** `apps.example.com` is already in `autark8s.yaml` (at `main`) and used by `ci`. New cluster `prod` exists with no writer for `main`.
**Goal:** `prod` writes `apps.example.com` with its **own** writer identity (`autark8s-prod`); `external-dns` owner IDs `ci-main` and `prod-main` keep records apart.

**Human (terminal):**

```text
$ autark8s cluster dns add prod apps.example.com
info: apps.example.com is already in autark8s.yaml (provider: main, parent: example.com; shared with: ci)
info: each cluster keeps its own records with owner ID <cluster>-main
prod has no writer for main; set up kubernetes/prod/controllers/dns-main.sops.yaml now
writer identity for dns.writers.main (optional): arn:aws:iam::123456789012:user/autark8s-prod
...
would add apps.example.com to dns.app_zones in topology/clusters/prod.yaml
would set dns.writers.main in topology/clusters/prod.yaml
would create kubernetes/prod/controllers/dns-main.sops.yaml
...
apply these changes? [y/N] y
next: run `autark8s cluster sync prod`
```

**Agent (pipe + flags):**

```sh
printf '{"access_key_id":"%s","secret_access_key":"%s"}\n' "$PROD_KEY_ID" "$PROD_SECRET" |
  autark8s cluster dns add prod apps.example.com \
    --writer arn:aws:iam::123456789012:user/autark8s-prod \
    --credentials - --apply
autark8s cluster sync prod --apply </dev/null
```

**Script (file + flags):**

```sh
autark8s cluster dns add prod apps.example.com \
  --writer arn:aws:iam::123456789012:user/autark8s-prod \
  --credentials /run/secrets/r53-prod.yaml --apply </dev/null
autark8s cluster sync prod --apply </dev/null
```

Notice `--provider` and `--parent` are not needed (read from `autark8s.yaml`). Passing a conflicting `--provider` or `--parent` refuses and names what `autark8s.yaml` already states.

---

### 7. Listing what the project and clusters have

Read-only, never decrypts secrets, never calls a provider API (reads `autark8s.yaml`, topology files, writer file presence). Identical across human, agent, and script; exits `0` (or `1` on broken topology/unknown cluster).

```text
$ autark8s dns provider list
NAME   DRIVER   CAPS                              INFRA  CREDENTIALS         ZONES
main   route53  zones, writer-grants, atomic      yes    dns/main.sops.yaml  4
gcp    google   zones, writer-grants, atomic      no     dns/gcp.sops.yaml   1

$ autark8s dns zone list
ZONE                 PROVIDER  PARENT       USED BY
infra.example.com    main      -            (infra domain)
example.com          main      -            (parent of apps.example.com, staging.example.com)
apps.example.com     main      example.com  ci, prod
staging.example.com  main      example.com  ci
eu.example.org       gcp       -            ci

$ autark8s cluster dns list ci
CLUSTER  ZONE                  ROLE   PROVIDER  WRITER FILE                              WRITER PRINCIPAL
ci       ci.infra.example.com  infra  main      kubernetes/ci/controllers/dns-main.sops.yaml  arn:aws:iam::123456789012:user/autark8s-ci
ci       apps.example.com      app    main      kubernetes/ci/controllers/dns-main.sops.yaml  arn:aws:iam::123456789012:user/autark8s-ci
ci       staging.example.com   app    main      kubernetes/ci/controllers/dns-main.sops.yaml  arn:aws:iam::123456789012:user/autark8s-ci
ci       eu.example.org        app    gcp       kubernetes/ci/controllers/dns-gcp.sops.yaml   autark8s-ci@my-gcp-proj.iam.gserviceaccount.com

$ autark8s cluster dns writer list
CLUSTER  PROVIDER  WRITER FILE                                    PRINCIPAL                                       WRITES
ci       main      present                                        arn:aws:iam::123456789012:user/autark8s-ci      ci.infra.example.com, apps.example.com, staging.example.com
ci       gcp       present                                        autark8s-ci@my-gcp-proj.iam.gserviceaccount.com eu.example.org
prod     main      missing (run cluster dns writer add prod main) -                                               prod.infra.example.com
```

WRITES is the names the cluster writes, not what its credentials may change: with a driver that can't make zones, the writer holds rights on the whole domain.

Add `autark8s cluster dns list` (no cluster arg) to show every cluster, matching `cluster signal list`.

---

### 8. Removing a zone from a cluster and from the project

**Part A — remove from a cluster (`ci` stops using `eu.example.org`, its last zone at `gcp`):**

**Human (terminal):**

```text
$ autark8s cluster dns remove ci eu.example.org
would remove eu.example.org from dns.app_zones in topology/clusters/ci.yaml
would remove dns.writers.gcp from topology/clusters/ci.yaml (ci writes no other zone at gcp; cluster sync refuses a dangling entry)
would remove kubernetes/ci/controllers/generated/external-dns-gcp/
would update kubernetes/ci/controllers/generated/bridge.yaml
warning: left behind in the project:
  kubernetes/ci/controllers/dns-gcp.sops.yaml (and its entry in controllers/kustomization.yaml)
  gcp's key in adi-bridge-tsig.sops.yaml (if present)
  eu.example.org in autark8s.yaml (remove with `autark8s dns zone remove eu.example.org` if unused)
warning: left behind at gcp:
  the zone eu.example.org, its delegation, records marked ci-gcp, and the grant for autark8s-ci@my-gcp-proj.iam.gserviceaccount.com
remove kubernetes/ci/controllers/dns-gcp.sops.yaml too? run `autark8s cluster dns writer remove ci gcp`
apply these changes? [y/N] y
changed topology/clusters/ci.yaml
commit and push these files: Flux applies them
```

_If `ci` still writes another zone at `gcp`:_ `dns.writers.gcp` and `external-dns-gcp/` stay; only `eu.example.org` is dropped from `dns.app_zones` and `bridge.yaml`.

**Agent / Script:**

```sh
autark8s cluster dns remove ci eu.example.org --apply </dev/null
# optional follow-up to remove the credential file + kustomization entry cleanly:
autark8s cluster dns writer remove ci gcp --apply </dev/null
```

`cluster dns writer remove ci gcp` removes `dns.writers.gcp` (if present), deletes `kubernetes/ci/controllers/dns-gcp.sops.yaml`, removes its entry from `kubernetes/ci/controllers/kustomization.yaml`, regenerates `controllers/generated/`, and warns that the provider grant and TSIG key stay behind. (Deleting the file by hand without editing `kustomization.yaml` would break `cluster sync` via `refuseMissingWriters`.)

**Part B — remove from the project (`autark8s.yaml`):**

```text
$ autark8s dns zone remove eu.example.org
would remove dns.zones.eu.example.org from autark8s.yaml
warning: autark8s does not delete eu.example.org, its delegation, records, or grants at gcp; remove them there if no longer needed
apply these changes? [y/N] y
changed autark8s.yaml
```

**Refusals (exit `1`):**

- Still listed in a cluster's `dns.app_zones`: names each cluster and `autark8s cluster dns remove <cluster> <zone>`.
- Still named as `parent` of another zone in `dns.zones`: names each child zone.

**Agent / Script:**

```sh
autark8s dns zone remove eu.example.org --apply </dev/null
```

---

### 9. Replacing a writer's credentials

**Start:** `ci`'s `dns-main.sops.yaml` exists and its IAM access key is being rotated.
**Goal:** Replace `kubernetes/ci/controllers/dns-main.sops.yaml` with the new key; keep `dns.writers.main` as is.

**Human (terminal):**

```text
$ autark8s cluster dns writer add ci main
driver autark8s-dns-route53 0.3.0 (capabilities: zones, writer-grants, atomic-batch)
info: dns.writers.main is already arn:aws:iam::123456789012:user/autark8s-ci (keeping it; pass --writer to change)
credential type:
  1) access key (access_key_id, secret_access_key)
  2) role (role_arn, web_identity_token_file)
choose [1]: 1
access_key_id (hidden): ********
secret_access_key (hidden): ********
replaces kubernetes/ci/controllers/dns-main.sops.yaml
apply these changes? [y/N] y
wrote kubernetes/ci/controllers/dns-main.sops.yaml
commit and push: Flux reloads the Secret in external-dns-main and adi-bridge within a couple of minutes (no restart needed)
```

**Agent (pipe + flags):**

```sh
printf '{"access_key_id":"%s","secret_access_key":"%s"}\n' "$NEW_KEY_ID" "$NEW_SECRET" |
  autark8s cluster dns writer add ci main --credentials - --apply
```

**Script (file + flags):**

```sh
autark8s cluster dns writer add ci main --credentials /run/secrets/r53-ci-new.yaml --apply </dev/null
```

Prints `replaces ...` and (for a file) `warning: delete ...`. Exit `0`.

---

### 10. Provider that cannot make zones or grant writers (`rfc2136`)

**Start:** BIND/Knot/PowerDNS server at `198.51.100.53:53` with zone `infra.example.com` and two TSIG keys created on the server: `autark8s-admin` (`zonesub ANY` + AXFR) and `autark8s-ci` (scoped to `ci.infra.example.com` + AXFR).
**Goal:** `corp` provider configured, `ci` writes records under `ci.infra.example.com` inside `infra.example.com`.

**Human (terminal):**

```text
$ autark8s dns provider add corp --driver rfc2136
pinning autark8s-dns-rfc2136 (latest 0.2) in mise.toml, locking, installing...
driver autark8s-dns-rfc2136 0.2.0 (ADI 1.2; capabilities: none)
info: rfc2136 cannot make zones or grant writers; create zones and per-cluster TSIG keys on the server
server (host name or address of the primary DNS server): 198.51.100.53
port (53 when absent) [53]:
tsig_key_name (hidden): ********
tsig_secret (hidden): ********
tsig_algorithm (hmac-sha256, hmac-sha384 or hmac-sha512; hmac-sha512 when absent) []:
set corp as dns.infra.provider? [Y/n] y
dns.infra.zone: infra.example.com
would update mise.toml and mise.lock (autark8s-dns-rfc2136 0.2)
would create dns/corp.sops.yaml
would add dns.providers.corp in autark8s.yaml
would set dns.infra.zone to infra.example.com
would set dns.infra.provider to corp
apply these changes? [y/N] y
wrote dns/corp.sops.yaml
changed autark8s.yaml
next: add a cluster (`autark8s cluster add <name>`) and give it a per-cluster TSIG key with `autark8s cluster dns writer add <name> corp`

$ autark8s cluster dns writer add ci corp
driver autark8s-dns-rfc2136 0.2.0 (capabilities: none)
info: rfc2136 cannot grant writers; skipping dns.writers (scope the TSIG key to ci.infra.example.com on the server, and allow AXFR + TCP dynamic update)
tsig_key_name (hidden): ********
tsig_secret (hidden): ********
tsig_algorithm []:
would create kubernetes/ci/controllers/dns-corp.sops.yaml
would create kubernetes/ci/controllers/generated/external-dns-corp/kustomization.yaml
apply these changes? [y/N] y
wrote kubernetes/ci/controllers/dns-corp.sops.yaml
next: run `autark8s cluster sync ci`
```

_Refusals specific to `rfc2136`:_

- Passing `--parent` on `dns zone add` or `cluster dns add`: refused immediately (`the driver of corp cannot make zones: create the zone on the server and omit --parent`).
- Passing `--writer` on `cluster dns add` or `cluster dns writer add`: refused immediately (`the driver of corp cannot grant writers: scope the TSIG key on the server and omit --writer`).

**Agent (pipe + flags):**

```sh
printf '{"tsig_key_name":"%s","tsig_secret":"%s"}\n' "$ADMIN_KEY" "$ADMIN_SECRET" |
  autark8s dns provider add corp --driver rfc2136 --setting server=198.51.100.53 \
    --infra-zone infra.example.com --set-infra --credentials - --apply
printf '{"tsig_key_name":"%s","tsig_secret":"%s"}\n' "$CI_KEY" "$CI_SECRET" |
  autark8s cluster dns writer add ci corp --credentials - --apply
autark8s cluster sync ci --apply </dev/null
```

**Script (files + flags):**

```sh
autark8s dns provider add corp --driver rfc2136 --setting server=198.51.100.53 --setting port=53 \
  --infra-zone infra.example.com --set-infra --credentials /run/secrets/tsig-admin.yaml --apply </dev/null
autark8s cluster dns writer add ci corp --credentials /run/secrets/tsig-ci.yaml --apply </dev/null
autark8s cluster sync ci --apply </dev/null
```
