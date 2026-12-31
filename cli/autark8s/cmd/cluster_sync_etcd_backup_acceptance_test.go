// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"
)

// The acceptance tests of scenarios 2 to 6 and 8 to 10 of design/plans/etcd-snapshots/iterations/3-schedule-scenarios.md,
// as far as they show without a cluster. The alert of scenario 7 is in mise-tasks/tests/manage-clusters/etcd-snapshot-alert,
// and the Talos API's side of 8 and 10 in tofu/modules/talos-config/tests/etcd_backups.tftest.hcl.
// Whoever builds the iteration does not change this file.

const (
	backupTopology   = "topology/clusters/small.yaml"
	backupCredential = "kubernetes/small/etcd-backup/etcd-backup-s3.sops.yaml"
	backupNamespace  = "etcd-backup"
	backupSchedule   = `    schedule: "17 2 * * *"` + "\n"
	backupBucket     = "      bucket: small-etcd-snapshots\n"
	backupEndpoint   = "      endpoint: https://s3.region-1.example.com\n"
	backupSection    = "etcd:\n  backups:\n" + backupSchedule + "    s3:\n" + backupBucket + backupEndpoint + "      region: region-1\n"
)

// backupProject is a copy of the fixture project small, whose one admin's key is at hand.
type backupProject struct{ root, cli, tofuCalls string }

func newBackupProject(t *testing.T) backupProject {
	t.Helper()
	needTools(t)
	for _, name := range []string{"kustomize", "flux", "yq"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is not installed")
		}
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	p := backupProject{t.TempDir(), builtCLI(t), filepath.Join(t.TempDir(), "tofu")}
	if err := os.CopyFS(p.root, os.DirFS(filepath.Join(repo, "fixture-projects/small"))); err != nil {
		t.Fatal(err)
	}
	// A change of the admins finds the secrets with git.
	if out, err := exec.Command("git", "init", "-q", p.root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Setenv("SOPS_AGE_KEY_FILE", p.path("age.key"))
	t.Setenv("AUTARK8S_PLATFORM", filepath.Join(repo, "kubernetes"))
	// No test here reaches a cluster or its state.
	stubTool(t, "tofu", "#!/bin/sh\n[ \"$1\" = fmt ] && exit 0\necho \"$*\" >>'"+p.tofuCalls+"'\nexit 1\n")
	return p
}

// scheduledProject is a project with a credential and the section, in sync.
func scheduledProject(t *testing.T) backupProject {
	t.Helper()
	p := newBackupProject(t)
	p.makeCredential(t)
	p.state(t, backupSection)
	p.syncs(t)
	return p
}

func (p backupProject) path(rel string) string { return filepath.Join(p.root, rel) }

func (p backupProject) read(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(p.path(rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// state puts the section at the end of the topology file.
func (p backupProject) state(t *testing.T, section string) {
	t.Helper()
	writeFile(t, p.path(backupTopology), p.read(t, backupTopology)+section)
}

func (p backupProject) makeCredential(t *testing.T) {
	t.Helper()
	p.must(t, "secret", "new", "--k8s-secret", "etcd-backup/etcd-backup-s3", backupCredential, "access-key-id", "secret-access-key")
	for _, key := range []string{"access-key-id", "secret-access-key"} {
		if out, err := exec.Command("sops", "set", p.path(backupCredential), `["stringData"]["`+key+`"]`, `"throwaway"`).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

// does runs the built CLI on the project and returns what it printed.
func (p backupProject) does(t *testing.T, args ...string) (string, error) {
	t.Helper()
	command := exec.Command(p.cli, append([]string{"--project", p.root}, args...)...)
	command.Dir = p.root
	out, err := command.CombinedOutput()
	return string(out), err
}

func (p backupProject) must(t *testing.T, args ...string) string {
	t.Helper()
	out, err := p.does(t, args...)
	if err != nil {
		t.Fatalf("autark8s %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (p backupProject) syncs(t *testing.T) string {
	t.Helper()
	return p.must(t, "cluster", "sync", "small", "--files-only")
}

// checks runs `autark8s check`, but for the checks that need this repository around the project or the network.
func (p backupProject) checks(t *testing.T) (string, error) {
	t.Helper()
	return p.does(t, "check", "--skip", "tofu-validate", "--skip", "kustomize", "--skip", "helm-values-refs")
}

// syncRefuses holds that sync says what the patterns match, and writes nothing, whether or not it is to change the VMs too.
func (p backupProject) syncRefuses(t *testing.T, patterns ...string) {
	t.Helper()
	before := projectTree(t, p.root)
	for _, how := range []string{"--files-only", "--apply"} {
		out, err := p.does(t, "cluster", "sync", "small", how)
		if err == nil {
			t.Errorf("sync %s was not refused:\n%s", how, out)
		}
		names(t, out, patterns...)
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Errorf("sync %s wrote files before the refusal:\n%s", how, out)
		}
	}
	if raw, _ := os.ReadFile(p.tofuCalls); strings.Contains(string(raw), "apply") {
		t.Errorf("ran tofu before the refusal: %s", raw)
	}
}

// object is a Kubernetes object.
type object map[string]any

// field is the value at the path, or nil.
func field(value any, path ...string) any {
	if o, ok := value.(object); ok {
		value = map[string]any(o)
	}
	for _, key := range path {
		inner, _ := value.(map[string]any)
		value = inner[key]
	}
	return value
}

func text(value any, path ...string) string {
	s, _ := field(value, path...).(string)
	return s
}

func list(value any, path ...string) []any {
	l, _ := field(value, path...).([]any)
	return l
}

func (o object) is(apiGroup, kind string) bool {
	group, _, grouped := strings.Cut(text(o, "apiVersion"), "/")
	if !grouped {
		group = ""
	}
	return group == apiGroup && text(o, "kind") == kind
}

// clusterRuns is what Flux applies in the cluster: the objects of each Flux Kustomization by its name, and those of the
// cluster's entry point under "".
func (p backupProject) clusterRuns(t *testing.T) map[string][]object {
	t.Helper()
	tree := t.TempDir()
	for from, to := range map[string]string{p.path("kubernetes"): "kubernetes", os.Getenv("AUTARK8S_PLATFORM"): "kubernetes/autark8s"} {
		if err := os.CopyFS(filepath.Join(tree, to), os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	runs := map[string][]object{"": kustomizeBuild(t, tree, "kubernetes/small", nil)}
	for waiting := []string{""}; len(waiting) > 0; waiting = waiting[1:] {
		for _, o := range runs[waiting[0]] {
			name := text(o, "metadata", "name")
			if _, built := runs[name]; built || !o.is("kustomize.toolkit.fluxcd.io", "Kustomization") {
				continue
			}
			runs[name] = substituted(t, o, runs[""], kustomizeBuild(t, tree, text(o, "spec", "path"), o))
			waiting = append(waiting, name)
		}
	}
	return runs
}

// kustomizeBuild builds a folder of the tree, with the components, patches and namespace that the Flux Kustomization adds.
func kustomizeBuild(t *testing.T, tree, folder string, flux object) []object {
	t.Helper()
	dir := filepath.Join(tree, folder)
	file := filepath.Join(dir, "kustomization.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("Flux builds a folder that is not there: %v", err)
	}
	own := decodeObjects(t, raw)[0]
	for _, key := range []string{"components", "patches"} {
		if more := list(flux, "spec", key); more != nil {
			own[key] = append(list(own, key), more...)
		}
	}
	if namespace := text(flux, "spec", "targetNamespace"); namespace != "" {
		own["namespace"] = namespace
	}
	if raw, err = yaml.Marshal(own); err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, string(raw))
	return decodeObjects(t, piped(t, nil, nil, "kustomize", "build", dir))
}

// substituted replaces the variables as the Flux Kustomization's postBuild does, from the ConfigMaps of the cluster's entry point.
func substituted(t *testing.T, flux object, entry, built []object) []object {
	t.Helper()
	vars := map[string]string{}
	for _, source := range list(flux, "spec", "postBuild", "substituteFrom") {
		found := false
		for _, o := range entry {
			if o.is("", "ConfigMap") && text(o, "metadata", "name") == text(source, "name") {
				found = true
				data, _ := field(o, "data").(map[string]any)
				for key := range data {
					vars[key] = text(data, key)
				}
			}
		}
		if optional, _ := field(source, "optional").(bool); !found && !optional {
			t.Errorf("the Flux Kustomization %s waits for the ConfigMap %s, which nothing makes", text(flux, "metadata", "name"), text(source, "name"))
		}
	}
	inline, _ := field(flux, "spec", "postBuild", "substitute").(map[string]any)
	for key := range inline {
		vars[key] = text(inline, key)
	}
	if len(vars) == 0 {
		return built
	}
	var env []string
	for key, value := range vars {
		env = append(env, key+"="+value)
	}
	var out []object
	var docs bytes.Buffer
	for _, o := range built {
		if text(o, "metadata", "annotations", "kustomize.toolkit.fluxcd.io/substitute") == "disabled" {
			out = append(out, o)
			continue
		}
		raw, err := yaml.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		docs.WriteString("---\n" + string(raw))
	}
	return append(out, decodeObjects(t, piped(t, &docs, env, "flux", "envsubst", "--strict"))...)
}

// piped is what the tool prints. An empty env is this process's own.
func piped(t *testing.T, in io.Reader, env []string, name string, args ...string) []byte {
	t.Helper()
	var problem strings.Builder
	command := exec.Command(name, args...)
	command.Stdin, command.Env, command.Stderr = in, env, &problem
	out, err := command.Output()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, problem.String())
	}
	return out
}

func decodeObjects(t *testing.T, raw []byte) []object {
	t.Helper()
	var out []object
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var o map[string]any
		if err := decoder.Decode(&o); errors.Is(err, io.EOF) {
			return out
		} else if err != nil {
			t.Fatal(err)
		}
		if o != nil {
			out = append(out, o)
		}
	}
}

// ofBackup are the objects that belong to the scheduled snapshots, each as its kind and name.
func ofBackup(objects []object) []string {
	var found []string
	for _, o := range objects {
		if text(o, "metadata", "namespace") == backupNamespace || text(o, "metadata", "name") == backupNamespace ||
			o.is("talos.dev", "ServiceAccount") || slices.Contains(alertsOf(o), "EtcdSnapshotMissing") {
			found = append(found, text(o, "kind")+" "+text(o, "metadata", "name"))
		}
	}
	return found
}

// alertsOf are the names of the alerts in a PrometheusRule.
func alertsOf(o object) []string {
	var alerts []string
	for _, group := range list(o, "spec", "groups") {
		for _, rule := range list(group, "rules") {
			if alert := text(rule, "alert"); alert != "" {
				alerts = append(alerts, alert)
			}
		}
	}
	return alerts
}

// the is the one object of the kind that the cluster's backup has.
func the(t *testing.T, runs map[string][]object, apiGroup, kind string) object {
	t.Helper()
	var found []object
	for _, o := range runs[backupNamespace] {
		if o.is(apiGroup, kind) {
			found = append(found, o)
		}
	}
	if len(found) != 1 {
		t.Fatalf("the Flux Kustomization %s has %d objects of the kind %s, want 1", backupNamespace, len(found), kind)
	}
	return found[0]
}

func podOf(cronJob object) any {
	return field(cronJob, "spec", "jobTemplate", "spec", "template", "spec")
}

// opensWith are the age recipients the scheduled job encrypts to, sorted, as talos-backup reads them.
func (p backupProject) opensWith(t *testing.T) []string {
	t.Helper()
	runs := p.clusterRuns(t)
	configs := map[string]any{}
	for _, o := range runs[backupNamespace] {
		if o.is("", "ConfigMap") {
			configs[text(o, "metadata", "name")] = field(o, "data")
		}
	}
	env := map[string]string{}
	for _, container := range list(podOf(the(t, runs, "batch", "CronJob")), "containers") {
		for _, from := range list(container, "envFrom") {
			data, _ := configs[text(from, "configMapRef", "name")].(map[string]any)
			for key := range data {
				env[key] = text(data, key)
			}
		}
		for _, entry := range list(container, "env") {
			value := text(entry, "value")
			if ref := field(entry, "valueFrom", "configMapKeyRef"); ref != nil {
				value = text(configs[text(ref, "name")], text(ref, "key"))
			}
			env[text(entry, "name")] = value
		}
	}
	if off := env["DISABLE_ENCRYPTION"]; off != "" && off != "false" {
		t.Errorf("the job does not encrypt: DISABLE_ENCRYPTION is %s", off)
	}
	recipients := strings.Split(env["AGE_RECIPIENT_PUBLIC_KEY"], ",")
	slices.Sort(recipients)
	return recipients
}

func sorted(keys ...string) []string { return slices.Sorted(slices.Values(keys)) }

// fixtureAdmin is the age key of small's one admin.
func (p backupProject) fixtureAdmin(t *testing.T) string {
	t.Helper()
	var settings struct {
		Admins map[string]struct {
			AgeKey string `yaml:"age_key"`
		}
	}
	if err := yaml.Unmarshal([]byte(p.read(t, "autark8s.yaml")), &settings); err != nil {
		t.Fatal(err)
	}
	return settings.Admins["test-admin"].AgeKey
}

func postQuantumRecipient(t *testing.T) string {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id.Recipient().String()
}

// Scenario 2: every admin can open a snapshot, without recipients.
func TestEtcdBackupAcceptanceEachAdminsKeyOpensAScheduledSnapshot(t *testing.T) {
	p := newBackupProject(t)
	ada := testAgeRecipient(t)
	p.must(t, "admin", "add", "ada", "--age", ada)
	p.makeCredential(t)
	p.state(t, backupSection)
	p.syncs(t)
	if got, want := p.opensWith(t), sorted(p.fixtureAdmin(t), ada); !slices.Equal(got, want) {
		t.Errorf("a snapshot opens with %v, want the admins' %v", got, want)
	}
}

// Scenario 2: the stated recipients open it, and no admin does.
func TestEtcdBackupAcceptanceStatedRecipientsOpenAScheduledSnapshotAndNoOtherKey(t *testing.T) {
	p := newBackupProject(t)
	p.makeCredential(t)
	safe, vault := testAgeRecipient(t), testAgeRecipient(t)
	p.state(t, backupSection+"    recipients: ["+safe+", "+vault+"]\n")
	p.syncs(t)
	if got, want := p.opensWith(t), sorted(safe, vault); !slices.Equal(got, want) {
		t.Errorf("a snapshot opens with %v, want the stated %v", got, want)
	}
}

// Scenario 3: an admin leaves or joins.
func TestEtcdBackupAcceptanceTheCheckSaysThatSnapshotsGoToTheOldKeysUntilASync(t *testing.T) {
	p := scheduledProject(t)
	first, ada := p.fixtureAdmin(t), testAgeRecipient(t)
	for _, c := range []struct {
		change []string
		opens  []string
	}{
		{[]string{"admin", "add", "ada", "--age", ada}, sorted(first, ada)},
		{[]string{"admin", "remove", "ada"}, sorted(first)},
	} {
		if out, err := p.checks(t); err != nil {
			t.Fatalf("the check fails before %v: %v\n%s", c.change, err, out)
		}
		p.must(t, c.change...)
		out, err := p.checks(t)
		if err == nil {
			t.Errorf("the check passes after %v, though the job has the old keys", c.change)
		}
		names(t, out, "(?i)snapshot", "(?i)recipient|admin|age key|old key", "autark8s cluster sync small")
		p.syncs(t)
		if out, err := p.checks(t); err != nil {
			t.Errorf("the check fails after the sync: %v\n%s", err, out)
		}
		if got := p.opensWith(t); !slices.Equal(got, c.opens) {
			t.Errorf("after %v and a sync, a snapshot opens with %v, want %v", c.change, got, c.opens)
		}
	}
}

// Scenario 4: a schedule without its credential file.
func TestEtcdBackupAcceptanceSyncNamesAMissingCredentialAndHowToMakeIt(t *testing.T) {
	p := newBackupProject(t)
	p.state(t, backupSection)
	p.syncRefuses(t, `kubernetes/small/etcd-backup/etcd-backup-s3\.sops\.yaml`, "autark8s secret new", "access-key-id", "secret-access-key")
}

// Scenario 5: admins with both kinds of age key.
func TestEtcdBackupAcceptanceSyncSaysWhichAdminHasWhichKindOfKeyAndTheTwoWaysOn(t *testing.T) {
	p := newBackupProject(t)
	p.must(t, "admin", "add", "quinn", "--age", postQuantumRecipient(t))
	p.makeCredential(t)
	p.state(t, backupSection)
	p.syncRefuses(t, `(?is)post-quantum.{0,80}quinn|quinn.{0,80}post-quantum`, `(?is)classic.{0,80}test-admin|test-admin.{0,80}classic`, "recipients", `(?i)new (age )?key|age-keygen|admin add`)
}

// Scenario 5: the first way on, recipients of one kind.
func TestEtcdBackupAcceptanceRecipientsOfOneKindSettleAdminsWithBoth(t *testing.T) {
	p := newBackupProject(t)
	safe := postQuantumRecipient(t)
	p.must(t, "admin", "add", "quinn", "--age", postQuantumRecipient(t))
	p.makeCredential(t)
	p.state(t, backupSection+"    recipients: ["+safe+"]\n")
	p.syncs(t)
	if got := p.opensWith(t); !slices.Equal(got, []string{safe}) {
		t.Errorf("a snapshot opens with %v, want %s", got, safe)
	}
}

// Scenario 5: the job refuses both kinds, whoever stated them.
func TestEtcdBackupAcceptanceSyncRefusesStatedRecipientsOfBothKinds(t *testing.T) {
	p := newBackupProject(t)
	p.makeCredential(t)
	p.state(t, backupSection+"    recipients: ["+testAgeRecipient(t)+", "+postQuantumRecipient(t)+"]\n")
	p.syncRefuses(t, "(?i)post-quantum", "(?i)classic", "recipients")
}

// Scenario 6: settings that can't work.
func TestEtcdBackupAcceptanceCheckAndSyncRefuseASettingThatCannotWork(t *testing.T) {
	for name, c := range map[string]struct{ old, new, names string }{
		"a schedule of words":            {backupSchedule, "    schedule: every night\n", "schedule"},
		"a schedule with six fields":     {backupSchedule, `    schedule: "0 17 2 * * *"` + "\n", "schedule"},
		"a schedule at a 61st minute":    {backupSchedule, `    schedule: "61 2 * * *"` + "\n", "schedule"},
		"no schedule":                    {backupSchedule, "", "schedule"},
		"an endpoint that is not https":  {"https://s3", "http://s3", "endpoint"},
		"an endpoint without its scheme": {"https://s3", "s3", "endpoint"},
		"no bucket":                      {backupBucket, "", "bucket"},
		"an empty bucket":                {backupBucket, `      bucket: ""` + "\n", "bucket"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newBackupProject(t)
			p.makeCredential(t)
			p.state(t, strings.Replace(backupSection, c.old, c.new, 1))
			// The setting's own name in the message shows that the section is known, and what is wrong in it.
			reason := `etcd[./]backups[^\n]*` + c.names
			p.syncRefuses(t, reason)
			out, err := p.checks(t)
			if err == nil {
				t.Error("the check passes")
			}
			names(t, out, reason)
		})
	}
}

// Scenario 6: a cluster on which the job could never start.
func TestEtcdBackupAcceptanceSyncRefusesAClusterWithoutAWorkerThatTakesTheJob(t *testing.T) {
	p := newBackupProject(t)
	p.makeCredential(t)
	tainted := strings.Replace(p.read(t, backupTopology), "    role: worker\n", "    role: worker\n    taints: [{ key: dedicated, value: runners, effect: NoSchedule }]\n", 1)
	writeFile(t, p.path(backupTopology), tainted+backupSection)
	p.syncRefuses(t, "(?i)worker", "(?i)taint")
}

// Scenario 7: the alert is in the cluster that has a schedule.
func TestEtcdBackupAcceptanceTheAlertComesWithTheSchedule(t *testing.T) {
	runs := scheduledProject(t).clusterRuns(t)
	var alerts []string
	for _, o := range runs[backupNamespace] {
		alerts = append(alerts, alertsOf(o)...)
	}
	if !slices.Contains(alerts, "EtcdSnapshotMissing") {
		t.Errorf("the cluster has the alerts %v, want EtcdSnapshotMissing", alerts)
	}
}

// Scenario 8: a cluster without the section.
func TestEtcdBackupAcceptanceAClusterWithoutTheSectionStaysAsItIs(t *testing.T) {
	p := newBackupProject(t)
	before := projectTree(t, p.root)
	p.syncs(t)
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a sync changed the files of a cluster without etcd.backups")
	}
	for name, objects := range p.clusterRuns(t) {
		if found := ofBackup(objects); len(found) > 0 {
			t.Errorf("the Flux Kustomization %q has %v", name, found)
		}
	}
}

// Scenario 8, for the cluster's other parts: they neither hold the backup nor wait for it.
func TestEtcdBackupAcceptanceOnlyTheBackupWaitsForWhatItNeeds(t *testing.T) {
	runs := scheduledProject(t).clusterRuns(t)
	if len(ofBackup(runs[backupNamespace])) == 0 {
		t.Fatalf("the cluster has no Flux Kustomization %s with the backup in it", backupNamespace)
	}
	for name, objects := range runs {
		for _, o := range objects {
			isFlux := o.is("kustomize.toolkit.fluxcd.io", "Kustomization")
			if found := ofBackup([]object{o}); name != backupNamespace && !isFlux && len(found) > 0 {
				t.Errorf("the Flux Kustomization %q has %v", name, found)
			}
			for _, on := range list(o, "spec", "dependsOn") {
				if isFlux && text(on, "name") == backupNamespace {
					t.Errorf("the Flux Kustomization %s waits for the backup", text(o, "metadata", "name"))
				}
			}
		}
	}
}

// Scenario 9: the section is taken out.
func TestEtcdBackupAcceptanceTurningItOffLeavesOnlyTheCredential(t *testing.T) {
	p := newBackupProject(t)
	p.makeCredential(t)
	without, before := p.read(t, backupTopology), projectTree(t, p.root)
	p.state(t, backupSection)
	p.syncs(t)

	// Flux takes the job away with its Kustomization only when that one prunes.
	on := false
	for _, objects := range p.clusterRuns(t) {
		for _, o := range objects {
			if !o.is("kustomize.toolkit.fluxcd.io", "Kustomization") || text(o, "metadata", "name") != backupNamespace {
				continue
			}
			on = true
			policy := text(o, "spec", "deletionPolicy")
			if prunes, _ := field(o, "spec", "prune").(bool); policy == "Orphan" || !prunes && policy != "Delete" {
				t.Errorf("Flux leaves the job behind: prune is %v and deletionPolicy is %q", prunes, policy)
			}
		}
	}
	if !on {
		t.Fatalf("the cluster has no Flux Kustomization %s to turn off", backupNamespace)
	}

	writeFile(t, p.path(backupTopology), without)
	p.syncs(t)
	after := projectTree(t, p.root)
	for path := range after {
		if after[path] != before[path] {
			t.Errorf("%s is not as it was before the schedule", path)
		}
	}
	for path := range before {
		if _, there := after[path]; !there {
			t.Errorf("%s is gone", path)
		}
	}
	for name, objects := range p.clusterRuns(t) {
		if found := ofBackup(objects); len(found) > 0 {
			t.Errorf("the Flux Kustomization %q still has %v", name, found)
		}
	}
	if out, err := p.checks(t); err != nil {
		t.Errorf("the check fails on the credential file that stays: %v\n%s", err, out)
	}
}

// Scenario 10: the job's credential for the Talos API takes a snapshot, and no other namespace has one.
func TestEtcdBackupAcceptanceTheJobsTalosAccessTakesASnapshotAndNothingMore(t *testing.T) {
	runs := scheduledProject(t).clusterRuns(t)
	account := the(t, runs, "talos.dev", "ServiceAccount")
	if roles := list(account, "spec", "roles"); len(roles) != 1 || roles[0] != "os:etcd:backup" || text(account, "metadata", "namespace") != backupNamespace {
		t.Errorf("the Talos ServiceAccount in %q has the roles %v, want os:etcd:backup alone, in %s", text(account, "metadata", "namespace"), roles, backupNamespace)
	}
	for name, objects := range runs {
		for _, o := range objects {
			if name != backupNamespace && o.is("talos.dev", "ServiceAccount") {
				t.Errorf("the Flux Kustomization %q has a Talos ServiceAccount too", name)
			}
		}
	}
}

// Scenario 10: the job has no rights in the Kubernetes API, and reaches nothing of its node.
func TestEtcdBackupAcceptanceTheJobHasNoOtherWayIn(t *testing.T) {
	runs := scheduledProject(t).clusterRuns(t)
	pod := podOf(the(t, runs, "batch", "CronJob"))
	for _, key := range []string{"hostNetwork", "hostPID", "hostIPC"} {
		if on, _ := field(pod, key).(bool); on {
			t.Errorf("the job runs with %s", key)
		}
	}
	for _, volume := range list(pod, "volumes") {
		if field(volume, "hostPath") != nil {
			t.Errorf("the job mounts a folder of its node: %v", volume)
		}
	}
	for _, container := range append(list(pod, "containers"), list(pod, "initContainers")...) {
		if on, _ := field(container, "securityContext", "privileged").(bool); on {
			t.Errorf("the container %s is privileged", text(container, "name"))
		}
	}
	for name, objects := range runs {
		for _, o := range objects {
			for _, subject := range list(o, "subjects") {
				if text(subject, "namespace") == backupNamespace || strings.HasPrefix(text(subject, "name"), "system:serviceaccounts:"+backupNamespace) {
					t.Errorf("%s %s of the Flux Kustomization %q gives the job rights in the Kubernetes API", text(o, "kind"), text(o, "metadata", "name"), name)
				}
			}
		}
	}
}

// Scenario 10: Talos would merge a patch of the project's own into the job's access.
func TestEtcdBackupAcceptanceSyncRefusesAPatchThatOpensTheTalosAPIToo(t *testing.T) {
	for name, patch := range map[string]string{
		"the document":          "apiVersion: v1alpha1\nkind: KubeTalosAPIAccessConfig\nallowedRoles: [os:reader]\nallowedKubernetesNamespaces: [tools]\n",
		"the deprecated fields": "machine:\n  features:\n    kubernetesTalosAPIAccess:\n      enabled: true\n      allowedRoles: [os:reader]\n      allowedKubernetesNamespaces: [tools]\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := newBackupProject(t)
			p.makeCredential(t)
			writeFile(t, p.path("talos/small/patches/controlplane/tools.yaml"), patch)
			p.state(t, backupSection)
			p.syncRefuses(t, `talos/small/patches/controlplane/tools\.yaml`)
		})
	}
}
