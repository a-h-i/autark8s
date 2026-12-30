// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import "testing"

func TestCheckNewHostRefusesTheNamesAnsibleTakesForSomethingElse(t *testing.T) {
	for name, want := range map[string]string{
		"all":       "no host is named all: it is an Ansible group, and a play for it would run on every host",
		"hosts":     "no host is named hosts: it is an Ansible group, and a play for it would run on every host",
		"localhost": "no host is named localhost: it is Ansible's name for the workstation, whose own tasks would run on this host",
	} {
		err := Host{Name: name, Address: "192.0.2.1"}.CheckNewHost(t.TempDir())
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
}

func TestANewClustersNameIsOneThePlatformsFilesCanHold(t *testing.T) {
	refused := map[string]string{"autark8s": "no cluster is named autark8s: kubernetes/autark8s/ is where Flux lays the platform's files"}
	for _, name := range []string{"true", "false", "null", "yes", "no", "on", "off", "y", "n"} {
		refused[name] = "no cluster is named " + name + ": YAML can read it as true, false or null, and the platform's files need it to be text"
	}
	for name, want := range refused {
		if err := checkNewClusterName(name); err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
	for _, name := range []string{"one", "nu"} {
		if err := checkNewClusterName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
