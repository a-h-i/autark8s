// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"reflect"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/trustroots/trustrootstest"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

func TestWhatTheSettingsStateForTheHosts(t *testing.T) {
	root := settingsProject(t, "admins: {grace: {ssh_key: "+sshKey(1)+"}, bob: {}, ada: {ssh_key: "+sshKey(2)+"}}\n"+
		"dns: {infra: {zone: example.org}, default: {host: {primary: 192.0.2.8, secondary: 192.0.2.9}}}\n"+
		"observability: {ingest: {cluster: lgtm}}\n")
	_, s := openSettings(t, root)
	got, err := s.ForHosts()
	if err != nil {
		t.Fatal(err)
	}
	want := HostSettings{
		SSHKeys:       []string{sshKey(1) + " grace", sshKey(2) + " ada"},
		Resolvers:     []string{"192.0.2.8", "192.0.2.9"},
		Ingest:        project.Ingest{Cluster: "lgtm"},
		IngestAddress: "https://lgtm.example.org",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestTheHostsOfAProjectThatHasNotMovedAreRefusedAndPointedToTheUpdate(t *testing.T) {
	for _, section := range []string{
		"{base_remote_url: https://old.example.org}",
		"{base_remote_url: }",
		"{base_remote_url: https://old.example.org, ingest: {cluster: lgtm}}",
	} {
		_, s := openSettings(t, settingsProject(t, "observability: "+section+"\n"))
		_, err := s.ForHosts()
		refused(t, err, "observability.base_remote_url")
		refused(t, err, "run `autark8s update`")
	}
}

func TestAFaultInWhatTheHostsUseOfTheSettingsIsRefused(t *testing.T) {
	for text, says := range map[string]string{
		"regoin: x\n":                                         "regoin",
		"admins: {ada: {ssh_key: 17}}\n":                      "/admins/ada/ssh_key",
		"dns: {default: {host: {primary: 192.0.2.1}}}\n":      "secondary",
		"observability: {retention: {hosts: {logs: soon}}}\n": "/observability/retention",
		"trust: {roots: [trust/gone.pem]}\n":                  "trust/gone.pem",
	} {
		_, s := openSettings(t, settingsProject(t, text))
		_, err := s.ForHosts()
		refused(t, err, says)
	}
}

func TestAFaultTheHostsDoNotUseIsAWarning(t *testing.T) {
	p, s := openSettings(t, settingsProject(t, "clusters: {blue: {age_key: 17}}\n"))
	if _, err := s.ForHosts(); err != nil {
		t.Fatal(err)
	}
	if got := p.Elsewhere(); !strings.Contains(got, project.File) {
		t.Errorf("warning %q", got)
	}
}

func TestAddClusterRefusesATrustRootThatChangedSinceItWasRead(t *testing.T) {
	root := addable(t)
	const file = "trust/ca.pem"
	writeFile(t, root, file, trustrootstest.Certificate(t, "root"))
	changeSettings(t, root, func(settings *yamledit.Node) { settings.Set([]string{file}, "trust", "roots") })
	spec := newCluster("ci", bucketA)
	spec.Kubernetes.Digest = ""
	_, err := addWith(t, root, spec, editingVerifier{root + "/" + file, "changed"}, entailsNothing)
	refused(t, err, file+" changed during operation")
}
