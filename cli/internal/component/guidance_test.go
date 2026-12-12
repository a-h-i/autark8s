// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import (
	"strings"
	"testing"
)

func TestGuidanceNamesEveryFileFromTheProjectRootAndLeavesNoPlaceholder(t *testing.T) {
	about := Project{Cluster: "ci", Clusters: []string{"ci", "prod"}}
	for _, c := range List() {
		g := c.Guidance(about)
		var texts []string
		texts = append(texts, g.Next)
		for _, s := range g.Secrets {
			texts = append(texts, s.File, s.Keys)
			if !strings.HasPrefix(s.File, "kubernetes/ci/") || strings.Contains(s.File, "kubernetes/ci/kubernetes/") {
				t.Errorf("%s: secret file %q is not the cluster's, from the project's root", c.Name, s.File)
			}
		}
		for _, ch := range g.Changes {
			texts = append(texts, ch.File)
			if !strings.HasPrefix(ch.File, "kubernetes/") {
				t.Errorf("%s: change file %q is not from the project's root", c.Name, ch.File)
			}
		}
		for _, text := range texts {
			if strings.Contains(text, "%") {
				t.Errorf("%s: %q still has a placeholder", c.Name, text)
			}
		}
	}
}

func TestGuidanceFillsInTheClusterAndTheTenants(t *testing.T) {
	c, _ := Find("app:lgtm")
	g := c.Guidance(Project{Cluster: "ci", Clusters: []string{"ci", "prod"}})
	found := false
	for _, s := range g.Secrets {
		if s.Name != "lgtm/alertmanager-slack" {
			continue
		}
		found = true
		if s.Keys != "ci hosts prod" {
			t.Errorf("the Slack secret's keys are %q, not the tenants", s.Keys)
		}
	}
	if !found {
		t.Errorf("no secret lgtm/alertmanager-slack in %+v", g.Secrets)
	}
}
