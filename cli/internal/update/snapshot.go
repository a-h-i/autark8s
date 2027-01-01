// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// snapshot.go holds the snapshot registry and the step interface a snapshot is made of, and pinStep, the
// step every version starts with.

package update

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// Runner runs a command in dir, showing its output.
type Runner func(dir, name string, args ...string) error

// Env is what a step works with.
type Env struct {
	// Root is the project's folder.
	Root string
	// Version is the release the snapshot reaches; From the release the project comes from, the one before it in the update.
	Version string
	From    string
	Digests release.Digests
	Run     Runner
	// Out takes what a step has to tell the person.
	Out io.Writer
}

// Step is one change a snapshot makes to the project's files. It returns the files it changed or began to write, relative to Root, with an error too.
type Step interface {
	Apply(env Env) ([]string, error)
}

// Continuer is a step that needs the person's answer before its work: --continue runs it again once the files of its stop are fixed.
type Continuer interface {
	Step
	Continue(env Env) ([]string, error)
}

// Snapshot is what it takes to reach a version beyond moving the pins: the layout its tools are locked in, its
// steps, run in order after pinStep, and whether the version ends an update.
type Snapshot struct {
	// EmbeddedTools writes the CLI's file of tool pins into the project, in place of the release's include and the tools
	// archive, before the tools are locked, at this version and every later one.
	EmbeddedTools bool
	// RaisesVersions raises the versions of the platform's core parts in the project's files, at this release as the target and every later one.
	RaisesVersions bool
	// PreCheck runs before verifying or branching (when first) and before creating Pending (during proceed or Continue).
	// A non-empty message stops the update cleanly if earlier versions were committed, or refuses it before changing anything.
	PreCheck func(root string) (string, error)
	Steps    []Step
	// DeployAlone marks a version that must be deployed on its own: Run commits it and ends there, even
	// when the target is later, and the rest is a later run.
	DeployAlone bool
}

// Snapshots holds the snapshot of each version that has its own; a release candidate gets its release's, and every
// other version the empty one.
type Snapshots map[string]Snapshot

// signatureCheckRelease is the release whose update writes the signature check into the clusters made before it,
// and pins their modules on ghcr.io by digest.
const signatureCheckRelease = "v0.1.0"

var registered = Snapshots{
	"v0.3.0":              {PreCheck: checkLegacyDNS, Steps: []Step{acmeCARootsHeader, ClusterCertificateIssuers{}, hostsIngestHeader, HostsAddress{}, generatedSecretsRule, TenantLists{}, retentionHeader, KeepRetention{}, IgnoreSnapshots{}, issuerPort, hostsLogsStopped, runnersLogsStopped, hostDueAlerts, lokiStreamLimit}},
	"v0.2.4":              {Steps: []Step{observabilityHeader, ObservabilityIngest{}, ClusterIssuers{}}},
	"v0.2.3":              {Steps: []Step{certificateIssuersHeader, CertificateIssuers{}}},
	"v0.2.1":              {RaisesVersions: true, Steps: slices.Concat(hostAlertLinks, leftBehind, []Step{runtimeFolderRule, BuildDirDescription{}})},
	"v0.2.0":              {EmbeddedTools: true, Steps: slices.Concat(commandRenames, []Step{secretsRule, VolumeRule{}, GeneratedFolder{}, ClusterResolvers{}, gitleaksConfig}, clusterCommands, repository, secretCommands, checkCommands, dashboardSteps(), []Step{hostAlerts})},
	signatureCheckRelease: {Steps: []Step{SignatureCheck{}, ModuleDigest{}, releaseAgeExcludes, RenameHostSetting{From: "lock_memory", To: "preallocate_memory"}, alertmanagerPatch, mimirRules}},
	"v0.0.4":              {Steps: []Step{alertmanagerPatchFix, mimirRulesFix}},
	"v0.0.3":              {Steps: []Step{AddFile{Path: ".gitleaks.toml", Content: gitleaksV003}}},
}

// acmeCARootsHeader mentions optional ca_roots in the autark8s.yaml header.
var acmeCARootsHeader = RenameText{Path: projectFile, Pairs: [][2]string{{
	"# certificates.issuers.<name>.acme: a named ACME DNS-01 issuer (`server`, optional `email`, `challenge: dns01`).\n",
	"# certificates.issuers.<name>.acme: a named ACME DNS-01 issuer (`server`, optional `email` and `ca_roots`, `challenge: dns01`).\n",
}}}

// issuerPort states the issuer's port in the sign-in settings, above the host name its comment also covers.
var issuerPort = RenameText{Path: "kubernetes/settings/operator-oidc-vars.yaml", Unless: "OIDC_HOST_PORT", Pairs: [][2]string{
	issuerPortPair("Grafana, Radar and OpenBao"),
	issuerPortPair("Grafana, Radar, OpenBao and Forgejo"),
}}

func issuerPortPair(apps string) [2]string {
	const start = "  # The issuer's host name"
	return [2]string{
		start + ": the Cilium policies of " + apps + " allow it.\n",
		start + " and port: the Cilium policies of " + apps + " allow that port on that host.\n  OIDC_HOST_PORT: \"443\"\n",
	}
}

// generatedSecretsRule tells the agent of a project that `autark8s secret new --generate` makes a random value.
var generatedSecretsRule = RenameText{Path: "AGENTS.md", Pairs: [][2]string{
	{
		"with the `sops edit` command it prints. Never add a key",
		"with the `sops edit` command it prints. A key that only needs a random value, such as a password, takes `--generate <key>`: the CLI makes the value and prints nothing of it. Never add a key",
	},
	{
		"in one message. Per file:",
		"in one message. A value that only has to be random is not one of them: `--generate <key>` makes it. Per file:",
	},
}}

// commandRenames moves the command names in the files a project holds, from the names v0.1.0 ships to v0.2.0's:
// the admin key checks in mise.toml's tasks and its comment on ansible-deps, and the commands the header of autark8s.yaml names; then it moves the
// state bucket under state.default.s3.
var commandRenames = []Step{
	RenameText{Path: miseFile, Pairs: [][2]string{{"admin check:ssh", "admin check --ssh"}, {"admin check:age", "admin check --age"}, {"which autark8s-ansible runs.", "which `autark8s host` runs."}}},
	RenameText{Path: projectFile, Pairs: [][2]string{
		{"admin add:ssh", "admin add --ssh"}, {"admin add:age", "admin add --age"},
		{"# state: the S3-compatible bucket that holds every cluster's OpenTofu state; `autark8s state set` sets it.",
			"# state.default.s3: the S3-compatible bucket a new cluster keeps its OpenTofu state in, unless `autark8s cluster add` is given another; the first cluster sets it."},
		{"`autark8s cluster add:age` sets it", "`autark8s cluster add` sets it"},
	}},
	StateDefault{},
}

// secretsRule rewrites the secrets rule of the AGENTS.md v0.1.0's init writes to v0.2.0's, which lets an agent pipe a secret.
var secretsRule = RenameText{Path: "AGENTS.md", Pairs: [][2]string{{
	"- **Secrets:** never generate, write, decrypt, print or read the value of a secret: not from a `*.sops.yaml`, not from a cluster (`kubectl get secret -o yaml`), not from disk (`~/.ssh/`).",
	"- **Secrets:** never print a secret or read it into the conversation; to use one, pipe the command's output into the command that needs it. This holds for a `*.sops.yaml`, a cluster (`kubectl get secret -o yaml`) and disk (`~/.ssh/`). Never generate or write a secret's value yourself.",
}}}

// runtimeFolderRule takes the cluster's folder out of the rule on decrypted values in the AGENTS.md init wrote before.
var runtimeFolderRule = RenameText{Path: "AGENTS.md", Pairs: [][2]string{{
	"in memory, under `$XDG_RUNTIME_DIR/autark8s/<cluster>/`.",
	"in memory, under `autark8s/` in the runtime folder.",
}}}

// clusterCommands moves the files a project holds from the scripts autark8s-talosconfig, -kubeconfig, -tofu and
// -render-cluster-vars to the `autark8s cluster` commands that replace them.
var clusterCommands = []Step{
	RenameText{Path: "AGENTS.md", Pairs: [][2]string{
		{"$(autark8s-kubeconfig <cluster>)", "$(autark8s cluster kubeconfig <cluster>)"},
		{"$(autark8s-talosconfig <cluster>)", "$(autark8s cluster talosconfig <cluster>)"},
		{"`autark8s-tofu <cluster> plan -out=<file>`", "`autark8s cluster sync <cluster>`"},
	}},
	RenameText{Path: "tofu/clusters/*/main.tf", Pairs: [][2]string{
		{"Run it through autark8s-tofu, which supplies", "Run it through autark8s cluster tofu, which supplies"},
		{"Short-lived Talos client certificate from autark8s-talosconfig --print-client-json.", "Short-lived Talos client certificate, from autark8s cluster tofu."},
	}},
	RenameText{Path: "tofu/clusters/*/versions.tf", Pairs: [][2]string{{"encrypted by autark8s-tofu, which also", "encrypted by autark8s cluster tofu, which also"}}},
	RenameText{Path: "kubernetes/*/cluster-vars.yaml", Pairs: clusterVarsHeader},
	RenameText{Path: "kubernetes/*/lb-pools.yaml", Pairs: clusterVarsHeader},
	RenameText{Path: "kubernetes/settings/observability-vars.yaml", Pairs: clusterVarsHeader},
}

// repository moves the repository's URL into autark8s.yaml and names the block in the file's header.
var repository = []Step{
	RenameText{Path: projectFile, Pairs: [][2]string{{"the first cluster sets it.\n# admins.<name>.ssh_key:", "the first cluster sets it." + repoComment + "\n# admins.<name>.ssh_key:"}}},
	RepoBlock{},
}

const repoComment = `
# repo.url: this repository, which every cluster's Flux syncs from; ` + "`autark8s repo set`" + ` sets it.
# repo.known_hosts: the SSH host keys Flux checks the repository's host with, as known_hosts lines; ` + "`autark8s repo host-keys`" + ` renews them. A repository on github.com needs none.`

// secretCommands moves the files a project holds from `autark8s sops render` and autark8s-secret-skeleton to the `autark8s secret`
// commands that replace them.
var secretCommands = []Step{
	RenameText{Path: projectFile, Pairs: [][2]string{{"`autark8s sops render`", "`autark8s secret sync`"}}},
	RenameText{Path: ".sops.yaml", Pairs: [][2]string{
		{"`autark8s sops render` rewrites it", "`autark8s secret sync` rewrites it"},
		{"the credentials of outside accounts: admins only.", "the credentials of outside accounts and DNS providers: admins only."},
		{"path_regex: (talos|tofu|ansible|accounts)/", "path_regex: (talos|tofu|ansible|accounts|dns)/"},
	}},
	RenameText{Path: "AGENTS.md", Pairs: [][2]string{
		{"with `autark8s-secret-skeleton`: it writes", "with `autark8s secret new`: it writes"},
		{"create every file first with `autark8s-secret-skeleton`, then", "create every file first with `autark8s secret new`, then"},
	}},
}

// checkCommands moves the files a project holds from autark8s-check, autark8s-host-capacity and autark8s-doctor to the
// `autark8s` commands that replace them. The mise task keeps its name.
var checkCommands = []Step{
	RenameText{Path: miseFile, Pairs: [][2]string{
		{`description = "Run the static checks (autark8s-check)"`, `description = "Run the static checks (autark8s check)"`},
		{`run = "autark8s-check"`, `run = "autark8s check"`},
	}},
	RenameText{Path: "AGENTS.md", Pairs: [][2]string{
		{"`autark8s-host-capacity` shows", "`autark8s host capacity` shows"},
		{"`autark8s-doctor` says", "`autark8s doctor` says"},
	}},
	RenameText{Path: ".gitignore", Pairs: [][2]string{{"# Downloads autark8s-check caches", "# Downloads autark8s check caches"}}},
}

var clusterVarsHeader = [][2]string{{"# Generated by autark8s-render-cluster-vars from ", clusterSyncHeader}}

// gitleaksConfig narrows the SOPS allowlist of an older .gitleaks.toml to encrypted files, and adds the post-quantum age key rule.
var gitleaksConfig = RenameText{Path: ".gitleaks.toml", Pairs: [][2]string{
	{`description = "SOPS files. The sops-encrypted check guarantees their values are encrypted."
paths = ['''\.sops\.ya?ml$''']`, `description = "SOPS-encrypted files. The sops-encrypted check guarantees their values are encrypted."
paths = ['''[^/]\.sops\.ya?ml$''']`},
	{`description = "age recipients, as in autark8s.yaml. They are public keys; a private key starts with AGE-SECRET-KEY-."
regexes = ['''^age1[0-9a-z]{58,}$''']`, `description = "age recipients, as in autark8s.yaml. They are public keys; a private key starts with AGE-SECRET-KEY- or AGE-SECRET-KEY-PQ-."
regexes = ['''^age1[0-9a-z]{58,}$''']

# gitleaks' age-secret-key rule matches only classic keys; age also writes post-quantum ones.
[[rules]]
id = "age-secret-key-pq"
description = "A post-quantum age private key, which starts with AGE-SECRET-KEY-PQ-."
regex = '''AGE-SECRET-KEY-PQ-1[0-9A-Z]{58}'''`},
}}

// releaseAgeExcludes exempts the release's own tools from mise's minimum release age, as v0.1.0's init writes it.
var releaseAgeExcludes = MiseSetting{
	Key:     "minimum_release_age_excludes",
	Value:   `["autark8s", "autark8s-tools"]`,
	Comment: "# A new release of autark8s installs without mise's minimum release age; `autark8s update` verifies its attestation itself.",
}

// gitleaksV003 is .gitleaks.toml as v0.0.3 ships it.
//
//go:embed snapshots/v0.0.3/gitleaks.toml
var gitleaksV003 string

// alertmanagerPatch and mimirRules are the files of the lgtm component the Alertmanager sidecar fix changes, on each cluster that has them.
// v0.0.1 to v0.0.3 ship each alike; v0.0.4 ships the fixed patch and its own mimir.yaml.
var (
	alertmanagerPatch = Merge{
		Path:   "kubernetes/" + clusterToken + "/apps/lgtm/alertmanager-patch.yaml",
		Theirs: alertmanagerPatchV010,
		Bases:  map[string]string{"v0.0.1": alertmanagerPatchV001, "v0.0.4": alertmanagerPatchV004},
	}
	mimirRules = Merge{
		Path:   "kubernetes/" + clusterToken + "/configs/platform-monitoring/lgtm/mimir.yaml",
		Theirs: mimirRulesV010,
		Bases:  map[string]string{"v0.0.1": mimirRulesV001, "v0.0.4": mimirRulesV004},
	}
)

// alertmanagerPatchFix and mimirRulesFix bring the two files as v0.0.4 ships them.
var (
	alertmanagerPatchFix = Merge{Path: alertmanagerPatch.Path, Theirs: alertmanagerPatchV004, Bases: map[string]string{"v0.0.1": alertmanagerPatchV001}}
	mimirRulesFix        = Merge{Path: mimirRules.Path, Theirs: mimirRulesV004, Bases: map[string]string{"v0.0.1": mimirRulesV001}}
)

//go:embed snapshots/v0.1.0/alertmanager-patch.yaml
var alertmanagerPatchV010 string

//go:embed snapshots/v0.1.0/v0.0.1/alertmanager-patch.yaml
var alertmanagerPatchV001 string

//go:embed snapshots/v0.1.0/v0.0.4/alertmanager-patch.yaml
var alertmanagerPatchV004 string

//go:embed snapshots/v0.1.0/mimir.yaml
var mimirRulesV010 string

//go:embed snapshots/v0.1.0/v0.0.1/mimir.yaml
var mimirRulesV001 string

//go:embed snapshots/v0.1.0/v0.0.4/mimir.yaml
var mimirRulesV004 string

// hostAlerts is the hosts' alert rules of the lgtm component on each cluster that has them: v0.0.1 to v0.1.1 ship the file alike, and v0.2.0 adds DriveSaturated.
var hostAlerts = Merge{
	Path:   "kubernetes/" + clusterToken + "/configs/platform-monitoring/lgtm/hosts/host.yaml",
	Theirs: hostAlertsV020,
	Bases:  map[string]string{"v0.0.1": hostAlertsV001},
}

//go:embed snapshots/v0.2.0/host.yaml
var hostAlertsV020 string

//go:embed snapshots/v0.2.0/v0.0.1/host.yaml
var hostAlertsV001 string

// hostDueAlerts adds the alerts of a host that is due for updates or a reboot, which v0.3.0 ships in the hosts' alert rules.
var hostDueAlerts = Merge{
	Path:   hostAlerts.Path,
	Theirs: hostAlertsV030,
	Bases:  map[string]string{"v0.0.1": hostAlertsV001, "v0.2.0": hostAlertsV020, "v0.2.1": hostAlertsV021},
}

//go:embed snapshots/v0.3.0/hosts-host.yaml
var hostAlertsV030 string

//go:embed snapshots/v0.3.0/v0.2.1/host.yaml
var hostAlertsV021 string

// hostsLogsStopped and runnersLogsStopped are the project's copies of AlloyLogsStopped, which every release before v0.3.0 ships alike and v0.3.0 has tell of each log writer.
var (
	hostsLogsStopped = Merge{
		Path:   "kubernetes/" + clusterToken + "/configs/platform-monitoring/lgtm/hosts/alloy.yaml",
		Theirs: hostsAlloyRulesV030,
		Bases:  map[string]string{"v0.0.1": hostsAlloyRulesV001},
	}
	runnersLogsStopped = Merge{
		Path:   "kubernetes/" + clusterToken + "/configs/platform-monitoring/arc-runners/alloy-logs-stopped-patch.yaml",
		Theirs: runnersLogsStoppedV030,
		Bases:  map[string]string{"v0.0.1": runnersLogsStoppedV001},
	}
)

// lokiStreamLimit adds LokiTenantNearStreamLimit to the project's copy of the stack's own alerts, which v0.1.0 to v0.2.6 ship alike.
var lokiStreamLimit = Merge{
	Path:   mimirRules.Path,
	Theirs: mimirRulesV030,
	Bases:  map[string]string{"v0.0.1": mimirRulesV001, "v0.0.4": mimirRulesV004, "v0.1.0": mimirRulesV010},
}

//go:embed snapshots/v0.3.0/mimir.yaml
var mimirRulesV030 string

//go:embed snapshots/v0.3.0/hosts-alloy.yaml
var hostsAlloyRulesV030 string

//go:embed snapshots/v0.3.0/v0.0.1/hosts-alloy.yaml
var hostsAlloyRulesV001 string

//go:embed snapshots/v0.3.0/alloy-logs-stopped-patch.yaml
var runnersLogsStoppedV030 string

//go:embed snapshots/v0.3.0/v0.0.1/alloy-logs-stopped-patch.yaml
var runnersLogsStoppedV001 string

// hostAlertLinks moves the runbook links of the hosts' alert rules from the platform repository's files to the website's pages.
var hostAlertLinks = []Step{
	RenameText{Path: hostRulesDir + "host.yaml", Pairs: runbookPages},
	RenameText{Path: hostRulesDir + "vms.yaml", Pairs: runbookPages},
	RenameText{Path: hostRulesDir + "api-proxy.yaml", Pairs: runbookPages},
}

// hostRulesDir is the folder of the hosts' alert rules on every cluster, as a pattern.
const hostRulesDir = "kubernetes/*/configs/platform-monitoring/lgtm/hosts/"

var runbookPages = [][2]string{
	runbookPage("host-boot-and-unlock"),
	runbookPage("host-storage"),
	runbookPage("api-unreachable"),
}

// runbookPage pairs a troubleshooting page's address in the platform repository with its address on the website.
func runbookPage(name string) [2]string {
	return [2]string{
		"https://github.com/a-h-i/autark8s/blob/main/docs/troubleshooting/" + name + ".md",
		"https://autark8s.org/docs/latest/troubleshooting/" + name + "/",
	}
}

// For returns the version's snapshot; a release candidate without its own gets the snapshot of its release.
func (s Snapshots) For(tag string) Snapshot {
	if snap, ok := s[tag]; ok {
		return snap
	}
	if v, err := parseVersion(tag); err == nil && !v.full() {
		if snap, ok := s[v.release()]; ok {
			return snap
		}
	}
	return Pseudo()
}

// embedsTools says whether the snapshot of the tag's release, or of an earlier one, puts the CLI's tool pins in the project.
func (s Snapshots) embedsTools(tag string) bool {
	return s.since(tag, func(snap Snapshot) bool { return snap.EmbeddedTools })
}

// raisesVersions says whether an update that targets the tag raises the versions of the platform's core parts.
func (s Snapshots) raisesVersions(tag string) bool {
	return s.since(tag, func(snap Snapshot) bool { return snap.RaisesVersions })
}

// since says whether the snapshot of the tag's release, or of an earlier one, has the property.
func (s Snapshots) since(tag string, has func(Snapshot) bool) bool {
	at, err := parseVersion(tag)
	if err != nil {
		return false
	}
	for name, snap := range s {
		since, err := parseVersion(name)
		if err == nil && has(snap) && slices.Compare(since.nums[:], at.nums[:]) <= 0 {
			return true
		}
	}
	return false
}

// versions lists the versions that have a snapshot.
func (s Snapshots) versions() []string {
	out := make([]string, 0, len(s))
	for v := range s {
		out = append(out, v)
	}
	return out
}

// Pseudo is the snapshot of a version with none of its own: it only moves the pins.
func Pseudo() Snapshot { return Snapshot{} }

// pinStep moves every pin of the project to the version, and writes the CLI's tool pins when the version embeds them.
type pinStep struct {
	st            *state
	embeddedTools bool
}

// Apply writes a missing requirements file, edits each pin through the keys of its file, then locks the tools, even when no pin moved.
func (s pinStep) Apply(env Env) ([]string, error) {
	changed, err := restoreRequirements(env)
	if err != nil {
		return changed, err
	}
	s.st.Pending.Changed = unionOf(s.st.Pending.Changed, changed)
	pins, err := readPins(env.Root)
	if err != nil {
		return changed, err
	}
	moved, err := pins.apply(env.Version, env.Digests)
	changed = unionOf(changed, moved)
	if err != nil {
		return changed, err
	}
	s.st.Pending.Changed = unionOf(s.st.Pending.Changed, changed)
	if s.embeddedTools {
		written, err := useEmbeddedTools(env, s.st.Pending.Changed)
		changed = unionOf(changed, written)
		s.st.Pending.Changed = unionOf(s.st.Pending.Changed, written)
		if err != nil {
			return changed, err
		}
	}
	locked, err := lockProject(env, s.st)
	return append(changed, locked...), err
}

// restoreRequirements writes a missing requirements file from the starter, unless its path has a link or git ignores it.
func restoreRequirements(env Env) ([]string, error) {
	_, err := os.Lstat(filepath.Join(env.Root, filepath.FromSlash(ansibleFile)))
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if _, err := readLockFile(env.Root, ansibleFile); err != nil {
		return nil, err
	}
	if err := checkOutput(env.Root, ansibleFile, false, nil); err != nil {
		return nil, err
	}
	content, err := project.Requirements(project.Platform{Release: env.Version})
	if err != nil {
		return nil, err
	}
	written, err := AddFile{Path: ansibleFile, Content: string(content)}.Apply(env)
	if len(written) > 0 && err == nil {
		fmt.Fprintf(env.Out, "%s was missing: wrote it anew from the starter\n", ansibleFile)
	}
	return written, err
}

// lockFile is the file mise lock writes.
const lockFile = "mise.lock"

// Registered returns the CLI's own snapshots.
func Registered() Snapshots { return registered }

// dashboardTreeDir holds the dashboard tree v0.2.0 ships, at the paths under the project's dashboards/.
const dashboardTreeDir = "snapshots/v0.2.0/dashboard-tree"

//go:embed all:snapshots/v0.2.0/dashboard-tree
var dashboardTree embed.FS

// dashboardCapacityV001 is dashboards/hosts/capacity.json as v0.0.1 to v0.1.1 ship it in the platform repository.
//
//go:embed snapshots/v0.2.0/v0.0.1/dashboards/hosts/capacity.json
var dashboardCapacityV001 string

// dashboardSteps merges the hosts' capacity dashboard a project already has with v0.2.0's, then adds each file of the tree the project lacks.
func dashboardSteps() []Step {
	var adds []Step
	err := fs.WalkDir(dashboardTree, dashboardTreeDir, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		content, err := dashboardTree.ReadFile(name)
		adds = append(adds, AddFile{Path: path.Join("dashboards", strings.TrimPrefix(name, dashboardTreeDir+"/")), Content: string(content)})
		return err
	})
	if err != nil {
		panic(err)
	}
	capacity, err := dashboardTree.ReadFile(dashboardTreeDir + "/hosts/capacity.json")
	if err != nil {
		panic(err)
	}
	merge := Merge{Path: "dashboards/hosts/capacity.json", Theirs: string(capacity), Bases: map[string]string{"v0.0.1": dashboardCapacityV001}}
	return append([]Step{merge}, adds...)
}
