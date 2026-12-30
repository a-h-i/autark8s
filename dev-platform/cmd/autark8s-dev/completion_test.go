// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// namesEngine holds a little of everything in the namespaces dev and other, with names a shell would evaluate among them.
func namesEngine(t *testing.T) *[]sent {
	t.Helper()
	servers := []protocol.Server{
		{ID: "srv-9e83", ServerOrder: protocol.ServerOrder{Namespace: "dev", Name: "host-1"}, VM: protocol.VMRunning},
		{ID: "srv-0001", ServerOrder: protocol.ServerOrder{Namespace: "other", Name: "$(id)"}, VM: protocol.VMStopped},
		{ID: "srv-$(id)", ServerOrder: protocol.ServerOrder{Namespace: "dev"}},
	}
	return fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		of := r.URL.Query().Get("namespace")
		listed := slices.DeleteFunc(slices.Clone(servers), func(s protocol.Server) bool { return of != "" && s.Namespace != of })
		vswitch := protocol.ProviderVSwitch{ID: "vsw-91c2", ProviderVSwitchSpec: protocol.ProviderVSwitchSpec{Namespace: "dev", Name: "private", VLAN: 100}, Servers: []string{"srv-9e83"}}
		answers := map[string]any{
			"/v1/namespaces":                      protocol.NamespaceList{Namespaces: []protocol.Namespace{{Name: "dev"}, {Name: "other"}, {Name: "a;id"}, {Name: "`id`"}}},
			"/v1/servers":                         protocol.ServerList{Servers: listed},
			"/v1/vswitches":                       protocol.ProviderVSwitchList{VSwitches: []protocol.ProviderVSwitch{vswitch}},
			"/v1/vswitches/vsw-91c2":              vswitch,
			"/v1/namespaces/dev/zones":            protocol.ZoneList{Zones: []string{"dev.internal", "lab.dev.internal"}},
			"/v1/namespaces/dev/repositories":     protocol.RepositoryList{Repositories: []protocol.Repository{{Name: "app"}, {Name: "a b"}, {Name: "good\tbad\x1b[31m"}}},
			"/v1/namespaces/dev/git-keys":         protocol.GitKeyList{Keys: []protocol.GitKey{{Name: "laptop"}}},
			"/v1/namespaces/dev/buckets":          protocol.BucketList{Buckets: []protocol.Bucket{{Name: "state"}}},
			"/v1/namespaces/dev/records":          protocol.RecordList{Records: []protocol.Record{{Name: "api.dev.internal", Address: "198.51.100.2"}, {Name: "api.dev.internal", Address: "198.51.100.3"}, {Name: "*.apps.dev.internal", Address: "198.51.100.4"}}},
			"/v1/namespaces/dev/users":            protocol.UserList{Users: []protocol.User{{Name: "ann@example.org"}, {Name: "-rf"}}},
			"/v1/namespaces/nowhere/repositories": protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeNotFound, Message: "there is no namespace nowhere"}},
		}
		answered, ok := answers[r.URL.Path]
		if _, failed := answered.(protocol.ErrorBody); failed || !ok {
			w.WriteHeader(http.StatusNotFound)
		}
		_ = json.NewEncoder(w).Encode(answered)
	})
}

// tab is what Tab offers after the words, the last of them being the one to complete.
func tab(t *testing.T, words ...string) []string {
	t.Helper()
	status, stdout, stderr := cli(append([]string{"__complete"}, words...)...)
	if status != 0 {
		t.Fatalf("%q: exit %d: %q", words, status, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	return lines[:len(lines)-1]
}

func TestTabOffersNames(t *testing.T) {
	requests := namesEngine(t)
	name := "host-1\tsrv-9e83, dev, running"
	host := "srv-9e83\thost-1, dev, running"
	for line, want := range map[string][]string{
		"namespace rm ":                            {"dev", "other"},
		"service start --namespace ":               {"dev", "other"},
		"status --namespace ":                      {"dev", "other"},
		"status ":                                  nil,
		"server create --namespace ":               {"dev", "other"},
		"server stop ":                             {host, name, "srv-0001\tother, stopped"},
		"server reset ":                            {host, name},
		"server logs ":                             {host, name, "srv-0001\tother, stopped"},
		"server ssh ":                              {host, name, "srv-0001\tother, stopped"},
		"service logs ":                            {"dns", "git", "acme", "s3", "registry", "oidc"},
		"server ls --namespace ":                   {"dev", "other"},
		"vswitch show ":                            {"vsw-91c2\tprivate, dev, VLAN-100", "private\tvsw-91c2, dev, VLAN-100"},
		"vswitch detach private ":                  {host, name},
		"vswitch attach vsw-91c2 ":                 nil,
		"vswitch detach vsw-91c2 ":                 {host, name},
		"service show ":                            {"dns", "git", "acme", "s3", "registry", "oidc"},
		"service env ":                             {"s3"},
		"service env s3 ":                          nil,
		"service rm ":                              {"git", "acme", "s3", "registry", "oidc"},
		"record rm --namespace dev ":               {"api.dev.internal"},
		"record rm ":                               nil,
		"zone rm --namespace dev ":                 {"lab.dev.internal"},
		"repo rm --namespace dev ":                 {"app"},
		"repo rm --namespace nowhere ":             nil,
		"repo rm ":                                 nil,
		"git-key rm --namespace dev ":              {"laptop"},
		"bucket set --namespace ":                  {"dev", "other"},
		"bucket set --namespace dev ":              {"state"},
		"bucket rm --namespace dev ":               {"state"},
		"user rm --namespace dev ":                 {"ann@example.org"},
		"git-key add k --access ":                  {"read", "write"},
		"bucket set b --versioning ":               {"on", "suspended"},
		"namespace create ":                        nil,
		"server show srv-9e83 ":                    nil,
		"server create --name ":                    nil,
		"namespace ls ":                            nil,
		"user add ann --namespace dev --role ":     nil,
		"vswitch create --namespace dev --vlan ":   nil,
		"server create --namespace dev --address ": nil,
	} {
		got := tab(t, strings.Split(line, " ")...)
		if !slices.Equal(got, want) {
			t.Errorf("%q offers %q, want %q", line, got, want)
		}
	}
	for _, sent := range *requests {
		if sent.method != http.MethodGet {
			t.Errorf("a completion sent %+v", sent)
		}
	}
}

func TestTabOffersTheFixedKindsWithoutARuntimeFolder(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	if got, want := tab(t, "service", "show", ""), []string{"dns", "git", "acme", "s3", "registry", "oidc"}; !slices.Equal(got, want) {
		t.Errorf("offers %q, want %q", got, want)
	}
	if got := tab(t, "server", "stop", ""); len(got) != 0 {
		t.Errorf("offers %q", got)
	}
}

func TestTabIsQuietWhenTheEngineIsAbsentFailsOrDoesNotAnswer(t *testing.T) {
	release := make(chan struct{})
	for name, handler := range map[string]func(http.ResponseWriter, *http.Request){
		"absent": nil,
		"fails":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"garbage": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not json"))
		},
		"silent": func(http.ResponseWriter, *http.Request) { <-release },
	} {
		t.Run(name, func(t *testing.T) {
			fakeEngine(t, handler)
			started := time.Now()
			if got := tab(t, "server", "stop", ""); len(got) != 0 {
				t.Errorf("offers %q", got)
			}
			if took := time.Since(started); took > completionLimit+time.Second {
				t.Errorf("took %s", took)
			}
		})
	}
	close(release)
}

// A command added without saying what Tab offers for it fails here.
func TestTabOffersAValueForEveryArgumentAndNoFilesForAFlagThatTakesNone(t *testing.T) {
	namesEngine(t)
	// These take a new name or no argument at all.
	nothingToOffer := []string{
		"namespace create", "namespace ls", "server create", "server ls", "vswitch create", "vswitch ls", "service ls",
		"zone add", "zone ls", "record add", "record ls", "repo add", "repo ls", "git-key add", "git-key ls", "bucket add", "bucket ls", "user add", "user ls",
		"ca show", "ca rm",
	}
	files := []string{"description", "image", "key", "ssh-key"}
	for _, noun := range (&commandLine{}).tree().Commands() {
		if noun.Name() == "help" || noun.Name() == "completion" {
			continue
		}
		for _, leaf := range noun.Commands() {
			command := noun.Name() + " " + leaf.Name()
			words := []string{noun.Name(), leaf.Name()}
			if leaf.Flags().Lookup("namespace") != nil {
				words = append(words, "--namespace", "dev")
			}
			if offered := tab(t, append(words, "")...); (len(offered) == 0) != slices.Contains(nothingToOffer, command) {
				t.Errorf("%s: Tab offers %q", command, offered)
			}
			leaf.Flags().VisitAll(func(f *pflag.Flag) {
				if f.NoOptDefVal != "" || slices.Contains(files, f.Name) {
					return
				}
				_, stdout, _ := cli("__complete", noun.Name(), leaf.Name(), "--"+f.Name, "")
				if !strings.HasSuffix(stdout, "\n:4\n") && stdout != ":4\n" {
					t.Errorf("%s --%s: Tab would offer files: %q", command, f.Name, stdout)
				}
			})
		}
	}
}

func TestTabUsesTheOrdersNamespaceForBucketSet(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/namespaces":
			answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev}})(w, r)
		case "/v1/namespaces/dev/buckets":
			answer(protocol.BucketList{Buckets: []protocol.Bucket{{Name: "state"}}})(w, r)
		case "/v1/namespaces/other/buckets":
			answer(protocol.BucketList{Buckets: []protocol.Bucket{{Name: "backup"}}})(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	if got := tab(t, "bucket", "set", ""); !slices.Equal(got, []string{"state"}) {
		t.Error(got)
	}
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "other")
	if got := tab(t, "bucket", "set", ""); !slices.Equal(got, []string{"backup"}) {
		t.Error(got)
	}
	if got := tab(t, "bucket", "rm", ""); len(got) != 0 {
		t.Error(got)
	}
}
