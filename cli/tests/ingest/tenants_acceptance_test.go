// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"
	"go.yaml.in/yaml/v4"
)

// The acceptance tests of scenarios 1 to 9 and 12 of the ingest's tenants. Scenarios 10 and 11, the update, are in
// mise-tasks/tests/manage-projects/tenants-update-acceptance.
// They read what the ingest's cluster applies, not the names of the derived files.
// Whoever builds the iteration does not change this file.

const (
	lgtmOfMon    = "kubernetes/mon/apps/lgtm/"
	derivedOfMon = lgtmOfMon + "generated/"
	slackOfMon   = lgtmOfMon + "alertmanager-slack.sops.yaml"
	slackMount   = "slack_configs /etc/mimir/alertmanager-slack/"
	deadMans     = "webhook_configs /etc/mimir/alertmanager-dead-mans-switch/url"

	configOfMyOwn = "# Ask ada before you change where these go.\n" +
		"global:\n" +
		"  smtp_smarthost: mail.example.com:587\n" +
		"  smtp_from: alerts@example.com\n" +
		"route:\n" +
		"  receiver: mail\n" +
		"  repeat_interval: 6h\n" +
		"receivers:\n" +
		"  - name: mail\n" +
		"    email_configs:\n" +
		"      - to: oncall@example.com\n"
)

// hasLGTM adds LGTM to the cluster, the project's ingest, with every secret it needs but the Slack webhooks.
func (p ingestProject) hasLGTM(t *testing.T, cluster string) {
	t.Helper()
	p.must(t, "cluster", "component", "add", cluster, "app:lgtm")
	folder := "kubernetes/" + cluster + "/apps/lgtm/"
	for name, keys := range map[string][]string{
		"observability-s3":              {"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"},
		"grafana-oidc":                  {"client-secret"},
		"alertmanager-dead-mans-switch": {"url"},
		"ingest-htpasswd":               {".htpasswd"},
	} {
		file := folder + name + ".sops.yaml"
		if _, err := os.Stat(p.path(file)); err == nil {
			continue
		}
		p.must(t, append([]string{"secret", "new", "--k8s-secret", "lgtm/" + name, file}, keys...)...)
		for _, key := range keys {
			p.set(t, file, `["stringData"]["`+key+`"]`, "throwaway")
		}
	}
}

// hasSlack makes the Slack file of the cluster's LGTM with the keys; an empty value is a key still to fill.
func (p ingestProject) hasSlack(t *testing.T, cluster string, keys map[string]string) {
	t.Helper()
	file := "kubernetes/" + cluster + "/apps/lgtm/alertmanager-slack.sops.yaml"
	p.must(t, append([]string{"secret", "new", "--k8s-secret", "lgtm/alertmanager-slack", file}, slices.Sorted(maps.Keys(keys))...)...)
	for key, value := range keys {
		if value != "" {
			p.set(t, file, `["stringData"]["`+key+`"]`, value)
		}
	}
}

// newTenantsProject is a project whose ingest is its cluster mon, which runs LGTM and sends its own alerts and the hosts' to Slack.
// The clusters named silent send nothing.
func newTenantsProject(t *testing.T, clusters []string, silent ...string) ingestProject {
	t.Helper()
	if _, err := exec.LookPath("amtool"); err != nil {
		t.Skip("amtool is not installed")
	}
	p := newPasswordProject(t, clusters...)
	for _, cluster := range silent {
		p.edit(t, topology(cluster), func(c map[string]any) { c["telemetry"] = map[string]any{"signals": []any{}} })
	}
	p.hasIngest(t, map[string]any{"cluster": "mon"}, clusters...)
	p.hasLGTM(t, "mon")
	p.hasSlack(t, "mon", map[string]string{"mon": "https://hooks.example/mon", "hosts": "https://hooks.example/hosts"})
	p.must(t, "cluster", "sync", "mon", "--files-only")
	return p
}

// sendsByHand gives a silent cluster signals in its topology file, and syncs nothing.
func (p ingestProject) sendsByHand(t *testing.T, cluster string) {
	t.Helper()
	p.edit(t, topology(cluster), func(c map[string]any) {
		c["telemetry"] = map[string]any{"signals": []any{"metrics", "logs", "audit"}}
	})
}

// stack is what the ingest's cluster applies about its tenants.
type stack struct {
	// configs are the tenants' Alertmanager configs as text, by tenant.
	configs map[string]string
	// clusters are the tenants Grafana queries.
	clusters []string
	// alerts and rules are the tenants Grafana has a data source of alerts and of rules for, each with the tenant it asks for.
	alerts, rules map[string]string
	// secrets are the names of the Secrets.
	secrets []string
}

// builtLGTM builds the cluster's LGTM as Flux does, with the platform's files beside those of the project's folder kubernetes/.
func builtLGTM(t *testing.T, kubernetes, cluster string) []byte {
	t.Helper()
	tree := t.TempDir()
	if err := os.CopyFS(filepath.Join(tree, "kubernetes"), os.DirFS(kubernetes)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.Getenv("AUTARK8S_PLATFORM"), filepath.Join(tree, "kubernetes/autark8s")); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("kustomize", "build", filepath.Join(tree, "kubernetes", cluster, "apps/lgtm"))
	var problem strings.Builder
	build.Stderr = &problem
	out, err := build.Output()
	if err != nil {
		t.Fatalf("the LGTM of %s does not build: %v\n%s", cluster, err, strings.ReplaceAll(problem.String(), tree, "."))
	}
	return out
}

// stackOf is what the cluster applies about its tenants.
func (p ingestProject) stackOf(t *testing.T, cluster string) stack {
	t.Helper()
	out := builtLGTM(t, p.path("kubernetes"), cluster)
	s := stack{configs: map[string]string{}, alerts: map[string]string{}, rules: map[string]string{}}
	decoder := yaml.NewDecoder(strings.NewReader(string(out)))
	for {
		var object struct {
			Kind     string
			Metadata struct {
				Name   string
				Labels map[string]string
			}
			Data map[string]string
			Spec struct {
				Values struct {
					Env         map[string]any
					Datasources map[string]struct {
						Datasources []struct {
							UID            string            `yaml:"uid"`
							SecureJSONData map[string]string `yaml:"secureJsonData"`
						}
					}
				}
			}
		}
		if err := decoder.Decode(&object); err == io.EOF {
			break
		} else if err != nil {
			// Other releases' values have another shape under the same keys.
			if _, partial := err.(*yaml.LoadErrors); !partial {
				t.Fatal(err)
			}
		}
		switch {
		case object.Kind == "Secret":
			s.secrets = append(s.secrets, object.Metadata.Name)
		case object.Kind == "ConfigMap" && object.Metadata.Labels["autark8s.org/alertmanager-config"] == "true":
			for file, config := range object.Data {
				s.configs[strings.TrimSuffix(file, ".yaml")] = config
			}
		case object.Kind == "HelmRelease" && object.Metadata.Name == "grafana":
			list, _ := object.Spec.Values.Env["OBSERVABILITY_CLUSTER_TENANTS"].(string)
			s.clusters = slices.Sorted(slices.Values(strings.Split(list, "|")))
			for _, file := range object.Spec.Values.Datasources {
				for _, source := range file.Datasources {
					asks := source.SecureJSONData["httpHeaderValue1"]
					if tenant, ok := strings.CutPrefix(source.UID, "alertmanager-"); ok {
						s.alerts[tenant] = asks
					} else if tenant, ok := strings.CutPrefix(source.UID, "mimir-rules-"); ok {
						s.rules[tenant] = asks
					}
				}
			}
		}
	}
	return s
}

// knows holds that the ingest mon knows these clusters and the hosts, and no other tenant: each has a config and its alerts in
// Grafana, and each cluster its data and its rules.
func (p ingestProject) knows(t *testing.T, clusters ...string) stack {
	t.Helper()
	s := p.stackOf(t, "mon")
	slices.Sort(clusters)
	itself := func(tenants []string) map[string]string {
		out := map[string]string{}
		for _, tenant := range tenants {
			out[tenant] = tenant
		}
		return out
	}
	tenants := slices.Sorted(slices.Values(append([]string{"hosts"}, clusters...)))
	if got := slices.Sorted(maps.Keys(s.configs)); !slices.Equal(got, tenants) {
		t.Errorf("the tenants with an Alertmanager config are %v, want %v", got, tenants)
	}
	if !slices.Equal(s.clusters, clusters) {
		t.Errorf("Grafana queries the clusters %v, want %v", s.clusters, clusters)
	}
	if want := itself(tenants); !maps.Equal(s.alerts, want) {
		t.Errorf("Grafana has the alerts of %v, want %v", s.alerts, want)
	}
	if want := itself(clusters); !maps.Equal(s.rules, want) {
		t.Errorf("Grafana has the rules of %v, want %v", s.rules, want)
	}
	return s
}

// sends is where an alert with the labels goes in the tenant's config, each as its kind and its address; none is nowhere.
func (s stack) sends(t *testing.T, tenant string, labels ...string) []string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, file, s.configs[tenant])
	out, err := exec.Command("amtool", append([]string{"config", "routes", "test", "--config.file=" + file}, labels...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("Alertmanager does not take the config of %s: %v\n%s\n%s", tenant, err, out, s.configs[tenant])
	}
	var config struct {
		Receivers []map[string]any
	}
	if err := yaml.Unmarshal([]byte(s.configs[tenant]), &config); err != nil {
		t.Fatal(err)
	}
	var to []string
	for _, name := range strings.FieldsFunc(string(out), func(r rune) bool { return r == ',' || r == '\n' }) {
		for _, receiver := range config.Receivers {
			if receiver["name"] != strings.TrimSpace(name) {
				continue
			}
			for kind, targets := range receiver {
				list, _ := targets.([]any)
				for _, target := range list {
					address := ""
					for _, key := range []string{"api_url_file", "url_file", "to"} {
						if at, ok := target.(map[string]any)[key].(string); ok {
							address = " " + at
						}
					}
					to = append(to, kind+address)
				}
			}
		}
	}
	slices.Sort(to)
	return to
}

// goes holds where the tenant's alerts go, a warning as a critical one; nowhere is no address.
func (s stack) goes(t *testing.T, tenant string, want ...string) {
	t.Helper()
	for _, severity := range []string{"warning", "critical"} {
		if got := s.sends(t, tenant, "alertname=Any", "severity="+severity); !slices.Equal(got, want) {
			t.Errorf("a %s alert of %s goes to %v, want %v", severity, tenant, got, want)
		}
	}
}

// sameConfigs holds that these tenants have the config they had.
func (s stack) sameConfigs(t *testing.T, before stack, tenants ...string) {
	t.Helper()
	for _, tenant := range tenants {
		if s.configs[tenant] != before.configs[tenant] {
			t.Errorf("the config of %s is another than before:\n%s", tenant, s.configs[tenant])
		}
	}
}

// filesOfMon are the files in the folder of mon's LGTM: the derived ones, and a person's own but for the list of passwords.
func (p ingestProject) filesOfMon(t *testing.T) (derived, own map[string]string) {
	t.Helper()
	derived, own = map[string]string{}, map[string]string{}
	for path, text := range projectTree(t, p.path(lgtmOfMon)) {
		rel, err := filepath.Rel(p.root, path)
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			continue
		}
		if strings.HasPrefix(rel, derivedOfMon) {
			derived[rel] = text
		} else if rel != ingestList {
			own[rel] = text
		}
	}
	return derived, own
}

// isBehind holds that `autark8s check` fails on what the pattern says, and names a sync that brings it in line.
func (p ingestProject) isBehind(t *testing.T, pattern string) {
	t.Helper()
	out, err := p.check()
	if err == nil {
		t.Errorf("autark8s check passes while the derived folder is behind")
		return
	}
	names(t, out, pattern, `autark8s cluster sync \w+`)
}

// Scenario 1: a cluster added later is known to the ingest without an edit there.
func TestTenantsAcceptanceAClusterAddedLater(t *testing.T) {
	isAdded := func(t *testing.T, p ingestProject, args ...string) {
		t.Helper()
		before := p.knows(t, "mon")
		derived, own := p.filesOfMon(t)
		out := p.must(t, args...)
		p.knows(t, "mon", "ci").sameConfigs(t, before, "mon", "hosts")
		derivedNow, ownNow := p.filesOfMon(t)
		if !maps.Equal(own, ownNow) {
			t.Error("a file of mine in the ingest's folder is not as it was")
		}
		for file, text := range derivedNow {
			if derived[file] != text {
				names(t, out, `(?m)^\s*(created|changed) `+regexp.QuoteMeta(file)+`\b`)
			}
		}
		p.unchanged(t, func() { p.must(t, "cluster", "sync", "mon", "--files-only") })
	}
	t.Run("cluster add", func(t *testing.T) {
		p := newTenantsProject(t, []string{"mon"})
		isAdded(t, p, ingestClusterArgs("ci")...)
	})
	project := newTenantsProject(t, []string{"mon", "ci"}, "ci")
	for name, c := range map[string]struct {
		byHand bool
		args   []string
	}{
		"cluster signal add":              {false, []string{"cluster", "signal", "add", "ci", "metrics", "--apply"}},
		"cluster sync of the cluster":     {true, []string{"cluster", "sync", "ci", "--files-only"}},
		"cluster sync of the ingest's":    {true, []string{"cluster", "sync", "mon", "--files-only"}},
		"observability set, stated again": {true, []string{"observability", "set", "--cluster", "mon", "--apply"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			if c.byHand {
				p.sendsByHand(t, "ci")
			}
			isAdded(t, p, c.args...)
		})
	}
}

// Scenario 2: LGTM may come last, and until then its cluster runs no Alloy.
func TestTenantsAcceptanceLGTMComesLast(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "ci")
	names(t, p.must(t, "cluster", "sync", "mon", "--files-only"), `(?i)\balloy\b`, addLGTMToMon)
	p.runs(t, "mon", noAlloy)
	p.runs(t, "ci", remoteAlloy)

	p.hasLGTM(t, "mon")
	p.runs(t, "mon", localAlloy)
	if password := p.passwordOf(t, "mon"); password != "" {
		t.Error("the ingest's own cluster has a password")
	}
	p.knows(t, "mon", "ci")
	p.passesCheck(t)
}

// Scenario 3: a tenant without a destination has a config that sends nowhere.
func TestTenantsAcceptanceNoDestination(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon", "ci")
	p.hasLGTM(t, "mon")
	p.must(t, "cluster", "sync", "mon", "--files-only")
	s := p.knows(t, "mon", "ci")
	for _, tenant := range []string{"mon", "ci", "hosts"} {
		s.goes(t, tenant)
	}
	if got := s.sends(t, "mon", "alertname=Watchdog"); !slices.Equal(got, []string{deadMans}) {
		t.Errorf("Watchdog of the ingest's own tenant goes to %v, want %v", got, deadMans)
	}
	p.passesCheck(t)
}

// Scenario 4: a tenant sends to Slack once its key is filled.
func TestTenantsAcceptanceSlack(t *testing.T) {
	p := newPasswordProject(t, "mon", "ci")
	p.hasIngest(t, map[string]any{"cluster": "mon"}, "mon", "ci")
	p.hasLGTM(t, "mon")
	p.hasSlack(t, "mon", map[string]string{"ci": "https://hooks.example/ci", "hosts": "", "cl": "https://hooks.example/cl"})
	out := p.must(t, "cluster", "sync", "mon", "--files-only")
	names(t, out, `(?i)\bhosts\b.*slack|slack.*\bhosts\b`, `(?i)\bcl\b.*slack|slack.*\bcl\b`)

	s := p.knows(t, "mon", "ci")
	if !slices.Contains(s.secrets, "alertmanager-slack") {
		t.Error("the ingest's cluster does not apply the Slack file")
	}
	var got, today any
	if err := yaml.Unmarshal([]byte(s.configs["ci"]), &got); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(slackConfigOfCI), &today); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, today) {
		t.Errorf("ci does not send to Slack as a tenant does today, but with:\n%s", s.configs["ci"])
	}
	s.goes(t, "hosts")
	s.goes(t, "mon")

	p.set(t, slackOfMon, `["stringData"]["hosts"]`, "https://hooks.example/hosts")
	p.isBehind(t, regexp.QuoteMeta(derivedOfMon))
	p.must(t, "cluster", "sync", "mon", "--files-only")
	s = p.knows(t, "mon", "ci")
	s.goes(t, "ci", slackMount+"ci")
	s.goes(t, "hosts", slackMount+"hosts")
	p.passesCheck(t)

	if err := os.Remove(p.path(slackOfMon)); err != nil {
		t.Fatal(err)
	}
	p.must(t, "cluster", "sync", "mon", "--files-only")
	s = p.knows(t, "mon", "ci")
	s.goes(t, "ci")
	s.goes(t, "hosts")
}

// slackConfigOfCI is what LGTM's starter wrote for a tenant ci before its config was derived.
const slackConfigOfCI = "\n" +
	"route:\n" +
	"  receiver: slack\n" +
	"  group_by: [alertname, namespace]\n" +
	"  repeat_interval: 24h\n" +
	"  routes:\n" +
	"    - matchers: ['severity=\"critical\"']\n" +
	"      repeat_interval: 30m\n" +
	"receivers:\n" +
	"  - name: slack\n" +
	"    slack_configs:\n" +
	"      - api_url_file: /etc/mimir/alertmanager-slack/ci\n" +
	"        send_resolved: true\n" +
	"        title: '[ci] {{ template \"slack.default.title\" . }}'\n" +
	"        text: |-\n" +
	"          {{ range .Alerts -}}\n" +
	"          {{ with .Annotations.summary }}*{{ . }}*{{ \"\\n\" }}{{ end -}}\n" +
	"          {{ with .Annotations.description }}{{ . }}{{ \"\\n\" }}{{ end -}}\n" +
	"          {{ with .Annotations.runbook_url }}<{{ . }}|Runbook>{{ \"\\n\" }}{{ end -}}\n" +
	"          {{ end }}\n"

// Scenario 5: a config of its own wins over the derived one.
func TestTenantsAcceptanceAConfigOfItsOwn(t *testing.T) {
	const mine = lgtmOfMon + "alertmanager/ci.yaml"
	p := newTenantsProject(t, []string{"mon", "ci"})
	p.set(t, slackOfMon, `["stringData"]["ci"]`, "https://hooks.example/ci")
	usesMine := func(text string) {
		t.Helper()
		for _, args := range [][]string{
			{"cluster", "sync", "ci", "--files-only"},
			{"cluster", "sync", "mon", "--files-only"},
			{"observability", "set", "--cluster", "mon", "--apply"},
		} {
			p.must(t, args...)
		}
		s := p.knows(t, "mon", "ci")
		if s.configs["ci"] != text {
			t.Errorf("the ingest does not use my config of ci as I wrote it, but:\n%s", s.configs["ci"])
		}
		s.goes(t, "ci", "email_configs oncall@example.com")
		if p.text(t, mine) != text {
			t.Error("a command changed my config of ci")
		}
	}
	writeFile(t, p.path(mine), configOfMyOwn)
	usesMine(configOfMyOwn)
	p.passesCheck(t)

	edited := strings.Replace(configOfMyOwn, "6h", "3h", 1)
	writeFile(t, p.path(mine), edited)
	p.isBehind(t, regexp.QuoteMeta(derivedOfMon))
	usesMine(edited)

	if err := os.Remove(p.path(mine)); err != nil {
		t.Fatal(err)
	}
	p.must(t, "cluster", "sync", "ci", "--files-only")
	p.knows(t, "mon", "ci").goes(t, "ci", slackMount+"ci")
	p.passesCheck(t)
}

// Scenario 6: a writer from another project is a tenant through its config.
func TestTenantsAcceptanceAWriterOfAnotherProject(t *testing.T) {
	p := newTenantsProject(t, []string{"mon", "ci"})
	before := p.knows(t, "mon", "ci")
	writeFile(t, p.path(lgtmOfMon+"alertmanager/partner.yaml"), configOfMyOwn)
	p.must(t, "cluster", "sync", "ci", "--files-only")
	s := p.knows(t, "mon", "ci", "partner")
	s.goes(t, "partner", "email_configs oncall@example.com")
	s.sameConfigs(t, before, "mon", "ci", "hosts")
	p.passesCheck(t)
}

// removes takes the cluster's files out of the project by hand, and returns what puts them back.
func (p ingestProject) removes(t *testing.T, cluster string) (back func()) {
	t.Helper()
	saved := p.copied(t)
	files := []string{topology(cluster), "kubernetes/" + cluster, "tofu/clusters/" + cluster, "talos/" + cluster}
	for _, file := range files {
		if err := os.RemoveAll(p.path(file)); err != nil {
			t.Fatal(err)
		}
	}
	p.edit(t, "autark8s.yaml", func(s map[string]any) { delete(s["clusters"].(map[string]any), cluster) })
	return func() {
		t.Helper()
		for _, file := range []string{topology(cluster), "autark8s.yaml"} {
			writeFile(t, p.path(file), saved.text(t, file))
		}
		for _, folder := range files[1:] {
			if err := os.CopyFS(p.path(folder), os.DirFS(saved.path(folder))); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Scenario 7: a cluster that is removed or stops sending leaves the lists.
func TestTenantsAcceptanceAClusterThatGoes(t *testing.T) {
	project := newTenantsProject(t, []string{"mon", "ci", "prod"})
	syncProd := []string{"cluster", "sync", "prod", "--files-only"}
	for name, c := range map[string]struct {
		removed       bool
		leaves, again []string
	}{
		"its last signal is taken out": {
			false,
			[]string{"cluster", "signal", "remove", "ci", "metrics", "logs", "audit", "--apply"},
			[]string{"cluster", "signal", "add", "ci", "metrics", "logs", "audit", "--apply"},
		},
		"its files are removed, and another cluster is synced": {true, syncProd, syncProd},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			before := p.knows(t, "mon", "ci", "prod")
			derived, _ := p.filesOfMon(t)
			back := func() {}
			if c.removed {
				back = p.removes(t, "ci")
			}
			out := p.must(t, c.leaves...)
			p.knows(t, "mon", "prod").sameConfigs(t, before, "mon", "prod", "hosts")
			names(t, out, `(?i)\bci\b.*\brules?\b|\brules?\b.*\bci\b`, `(?i)\b(data|telemetry|metrics)\b.*\b(stays?|stored|kept|keeps?|remains?|stores?)\b|\b(stays?|stored|kept|keeps?|remains?)\b.*\b(data|telemetry|metrics)\b`)

			back()
			p.must(t, c.again...)
			p.knows(t, "mon", "ci", "prod").sameConfigs(t, before, "ci")
			if now, _ := p.filesOfMon(t); !maps.Equal(derived, now) {
				t.Error("the derived folder is not as it was before the cluster left")
			}
		})
	}
	t.Run("one that is removed and has a config of its own stays until that goes", func(t *testing.T) {
		p := project.copied(t)
		mine := p.path(lgtmOfMon + "alertmanager/ci.yaml")
		writeFile(t, mine, configOfMyOwn)
		p.removes(t, "ci")
		p.must(t, syncProd...)
		p.knows(t, "mon", "ci", "prod").goes(t, "ci", "email_configs oncall@example.com")
		if err := os.Remove(mine); err != nil {
			t.Fatal(err)
		}
		p.must(t, syncProd...)
		p.knows(t, "mon", "prod")
	})
}

// Scenario 8: a run that only shows changes writes nothing, and no run needs an admin's key.
func TestTenantsAcceptanceNoKeyAndNoWrite(t *testing.T) {
	project := newTenantsProject(t, []string{"mon", "ci"}, "ci")
	project.knows(t, "mon")
	project.set(t, slackOfMon, `["stringData"]["ci"]`, "https://hooks.example/ci")
	project.set(t, slackOfMon, `["stringData"]["hosts"]`, "")
	project.sendsByHand(t, "ci")
	for how, in := range map[string]func() io.Reader{"a no": saysNo, "no terminal and no --apply": noTerminal} {
		t.Run(how, func(t *testing.T) {
			project.unchanged(t, func() {
				out, err := project.says(t, in(), "cluster", "sync", "ci")
				if err != nil {
					t.Fatal(out)
				}
				names(t, out, `(?m)^\s*would (create|change) `+regexp.QuoteMeta(derivedOfMon))
			})
		})
	}
	t.Run("without an admin's key", func(t *testing.T) {
		p := project.copied(t)
		stranger, err := age.GenerateX25519Identity()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("SOPS_AGE_KEY", stranger.String())
		p.must(t, "cluster", "sync", "ci", "--files-only")
		s := p.knows(t, "mon", "ci")
		s.goes(t, "ci", slackMount+"ci")
		s.goes(t, "mon", slackMount+"mon")
		s.goes(t, "hosts")
	})
}

// Scenario 9: without an ingest of its own, a project gets no derived tenants.
func TestTenantsAcceptanceNoIngestOfItsOwn(t *testing.T) {
	project := newPasswordProject(t, "mon", "ci")
	project.hasCredential(t, "ci", "ci", ciByHand)
	for name, c := range map[string]struct {
		ingest map[string]any
		ci     []string
	}{
		"an ingest outside": {map[string]any{"url": ingestOutside}, remoteAlloy},
		"none":              {nil, noAlloy},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			if c.ingest != nil {
				p.hasIngest(t, c.ingest)
			}
			for _, cluster := range []string{"mon", "ci"} {
				p.must(t, "cluster", "sync", cluster, "--files-only")
				if _, err := os.Stat(p.path("kubernetes/" + cluster + "/apps/lgtm")); !os.IsNotExist(err) {
					t.Errorf("%s has a folder of LGTM: %v", cluster, err)
				}
			}
			p.runs(t, "mon", noAlloy)
			p.runs(t, "ci", c.ci)
			p.passesCheck(t)
		})
	}
	t.Run("the ingest moves away from a cluster that runs LGTM", func(t *testing.T) {
		p := newTenantsProject(t, []string{"mon", "ci"})
		before := p.knows(t, "mon", "ci")
		derived, _ := p.filesOfMon(t)
		if len(derived) == 0 {
			t.Fatal("the ingest's cluster has no derived folder")
		}
		p.must(t, "observability", "set", "--cluster", "ci", "--apply")
		p.must(t, "cluster", "signal", "remove", "ci", "audit", "--apply")
		for _, cluster := range []string{"mon", "ci"} {
			p.must(t, "cluster", "sync", cluster, "--files-only")
		}
		if now, _ := p.filesOfMon(t); !maps.Equal(derived, now) {
			t.Error("the derived folder of the old ingest is not as it was last written")
		}
		p.knows(t, "mon", "ci").sameConfigs(t, before, "mon", "ci", "hosts")
	})
}

// Scenario 12: a project that has not run the update is pointed to it.
func TestTenantsAcceptanceAProjectThatHasNotMoved(t *testing.T) {
	const lgtm = "kubernetes/observability/apps/lgtm"
	project := newPasswordProject(t, "observability", "ci")
	project.hasIngest(t, map[string]any{"cluster": "observability"})
	project.hasLGTM(t, "observability")
	project.hasSlack(t, "observability", map[string]string{"ci": "a", "hosts": "a", "observability": "a", "obs": "a"})
	project.must(t, "cluster", "sync", "ci", "--files-only")
	project.must(t, "cluster", "sync", "observability", "--files-only")
	// The lists as v0.2 wrote them, in place of the derived ones.
	if err := os.RemoveAll(project.path(lgtm + "/generated")); err != nil {
		t.Fatal(err)
	}
	const v02 = "../../../tests/scripts/fixtures/lgtm-v0.2/observability/"
	for _, file := range []string{
		"kustomization.yaml", "grafana-patch.yaml", "alertmanager/ci.yaml", "alertmanager/hosts.yaml", "alertmanager/obs.yaml", "alertmanager/observability.yaml",
	} {
		raw, err := os.ReadFile(v02 + file)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, project.path(lgtm+"/"+file), string(raw))
	}
	project.stackOf(t, "observability")

	for _, args := range [][]string{
		{"check"},
		{"cluster", "sync", "ci"},
		{"cluster", "sync", "ci", "--files-only"},
		{"cluster", "sync", "observability", "--files-only"},
		{"cluster", "signal", "add", "ci", "traces", "--apply"},
		ingestClusterArgs("later"),
	} {
		t.Run(strings.Join(args[:min(len(args), 4)], " "), func(t *testing.T) {
			p := project.copied(t)
			p.unchanged(t, func() {
				out, err := "", error(nil)
				if args[0] == "check" {
					out, err = p.check()
				} else {
					out, err = p.says(t, noTerminal(), args...)
				}
				if err == nil {
					t.Fatalf("a project that keeps its tenants' lists by hand is not refused:\n%s", out)
				}
				names(t, out, `autark8s update`, `apps/lgtm`)
			})
		})
	}
}
