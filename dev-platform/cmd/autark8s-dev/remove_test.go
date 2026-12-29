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
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		fmt.Fprint(w, `{"error":{"code":"not_found","source":"engine","message":"no such server"}}`)
	})
	status, out := terminalRM(t, "yes\n", "server", "rm", "srv-abcd")
	if status != 0 || out != "nothing removed\n" || len(*requests) != 1 || (*requests)[0].method != "GET" {
		t.Fatal(status, out, *requests)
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
	for _, test := range []string{"DNS only", "new server", "unreadable"} {
		t.Run(test, func(t *testing.T) {
			reads := 0
			requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/servers":
					reads++
					if test == "unreadable" {
						fmt.Fprint(w, "{}")
						return
					}
					if reads == 2 {
						fmt.Fprint(w, `{"servers":[{"name":"web","id":"srv-abcd","namespace":"dev"}]}`)
						return
					}
					fmt.Fprint(w, `{"servers":[]}`)
				case "/v1/services":
					if test == "new server" {
						fmt.Fprint(w, `{"services":[{"namespace":"dev","kind":"s3","state":"running"}]}`)
						return
					}
					fmt.Fprint(w, `{"services":[{"namespace":"dev","kind":"dns","zones":["dev.test"]}]}`)
				case "/v1/namespaces/dev/buckets":
					fmt.Fprint(w, `{"buckets":[{"name":"backups"}]}`)
				case "/v1/vswitches":
					fmt.Fprint(w, `{"vswitches":[]}`)
				default:
					w.WriteHeader(204)
				}
			})
			status, out := terminalRM(t, "yes\n", "namespace", "rm", "dev")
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
			case "new server":
				if deletes != 0 || status != 1 || !strings.Contains(out, "backups") || !strings.Contains(out, "changed") {
					t.Fatal(status, out, *requests)
				}
			case "unreadable":
				if deletes != 0 || status != 1 || !strings.Contains(out, "incomplete") {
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
		{"service", "git", "all repositories, history and keys (app)"},
		{"service", "s3", "all buckets, including locked objects"},
		{"service", "oidc", "signing key and all users (alice)"},
		{"service", "registry", "all images and its password"},
		{"service", "acme", "CA, key and accounts"},
	} {
		t.Run(tc.noun+" "+tc.name, func(t *testing.T) {
			requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/services":
					fmt.Fprintf(w, `{"services":[{"namespace":"dev","kind":%q,"state":"stopped"}]}`, tc.name)
				case "/v1/namespaces/dev/repositories":
					fmt.Fprint(w, `{"repositories":[{"name":"app"}]}`)
				case "/v1/namespaces/dev/repositories/app":
					fmt.Fprint(w, `{"name":"app","present":true}`)
				case "/v1/namespaces/dev/zones/lab":
					fmt.Fprint(w, `{"name":"lab.dev.test","present":true}`)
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
