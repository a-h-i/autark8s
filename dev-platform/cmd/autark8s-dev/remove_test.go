// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestAskBeforeRemovingServer(t *testing.T) {
	for _, reply := range []string{"\n", "yes", "no\n", "yes\n"} {
		t.Run(fmt.Sprintf("%q", reply), func(t *testing.T) {
			requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					fmt.Fprint(w, `{"id":"srv-abcd","namespace":"lab","name":"web"}`)
				}
			})
			_, out := terminalRM(t, reply, "server", "rm", "srv-abcd")
			if !strings.Contains(out, "web (srv-abcd)") || !strings.Contains(out, "drives") || !strings.Contains(out, "[y/N]") {
				t.Fatal(out)
			}
			if reply == "yes" && !strings.Contains(out, "[y/N] \n") {
				t.Fatal(out)
			}
			if ((*requests)[len(*requests)-1].method == "DELETE") != (reply == "yes\n") {
				t.Fatal(*requests)
			}
		})
	}
}

func TestMissingServer(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Autark8s-Removed", "false")
		w.WriteHeader(204)
	})
	status, out, err := cli("server", "rm", "srv-abcd", "--json")
	if status != 0 || out != "" || !strings.Contains(err, "nothing removed") {
		t.Fatal(status, out, err)
	}
}

func TestMissingServerAtTerminal(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			w.Header().Set("Autark8s-Removed", "false")
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
		answer(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeNotFound, Source: protocol.SourceEngine, Message: "there is no server srv-abcd"}})(w, r)
	})
	status, out := terminalRM(t, "", "server", "rm", "srv-abcd")
	if status != 0 || !strings.Contains(out, "nothing removed") || strings.Contains(out, "[y/N]") {
		t.Fatal(status, out)
	}
}

func TestNothingIsRemovedWhenTheTargetCannotBeReadAgain(t *testing.T) {
	reads := 0
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if reads++; reads > 1 {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"error":{"code":"unavailable","message":"cannot read the server"}}`)
			return
		}
		fmt.Fprint(w, `{"id":"srv-abcd","namespace":"lab","name":"web"}`)
	})
	status, out := terminalRM(t, "yes\n", "server", "rm", "srv-abcd")
	if status != 1 || !strings.Contains(out, "[y/N]") || !strings.Contains(out, "cannot read the server") {
		t.Fatal(status, out)
	}
	for _, r := range *requests {
		if r.method != "GET" {
			t.Fatal(*requests)
		}
	}
}

func terminalRM(t *testing.T, reply string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	line := commandLine{stdout: &out, stderr: &out, input: strings.NewReader(reply)}
	root := line.tree()
	root.SetArgs(args)
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	return line.status, out.String()
}

func TestAbsentAtTerminal(t *testing.T) {
	for _, when := range []string{"before", "during"} {
		t.Run(when, func(t *testing.T) {
			first := true
			fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "DELETE" {
					w.Header().Set("Autark8s-Removed", "false")
				}
				if when == "during" && first {
					first = false
					fmt.Fprint(w, `{"repositories":[{"name":"app"}]}`)
					return
				}
				fmt.Fprint(w, `{"repositories":[]}`)
			})
			status, out := terminalRM(t, "yes\n", "repo", "rm", "app", "-n", "dev", "--json")
			if status != 0 || !strings.Contains(out, `repository "app" not found in namespace dev, nothing removed`) || !strings.Contains(out, `"repositories": []`) || strings.Contains(out, "[y/N]") != (when == "during") {
				t.Fatal(status, out)
			}
		})
	}
}

func TestYesSkipsInventory(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	status, out := terminalRM(t, "", "namespace", "rm", "dev", "--yes")
	if status != 0 || out != "" || len(*requests) != 1 || (*requests)[0].method != "DELETE" {
		t.Fatal(status, out, *requests)
	}
}

func TestNamespaceRemoval(t *testing.T) {
	for _, test := range []string{"DNS only", "new server", "now empty", "server", "zone", "record", "vSwitch", "unavailable"} {
		t.Run(test, func(t *testing.T) {
			reads := 0
			requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/servers":
					reads++
					if test == "server" || test == "new server" && reads == 2 {
						fmt.Fprint(w, `{"servers":[{"name":"web","id":"srv-abcd","namespace":"dev"}]}`)
						return
					}
					fmt.Fprint(w, `{"servers":[]}`)
				case "/v1/services":
					if test == "zone" {
						fmt.Fprint(w, `{"services":[{"namespace":"dev","kind":"dns","zones":["dev.test","lab.dev.test"]}]}`)
						return
					}
					if test == "new server" || test == "unavailable" || test == "now empty" && reads == 1 {
						fmt.Fprint(w, `{"services":[{"namespace":"dev","kind":"s3","state":"running"}]}`)
						return
					}
					fmt.Fprint(w, `{"services":[{"namespace":"dev","kind":"dns","zones":["dev.test"]}]}`)
				case "/v1/namespaces/dev/records":
					if test == "unavailable" {
						w.WriteHeader(503)
						return
					}
					if test == "record" {
						fmt.Fprint(w, `{"records":[{"name":"web.dev.test","address":"192.0.2.1"}]}`)
						return
					}
					fmt.Fprint(w, `{"records":[]}`)
				case "/v1/namespaces/dev/buckets":
					if test == "unavailable" {
						w.WriteHeader(503)
						fmt.Fprint(w, `{"error":{"code":"unavailable","message":"connection refused"}}`)
						return
					}
					fmt.Fprint(w, `{"buckets":[{"name":"backups"}]}`)
				case "/v1/vswitches":
					if test == "vSwitch" {
						fmt.Fprint(w, `{"vswitches":[{"name":"private","id":"vsw-abcd"}]}`)
						return
					}
					if test == "unavailable" {
						w.WriteHeader(503)
						return
					}
					fmt.Fprint(w, `{"vswitches":[]}`)
				default:
					w.WriteHeader(204)
				}
			})
			reply := "yes\n"
			if test == "server" || test == "zone" || test == "record" || test == "vSwitch" {
				reply = "no\n"
			}
			status, out := terminalRM(t, reply, "namespace", "rm", "dev")
			deletes := 0
			for _, req := range *requests {
				if req.method == "DELETE" {
					deletes++
				}
			}
			switch test {
			case "DNS only":
				if deletes != 1 || status != 0 || out != "" {
					t.Fatal(status, out, *requests)
				}
			case "new server", "now empty":
				if deletes != 0 || status != 1 || !strings.Contains(out, "backups") || !strings.Contains(out, "changed") {
					t.Fatal(status, out, *requests)
				}
			case "unavailable":
				if deletes != 1 || status != 0 || !strings.Contains(out, "S3 buckets, not listed") || !strings.Contains(out, "vSwitches, not listed") || !strings.Contains(out, "DNS records, not listed") || strings.Contains(out, "connection refused") {
					t.Fatal(status, out, *requests)
				}
			default:
				want := map[string]string{"server": "web (srv-abcd)", "zone": "lab.dev.test", "record": "web.dev.test", "vSwitch": "private"}[test]
				if deletes != 0 || status != 1 || !strings.Contains(out, want) {
					t.Fatal(status, out, *requests)
				}
			}
		})
	}
}

func TestDeclineRemoval(t *testing.T) {
	for _, tc := range []struct{ noun, name, want string }{
		{"repo", "app", "repository app in dev and its entire history"},
		{"zone", "lab", "zone lab.dev.test and all its records"},
		{"zone", "lab.dev.test", "zone lab.dev.test and all its records"},
		{"service", "git", "Git repositories: app"},
		{"service", "s3", "S3 buckets, not listed because S3 is stopped"},
		{"service", "oidc", "OIDC users: alice"},
		{"service", "registry", "registry images"},
		{"service", "acme", "CA, key and accounts"},
	} {
		t.Run(tc.noun+" "+tc.name, func(t *testing.T) {
			requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/services":
					fmt.Fprintf(w, `{"services":[{"namespace":"dev","kind":%q,"state":"stopped"}]}`, tc.name)
				case "/v1/namespaces/dev/repositories":
					fmt.Fprint(w, `{"repositories":[{"name":"app"}]}`)
				case "/v1/namespaces/dev/zones":
					fmt.Fprint(w, `{"zones":["dev.test","lab.dev.test"]}`)
				case "/v1/namespaces/dev/users":
					fmt.Fprint(w, `{"users":[{"name":"alice"}]}`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			})
			status, out := terminalRM(t, "\n", tc.noun, "rm", tc.name, "-n", "dev")
			if status != 1 || !strings.Contains(out, tc.want) || !strings.Contains(out, "cancelled") {
				t.Fatal(status, out)
			}
			for _, req := range *requests {
				if req.method != "GET" {
					t.Fatal(*requests)
				}
			}
		})
	}
}

func TestRemovalNeedsEngineRecords(t *testing.T) {
	for _, tc := range []struct{ noun, name, path string }{
		{"server", "srv-abcd", "/v1/servers/srv-abcd"},
		{"namespace", "dev", "/v1/servers"},
		{"namespace", "dev", "/v1/services"},
		{"repo", "app", "/v1/namespaces/dev/repositories"},
		{"zone", "lab", "/v1/namespaces/dev/zones"},
		{"service", "git", "/v1/namespaces/dev/repositories"},
		{"service", "oidc", "/v1/namespaces/dev/users"},
		{"service", "s3", "/v1/services"},
	} {
		t.Run(tc.noun+tc.path, func(t *testing.T) {
			requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.path {
					w.WriteHeader(503)
					fmt.Fprint(w, `{"error":{"code":"unavailable","message":"cannot read inventory"}}`)
					return
				}
				fmt.Fprintf(w, `{"servers":[],"services":[{"namespace":"dev","kind":%q}]}`, tc.name)
			})
			args := []string{tc.noun, "rm", tc.name}
			if tc.noun != "namespace" && tc.noun != "server" {
				args = append(args, "-n", "dev")
			}
			status, out := terminalRM(t, "yes\n", args...)
			if status != 1 || !strings.Contains(out, "cannot read inventory") || strings.Contains(out, "[y/N]") {
				t.Fatal(status, out)
			}
			for _, r := range *requests {
				if r.method == "DELETE" {
					t.Fatal(*requests)
				}
			}
		})
	}
}
