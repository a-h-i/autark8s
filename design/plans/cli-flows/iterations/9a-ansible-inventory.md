# 9a · Go Ansible inventory (#444)

Plan at `aea3f42a`. [Migration](../migration.md). Both files in the coordinator's
`9a-frozen.Pv1BLk` passed SHA256SUMS. The approved scenarios and override policy
in `work/444-inventory-acceptance.md` plus the approved schema and registry
scope in `work/444-9a-schema.md` and `work/444-9a-shared.md` govern. Independent review and a fresh
handoff come before implementation. The lead supplies the unchanged scenarios
and cmd acceptance test. Check hashes again after transfer and before review.

## 1. Share topology validation with the native check

First commit, `feat(check): validate topology with embedded schemas in Go`.
Start with check failures independent of host playbooks.

- Pin github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 in cli/go.mod and
  go.sum. Put shared rules in `cli/internal/topology/validation.go`.
  Both `cli/internal/check/topology_schema.go` (native adapter) and
  `cli/internal/ansible/inventory.go` call topology. Neither topology nor
  ansible imports the runner. A reverse import would close the cycle from
  check through project into topology.
- Move the sole embed directive from check.go to `cli/internal/check/home/embed.go`.
  This leaf package imports only embed. Expose home.FS containing
  `all:check.d all:lib all:share`. Read `share/schemas/<kind>.schema.json`
  directly and discover shell entries with `fs.Glob(home.FS, "check.d/*.sh")`.
  Resolve embedded paths under checkHome, leave absolute custom paths alone
  and never relocate native entries. Copy home.FS directly into checkHome
  without fs.Sub or a second home prefix. Continue adding lib/capacity.sh.
  Verify extracted hidden share/.editorconfig, scripts and schemas, excluding
  embed.go. Keep physical home/share/schemas paths, scripts/build-release,
  website generation, the jv pin, oidc-schema and repo-only checks intact.
- Take a relative path and one byte slice. Map the four known paths to
  fixed schema resources. Decode with pinned gopkg.in/yaml.v3 into any,
  preserve string keys and numeric types and validate the same object
  consumed by inventory. Avoid JSON reserialization that turns timestamps
  into strings or integers into floats. Cover anchors, merges, non-string
  keys, duplicate keys, date scalars, tags and null. Do not recover from
  invalid input by silently skipping a file. Compile once per schema with
  sync.OnceValues, returning errors. Use home.FS, UnmarshalJSON,
  NewCompiler, AssertFormat, an empty SchemeURLLoader, AddResource and
  Compile with fixed absolute resource IDs. Only built-in metaschemas and
  embedded resources may resolve. Test a missing external reference fails
  locally. Match name to filename stem for host, cluster and vSwitch after
  validation. Apply project.schema.json only in the check.
- Report all failing files in stable path order. Walk ValidationError.Causes,
  deduplicate and sort by escaped instance path and rule. Use structured
  error kinds, required names and safe field identifiers. Preserve existing
  Bats substrings for additional properties, missing properties, propertyName,
  enum, public bounded numeric fields and valid name mismatches. Avoid raw
  YAML errors, Error(), Got, source lines or values in diagnostics. Allow
  numeric got/want only for tested public topology ranges. Bound and escape
  keys. Test sentinel absence on malformed YAML, format, enum, pattern and
  nested failures in both stdout and stderr. Inventory errors must identify
  file, field and reason even when outside the limit.
- Remove home/check.d/topology-schema.sh. Register its native adapter in
  cli/internal/check/check.go. Leave home/check.d shell-only.
  Keep one registry keyed by name with origin and an optional Go runner.
  Register native, embedded and --checks entries via the same duplicate
  guard before chosen. Use the existing sorted slots, goroutines, wait,
  Result, CLI reporting and exit handling. Dispatch by entry inside each
  task. Keep shell runOne, path relocation, process groups and cancellation
  intact. Pass context to native enumeration and Git, check cancellation
  between files. No flag branch or second selector. Shared layOutHome,
  tool.For and layOutTrees may still need temp storage, mise or platform
  setup for Flux trees. The validator itself uses none.
- Mirror check_files for --root. In Git use git ls-files -z --cached --others
  --exclude-standard relative to root, deduplicate, skip deleted and
  non-files, retain tracked ignored files. Outside Git walk regular files
  excluding .git. Match only autark8s.yaml and direct *.yaml in topology/
  hosts, clusters and vswitches. Test nested roots, spaces, ignored,
  untracked, deleted and missing paths. Propagate enumeration errors.
  Preserve the existing non-Git fallback when Git is unavailable.
  Keep Git available for Git-specific tests. Check all existing topology-schema
  Bats unchanged, plus native-only without jv/yq, mixed native, embedded and
  custom success/failure, reversed --only order, --skip, default discovery,
  duplicate name even if unselected, unknown and empty selection, cancellation
  with a running shell child and native scan. Assert exact sorted results,
  summary, exit and no surviving child. Use synchronization rather than sleeps.

### Disposable evidence at aea3f42a

Earlier validator and registry spike, before the layout decision.
Context7 and cached source were checked. go version -m on pinned jv shows
b0fc661f4939, matching v6.0.3 module metadata. In a disposable cli + adi
archive, GOPROXY=off CGO_ENABLED=0 go build ./autark8s succeeded from
the populated cache with ansible importing check. go list -deps module
comparison added only jsonschema/v6. Existing x/text stayed at v0.45.0,
regexp2 did not enter the production build. The static binary used the
single existing embed and an empty scheme loader from an empty cwd with
PATH=/absent. Forgejo, reference and host-VM schema samples passed. Pinned
jv also accepted each VM variant. Nineteen paired probes agreed on status,
including bad IPv4, resolver, hostname, duplicate key, provider ID scalar
types and nonfinite numbers. Synthetic value markers stayed out of probe
diagnostics. Both accepted a trailing second document by reading the first.
Keep check parity and explicitly compare old inventory before deciding
multi-document behavior. No claim of full YAML equivalence.

A scratch common registry ran native-only with empty PATH and sorted
alpha PASS, topology-schema PASS, zulu FAIL with exit 1, skipped native
with exit 0 and rejected a duplicate even when selecting alpha. The spike
used fixture globbing and simplified error projection. Git selection, full
diagnostics, cancellation and filename agreement still need behavior tests.

Approved layout spike, separate from the registry probe. A clean archive
with the new leaf embed, both caller imports and schema compilation built
offline with CGO disabled. go list -deps on ansible and topology included
check/home and excluded check. All four validation schemas compiled.
The layout test discovered 23 remaining scripts. Extracted home matched
the source asset trees byte for byte with capacity.sh added. conflict-markers
and a custom layout check both passed. A scratch tar using the build-release
copy paths contained all five unchanged share/schemas files including OIDC.
No Go sources appeared in either output. This tested asset staging only.
The complete release build and combined registry tests remain to run.

## 2. Render the public topology (scenarios 6–12)

Second commit, `feat(ansible): render static host inventory`. Start with failing
table tests in `cli/internal/ansible/inventory_test.go`. Put the reader and
renderer in `inventory.go` there. Return complete bytes or a contextual error.
Use the same renderer for the CLI and repository fixtures. No topology cache, shell
subprocess, secret reader, project write or new adopter interface.

- Read autark8s.yaml and sorted topology/{hosts,clusters,vswitches}/*.yaml
  anew per run. Empty project settings work. The old “no project file” Bats
  setup actually touches an empty file. Keep project discovery unchanged.
  Enumerate disk inputs directly, including Git-ignored topology. Validate
  all three kinds with step 1 before rendering, including unselected files.
  Derive ordered inventory from those same decoded values. Never reopen
  mutable inputs via ReadHost, ReadCluster or VSwitches. Keep the explicit
  hosts list, nested storage and drive order. Use yaml.v3 nodes for ordered
  admins from a single narrow settings read. No full check.Run or Git here.
- Emit a single top-level `hosts` group with `vars` and ordered `hosts` mappings.
  Use double-quoted string nodes throughout, including keys, and explicit
  numeric, boolean and null values. Preserve empty containers. Test repeatable
  bytes and parsed types separately. Map sorting alone can reorder a2 and a10.
  In installed core 2.22.1, from_yaml parsed bare `on: yes` as True → True,
  001 as 1 and 2020-01-01 as a date. Test quoted inputs, storage key on,
  MACs, dates, IPv6, multiline PEM and host names yes/no. Compare against
  yq JSON for ambiguous input tags before choosing conversions.
  Emit decoded integers in decimal without rounding through floats. Encode
  finite floats with a decimal point and signed exponent if needed. Test
  1e3 → 1000 (the final yq JSON pass emits an integer), 0o17 → 15, 0x10 → 16 and quoted twins in provider_id.
  Test fractions at encoder level and schema refusal for fractional IDs. Refuse .inf and .nan with file and field, matching the
  JSON failures observed with pinned yq 4.55.1.
- Sort host and cluster files, local CP names and peer names by bytes.
  Test a-c before ab at each level under LC_ALL=C. Old shell globbing and
  peer sort can put ab first under en_US.UTF-8. Document this difference.
- Decode only trust.roots, admins.*.ssh_key, observability.base_remote_url,
  dns.infra.zone and dns.default.host from settings. Avoid ReadSettings and
  ReadDNS even indirectly via trustroots.listed or IngestURL. Pass extracted
  roots into shared list and path checks, and URL inputs into a pure helper.
  Test repo.known_hosts: x, acme_email: nope and malformed provider settings
  leave inventory unchanged.
- Group admin_ssh_keys includes every non-null ssh_key plus one space and
  the admin name in declaration order, default []. Test absent, null and
  empty keys (empty gives a leading space). Preserve yq's nested ["x", " a"]
  for a list key [x] under admin a pending any stricter rule. Extract the optional
  URL calculation in internal/project/ingest.go, keeping IngestURL's required
  contract. Validate explicit observability.base_remote_url against the existing
  HTTPS rule, else use https://observability.<dns.infra.zone>, else omit
  alloy_ingest_url_unencrypted. Test invalid explicit URL even with a zone.
- trust_roots_pem defaults to "". Share path checks and PEM scanning in
  internal/trustroots/trustroots.go. Read currently requires X.509 and rewraps
  via pem.EncodeToMemory. Keep that for sync. Expose a separate inventory
  result from the scanner retaining cleaned nonempty body lines and certificate
  boundaries, each ending in LF. Frozen AAAA/BBBB are deliberately synthetic.
  Deduplicate exact paths first seen, retain file and block order, remove CR,
  body spaces/tabs and outside text. Test non-list, empty, absolute, ..,
  symlink escape, missing/nonregular, invalid UTF-8, partial boundaries,
  wrong type, mismatched end, empty or invalid base64 and multiple errors.
  Agreement covers syntax errors only. Test a valid PEM envelope with
  non-X.509 bytes accepted by inventory and rejected by sync.
  Resolve under the real root and read the checked path. Never echo contents.
- Each host gets ansible_host from address, provider_id or null, full storage
  or {}, hardware_drives from hardware.drives[].id in order or [], uplink_mac
  from hardware.uplink.mac or null, resolvers_servers and clusters or [].
  Require MAC for members. Resolve primary then secondary from host dns,
  then dns.default.host, then 9.9.9.9 and 149.112.112.112. Reject incomplete
  pairs even in unused defaults. Ignore cluster DNS.
- Exact membership in cluster.hosts, by cluster filename, independent of
  requested limit. Test a/ab, overlapping clusters and worker-only members.
  Each entry has name, required api_hostname, mtu 1400, bridge br-vlan<VLAN>
  and integer vlan for a vSwitch clusters key, otherwise br-local-<id> and
  null vlan. No host node IP. Across all controlplane pools sort by node
  name, emit local controlplanes as name and out_ip 10.33.<id>.<ip_last_octet>.
  Only when local controlplanes exist, emit api_peers as unique other CP
  hosts sorted by name with name and address. Both lists default to [].
- Schema approval supersedes legacy null drive IDs and absent api_hostname.
  Test a missing drive id alongside valid drives. Require ip_last_octet for
  workers as well as CPs under the VM schema. Only CPs produce out_ip.
  Reject Web, bracket and port syntax through schema patterns for every
  generated host. Keep CheckHostName on requested arguments. Test mismatched
  file names across all three kinds, invalid IPv4/IPv6, hostname, ranges,
  unknown fields and incomplete storage even on unrelated hosts. Include
  quoted bracket addresses, negative reserve_mib, invalid Talos version,
  cpu_pool, missing subnet gateway and VLAN 4092 across both callers.
- Fail the entire generated run with path, field and reason, including errors
  outside the limit. Test malformed YAML, absent peer address (host file and address field), missing VLAN, duplicate cluster assignments and reused VLANs
  including conflicts with unused switches. Test rename, removal and edits
  between calls. Avoid silently converting missing values to zero.
- Ahmed approved four whole-inventory checks in work/444-9a-validation.md.
  Reject a listed cluster host without a file, a node assigned outside its
  cluster's hosts list, a missing cluster ID or missing ip_last_octet needed
  for network calculation, and any host name differing from the file stem.
  Check presence before computing. Test each independently outside a valid
  limit, including a renamed a alongside b where Ansible could silently run
  b alone. Name the input and cause without contents. Run matching custom
  source bypass controls. Reject exact physical host names `all`, `ungrouped`,
  `hosts` and `localhost` anywhere in generated inventory before rotation or
  launch. Report the file, name, collision with an Ansible group or the
  workstation, and remedy. Keep VM names, custom inventory and standalone
  validation unchanged. For a host named `ungrouped`, Ansible can lose
  `ansible_host` and ask SSH to connect to `ungrouped` instead of the
  configured address. Pinned Ansible 2.22.1
  with a limit of `x` and a host named `hosts` returned success with zero
  targets for the hosts group. A host named `all` made that limit fail.
  Test unrelated selections and unchanged encrypted files.

## 3. Prepare each play before launch (scenarios 1–5 and overrides)

Third commit, `feat(host): prepare private YAML inventory for each play`.
Change cli/autark8s/cmd/host/play.go and cli/internal/ansible/ansible.go.
Remove inventoryScript and both packages' fake archive setup. Replace the
missing-tools test with success without tools. Keep existing argv and
interactive tests and add reboot, cancellation and install failure controls.
In host_test.go remove hostProject's fake lib/inventory. Convert
TestABrokenInventoryFailsTheCommand to a malformed file and recording
playbook without installed tools, yq or collections. Assert the diagnostic
names the inventory file and no invocation occurred.

Replace abbreviated positive fixtures in cmd/host_test.go hostProject,
internal/ansible/ansible_test.go fakeAnsible and autark8s/main_test.go
project (both host and cluster). Remove main_test.go's archive stub too.
Supply region, address, libvirt_uri, hardware.memory_mib, reserve_mib and
cpus.exclusive/shared and full cluster/node data. Preserve exit 4 and
passthrough stderr. Keep cmd/host/tools_test.go invalid selection before
generation and standalone unlock/passphrase unaffected. Test valid
unclustered host with no storage or uplink and no clusters or switches.
Run schema and cross-file failures through direct install and confirmed
preview. Include a custom source over the same invalid topology.

1. Keep flags.ProjectRoot, ArgsLenAtDash, interactive Fill, checkHosts
   (CheckHostName and topology file stat), tool.For and runPlay. Configure
   maps to host, update/install/reboot to their names. Preserve caller cwd,
   autark8s.host.<play>, --limit in input order joined by commas, optional
   autark8s_yes JSON, --check then extra args. Exercise --diff, relative @file,
   -i and repeated --limit after --. They pass through unchanged and can
   change effective targets in Ansible. They never decide generation.
2. Branch on env.Get("ANSIBLE_INVENTORY") before any generation work.
   Nonempty means pass verbatim, no temp, links, plugin validation or topology
   scan, even with bad unrelated roots or clusters. Default script there.
   Otherwise default yaml. Accept a nonempty explicit list iff a trimmed
   comma-separated token equals yaml, ansible.builtin.yaml or ansible.legacy.yaml
   case-sensitively. Preserve original bytes. Test script,yaml and whitespace.
   Refuse script, ini, auto, YAML, empty-token-only and substring lookalikes
   with YAML guidance before launch. Environment defaults still override
   ansible.cfg inventory settings. Document this matrix in docs/project/hosts.md.
3. For generated sources create an absolute private MkdirTemp directory (0700),
   own cleanup immediately, write regular hosts.yaml (0600), link only existing
   project ansible/inventory/{group_vars,host_vars} directories by absolute
   path. Distinguish absence from permissions and broken links. Fail setup
   visibly. Remove only owned temp paths on partial setup, failed rotation,
   launch failure, cancellation, exit and success. Report cleanup failure
   alongside the original error. Test inaccessible TMPDIR, link failure,
   intact targets, missing executable, exit 17 and failed preview stopping apply.
4. Keep defaults only for empty settings, including ANY_UNPARSED_IS_FAILED=True
   under ANSIBLE_INVENTORY, project ansible and ansible/collections paths,
   host_group_vars,community.sops.sops in order, root user, pipelining True,
   optional ansible/ansible.cfg. Force AUTARK8S_PROJECT to root. Test overrides.
   Inventory never opens vars files. SOPS decryption belongs to the vars plugin.
5. Keep nonterminal preview, terminal confirmation, explicit --apply skip,
   install planPassphrases and prepended install_passphrase_planned JSON.
   Today newPassphrases runs before ansible.Run. Split preparation from
   execution so each apply validates and writes inventory before rotation.
   Check existing links first and add host_vars if rotation creates it.
   Preserve encrypted writes, warning acknowledgement and success-only commit
   reminders. Test no rotation on invalid generated input, new directory
   visibility and existing partial-write semantics on later failure. Never
   roll back passphrases automatically. Rebuild on apply after preview.
   Change a fixture address at confirmation and verify fresh output. Break
   topology at confirmation and verify no second launch. For each generated
   schema, name or cross-file refusal test install --apply with existing and absent encrypted host vars.
   Assert no SOPS invocation, no playbook, unchanged ciphertext bytes and
   no newly created file. Repeat for temporary setup and plugin failure.

## 4. Switch repository callers and remove the script (scenarios 10–14)

Fourth commit, `feat(host)!: retire the tools inventory script`.

- Use the existing CLI with a private recording ansible-playbook for
  repository fixtures. Invoke the absolute built CLI with --project and
  host configure on one actual fixture host, stdin closed, PATH containing
  only the recorder, no mise, SSH or real playbook fallback. Clear inventory
  overrides. The recorder uses an absolute cat to capture only hosts.yaml
  during invocation, never project vars. Require a successful exit and fresh
  nonempty capture. Test missing recorder fails closed. Build the CLI once
  per Bats file. In install-play.bats regenerate
  before **each** direct play and jump.yml invocation, including after mirror
  and encryption edits. Keep vars links, stub SSH, guard, refusal and leak
  assertions. Fail before use on generation error, never reuse stale bytes.
- In scripts/check.d/network-agreement.sh use the runner’s absolute
  AUTARK8S and the same isolated recorder with the absolute fixture path. Retain
  separate tofu/tests/network local module output, lib.sh derivations and
  rendered cluster-vars.yaml NODE_CIDR. Read .hosts.hosts entries directly,
  project bridge/vlan/mtu and controlplane_out with owning host, sort unique
  shared lines and compare each source to its own module subset. Check every
  exit before sorting. Missing, unreadable, malformed or empty inventory must
  fail by source even if the pipeline's last command succeeds.
- Scenario 13 keeps network_lib_lines and its calls through value to node_ip,
  node_out_ip, controlplanes, cluster_bridge, cluster_vlan and node_mtu,
  including topo and cluster_vswitch_file. Removing the shell comparator
  loses the only independent check of every VM address, including workers.
  A CIDR cannot detect a wrong last octet and inventory has no node IP.
  The smallest equivalent check keeps this projection against module lines
  excluding CIDR. Mutate one worker node_ip and assert only its shell and
  module lines differ. If shell retirement is later approved, compare each
  named topology.Cluster.Address to module IPs alongside inventory and CIDR
  checks. That restores address coverage but loses shell independence.
- In check.bats network_tree add region, valid system and volume_groups
  storage, requirements.data and api_hostname. Retain all topology module
  fields. Upgrade inventory.bats and parity positives likewise. Check renamed
  install-play hosts, mirror and unencrypted mutations against the schema.
  Preserve tests/e2e/lib.sh's existing topology check and VM variants.
  Mutate recorded fixture bytes in a disposable copy of the check harness. Assert exact missing/extra lines and source for wrong CP
  host, bridge and way-out IP, and rendered CIDR separately. Keep shell
  mutations independent. A broken shell bridge must now flag only lib.sh.
  Include recorder failure and unusable output. Keep the no-clusters skip.
- Move inventory.bats host fields, defaults, membership, peers, trust bytes
  and refusals to step 2 tables. Retain the cross-reader bad-file corpus
  against the recording CLI, cluster sync and trust-roots in Bats. Replace
  script --host {} with effective per-host checks. No script protocol remains.
- Delete autark8s-tools/lib/inventory. Recheck tracked and indirect callers
  before removing repository lib.sh helpers cluster_addresses and
  observability_remote_url. A whole-word search outside plans at aea3f42a
  found only lib.bats for the former and inventory plus lib.bats for the
  latter in that library. lb-pools.sh uses a separate cluster_addresses
  sourced by check.go from cli/internal/check/home/lib/lib.sh. Leave it and
  its tests intact. Retire only obsolete lib.bats cases, transferring URL
  tests for DNS_DOMAIN independence, unreadable settings, paths, trailing
  slash, ports, HTTP, dollar signs and spaces to Go. Keep lib.sh for network, release,
  e2e and other shell consumers. Remove stale paths in .github/workflows/
  host-vm.yaml and install-vm.yaml, cover ansible, check (including schemas),
  project, topology, trustroots
  and host command changes. Hash those Go inputs plus module files in
  tests/host-vm/image. Preserve tree.sh historical fallback and base images.
  Update tofu/tests/network/main.tf commentary. Audit mise test filters and
  pre-push so Go changes exercise migrated Bats. Keep scripts/build-release
  archive roots bin/lib/share/mise.toml and release.yaml auction/schema smoke.
  Extend build-release.bats to require lib/lib.sh and absent lib/inventory.
  Leave auction files, updater, includes, signing and publication alone.
- Update docs/project/hosts.md, docs/contributing/layout.md, design/trusted-roots.md,
  design/networking/cni.md and docs/contributing/test-writing-guide.md
  for native discovery and remaining shell checks. Add breaking YAML note in docs/releases/unreleased/
  covering previously tolerated schema-invalid topology, cross-file checks, byte ordering, direct script removal,
  plugin settings, matching CLI/tools versions
  and migration to host verbs. Preserve historical plans.

## Proof before cutover

Keep one-time inventory-parity.py in the coordinator's ignored work/ folder
outside the commit. Use LC_ALL=C for shell sorting and C.UTF-8 for Ansible, which requires UTF-8.
Keep current pinned fixture checks
in inventory.bats without requiring Git history in CI. Use git archive of
aea3f42a for old lib/inventory and lib.sh in an isolated temp tree. Recreate
old hosts symlink and matching vars links. Build the new CLI, use a disposable
TEST-NET project, clean HOME, TMPDIR, config, no agent, allowlisted absolute
tools and a recording ansible-playbook on PATH with no archive. Run host
configure ab noninteractively, inspect while alive, then assert cleanup.
Use the same public fixture for both sources including ordered admins, multiple
CPs, conflicting vars and scalar traps. Repeat on a sanitized Forgejo copy.

- Verify core 2.22.1 and pinned collections. Compare ansible-inventory --graph
  group edges and host sequence, --host NAME JSON for every host, and group
  scope separately from raw legacy script output and static document before
  overlays. Never run ansible-inventory --list. Ignore only temporary path
  differences and mapping presentation. Compare recursively by exact type,
  key set, list order and bytes. Check concrete winners as well as equality.
- Stage inventory group/host, plain group_vars/host_vars and encrypted group
  and host collisions separately and together. Use fixture-only age identity,
  generate sentinel in memory, pipe to sops encryption, persist ciphertext
  only. Capture decrypted JSON in memory, report paths only. Disable logs,
  caches and verbose output. Run a controller-only assertion play with
  gather_facts false, local connection, no_log and JSON -e to prove extra
  vars win. Assert sentinel by digest. Check child output and temp/project
  files for leaks, inspect plugin and writer paths for transient writes.
  Missing identity must fail the proof. No remote tasks or real credentials.
- Prove comparator sensitivity by changing one type, list order, group scope,
  member and winner independently. Exercise all approved plugin forms with
  core. yaml.py trusts templates and expands host patterns. Test inert Jinja
  expressions in a local assertion ({{ 40 + 2 }} yields 42 in both plugins,
  so avoid !unsafe). Reject bracket/port names via schema and compare
  literal limits for group-name collisions with --list-hosts on a local play.

Compare the native check independently against pinned jv -f for each
fixture file and single-field mutation, including project-only invalid
settings accepted by inventory. Check filenames separately. Use isolated
fixture trees without Flux entries for no-tools assertions. Verify an
ignored invalid host is skipped by check but blocks generated inventory.
Keep old effective Ansible parity on schema-valid inputs and assert intended
schema refusals separately.

Run from repository root with pinned dependencies already installed. Commands
use the coordinator’s ignored work directory as $work.

```sh
f="$work/9a-frozen.Pv1BLk"
(cd "$f" && sha256sum -c SHA256SUMS)
cmp "$f/inventory_acceptance_test.go" cli/autark8s/cmd/inventory_acceptance_test.go
cmp "$f/9a-ansible-inventory-scenarios.md" design/plans/cli-flows/iterations/9a-ansible-inventory-scenarios.md
(cd cli && go test -count=1 ./autark8s/cmd -run InventoryAcceptance)
(cd cli && GOPROXY=off CGO_ENABLED=0 go build -o /dev/null ./autark8s)
(cd cli && go test -count=1 ./internal/check/... ./internal/topology ./autark8s ./internal/ansible/... ./internal/project ./internal/trustroots ./autark8s/cmd/...)
mise exec -- python3 "$f/../inventory-parity.py" aea3f42a
mise exec -- bats tests/scripts/inventory.bats tests/scripts/install-play.bats
mise exec -- bats -f 'network-agreement|trust-roots|topology-schema' tests/scripts/check.bats
scripts/check-fixture --only topology-schema
mise run check-platform -- --only network-agreement
mise exec -- bats tests/scripts/lib.bats tests/scripts/build-release.bats
mise exec -- bats -f lb-pools tests/scripts/check.bats
git diff --check
```

## Review gates

Use the verified Pv1BLk pack for this review. Repeat its manifest check
and compare both transferred files without editing either. Wait for
independent review and a new implementation handoff.

Shared validation rejects duplicate node names across pools in a cluster.
Allow the same name in different clusters. Both callers report the cluster
and duplicate name. Custom inventory bypasses generation. The old script
silently omitted both control planes in a two-pool fixture. Inventory also
rejects multiple YAML documents, as the old script failed on two hosts in
one file. The standalone check retains the first-document behavior of jv. Any additional tightening beyond
the approved schemas, filename agreement and cross-file checks needs
separate approval if legacy succeeds. Stop cutover
on unexplained differences. Review release scope with a maintainer. VM proof
requires separate authorization before merge. No live operations here.
