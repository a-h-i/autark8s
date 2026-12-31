// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

type switchListReply struct {
	*switchRobot
	body string
}

func (f switchListReply) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == "GET" && req.URL.Path == "/vswitch" && (len(f.writes) > 0 || f.catalog == "[]") {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(f.body)), Request: req}, nil
	}
	return f.switchRobot.RoundTrip(req)
}

func TestSwitchEmptyCollection(t *testing.T) {
	const missing = `{"error":{"code":"NOT_FOUND","status":404}}`
	for _, body := range []string{missing, `{"error":{"code":"NOT_FOUND","status":403}}`, `{"error":{"code":"OTHER","status":404}}`, "{", "null"} {
		t.Run(body, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.catalog = "[]"
			http.DefaultTransport = switchListReply{f, body}
			writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\n")
			if body != missing {
				keyReport(t, f.invoke(false, false, nil, applyBlue), "404")
				return
			}
			keyReport(t, f.invoke(true, false, nil, "hetzner vswitch list"), "no robot vswitch")
			keyReport(t, f.invoke(false, false, nil, "hetzner vswitch status blue"), "no active")
			keyReport(t, f.invoke(true, false, nil, syncBlue), "create")
			f.invoke(true, true, []string{"create name=blue&vlan=4012"}, applyBlue)
			f.network(42, 4012, "", "")
			f.afterWrite = func() { f.detail = "" }
			keyReport(t, f.invoke(false, false, []string{"cancel cancellation_date=now"}, cancelBlue), "unconfirmed")
		})
	}
}

func TestSwitchFailedStatus(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, strings.Replace(f.members(1, 2), "ready", "failed", 1), "")
	keyReport(t, f.invoke(false, false, nil, "hetzner vswitch status blue"), "202.*failed", "404.*ready")
}

func TestSwitchConcurrentCreateEdit(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	const file = "name: blue\nvlan: 4012\nclusters: {ci: {addresses: []}}\n"
	writeFile(t, switchFile, file)
	f.afterWrite = func() { writeFile(t, switchFile, file+"# edited\n") }
	keyReport(t, f.invoke(false, true, []string{"create name=blue&vlan=4012"}, applyBlue), "42", "verify")
	if got := blueContent(t); got != file+"# edited\n" {
		t.Fatal(got)
	}
}

func TestSwitchFileThatCannotBeSavedCreatesNothing(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	const file = "name: blue\nvlan: 4012\nclusters: {}\nextra: .nan\n"
	writeFile(t, switchFile, file)
	keyReport(t, f.invoke(false, false, nil, applyBlue), "reads back")
	if got := blueContent(t); got != file {
		t.Fatal(got)
	}
}

func TestSwitchUnsafeInput(t *testing.T) {
	for _, raw := range []string{"clusters: {<<: {}}", "clusters: {}\n---\nclusters: {}", "clusters: {}\nclusters: {}", "clusters: {ci: {addresses: null}}", "clusters: {}\nsubnets: [null]"} {
		t.Run(raw, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, boundBlue+raw+"\n")
			command := cancelBlue
			if strings.Contains(raw, "subnets") {
				command = applyBlue // delete reads no subnet
			}
			keyReport(t, f.invoke(false, false, nil, command), "blue.yaml")
		})
	}
}

func TestSwitchDeleteWarnsOfAFaultItDoesNotUse(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue+"subnets: [null]\n")
	keyReport(t, f.invoke(true, false, nil, deleteBlue), "warning: .*blue.yaml", "cancel")
}

func TestSwitchStatusWarnsOfAFaultInTheClusters(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, boundBlue+"clusters: [ci]\n")
	keyReport(t, f.invoke(true, false, nil, statusBlue), "warning: .*blue.yaml", "42")
}

func TestSwitchRefreshRepairsAFileWithAnUnknownField(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4013, "", switchSubnet(0))
	writeFile(t, switchFile, emptyBlue+"subnet: typo\n")
	keyReport(t, f.invoke(true, true, nil, applyBlue), "warning: .*blue.yaml", "4012 -> 4013")
	checkBlue(t, "name: blue\nprovider_id: 42\nvlan: 4013\nclusters: {}\nsubnet: typo\nsubnets: ["+switchSubnet(0)+"]\n")
}

func TestSwitchIncompleteMember(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.network(42, 4012, f.members(0)+",{}", "")
	keyReport(t, f.invoke(false, false, nil, applyBlue), "invalid")
}

func TestSwitchCreateSaveFailure(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\n")
	f.afterWrite = func() {
		if err := os.Rename(switchFile, switchFile+".bak"); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runIn(t, nil, strings.Fields(applyBlue)...)
	if err == nil {
		t.Fatal("missing save failure")
	}
	keyReport(t, out+err.Error(), "42", "verify")
}

func TestSwitchPartialHostList(t *testing.T) {
	for _, hosts := range []string{"[host-1,null]", "[host-1, host-1]", "[host-1,{}]"} {
		t.Run(hosts, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4012, f.members(0, 1), "")
			writeFile(t, switchFile, ciBlue)
			writeFile(t, "topology/clusters/ci.yaml", "name: ci\nhosts: "+hosts+"\n")
			keyReport(t, f.invoke(false, false, nil, applyBlue), "host|ci")
		})
	}
}

func TestSwitchBatchNoDuplicateInventory(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(1, 4), "")
	writeFile(t, switchFile, ciBlue)
	f.servers[3].ip = f.servers[4].ip
	keyReport(t, f.invoke(false, false, nil, applyBlue), "ambiguous")
}

func TestSwitchMismatchedSibling(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(0), "")
	writeFile(t, switchFile, emptyBlue)
	writeFile(t, "topology/vswitches/red.yaml", emptyBlue)
	keyReport(t, f.invoke(false, false, nil, applyBlue), "red")
}

func TestSwitchDeletionDuringProcessing(t *testing.T) {
	for _, state := range []string{"failed", "in process"} {
		for _, refused := range []bool{false, true} {
			result := "accepted"
			if refused {
				result = "refused"
			}
			t.Run(state+"/"+result, func(t *testing.T) {
				f := newSwitchRobot(t)
				f.network(42, 4012, strings.Replace(f.members(1, 2), "ready", state, 1), switchSubnet(0))
				writeFile(t, switchFile, emptyBlue)
				impact := []string{"Warning.*202.*" + state, "404.*ready", "4012", "192.0.2.0", "Cancel blue ID 42 immediately", switchFile}
				keyReport(t, f.invoke(true, false, nil, deleteBlue), impact...)
				if refused {
					f.fault = "already cancelled"
				} else {
					f.afterWrite = func() { f.detail = strings.Replace(f.detail, "false", "true", 1) }
				}
				out := f.invoke(!refused, !refused, []string{"cancel cancellation_date=now"}, cancelBlue)
				keyReport(t, out, impact...)
				if refused {
					keyReport(t, out, "refused", "verify")
				} else if _, err := os.Stat(switchFile); !os.IsNotExist(err) {
					t.Fatalf("expected confirmed cleanup, got %v", err)
				}
			})
		}
	}
}

func TestSwitchUnknownMemberBlocksDelete(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, strings.Replace(f.members(1), "ready", "unexpected", 1), "")
	writeFile(t, switchFile, emptyBlue)
	for _, cmd := range []string{deleteBlue, cancelBlue} {
		keyReport(t, f.invoke(false, false, nil, cmd), "unknown status", "202")
	}
}

func TestSwitchDisagreeingIdentity(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, f.members(4), "")
	writeFile(t, switchFile, ciBlue)
	writeFile(t, "topology/clusters/ci.yaml", "name: ci\nhosts: [host-2]\n")
	f.host("host-2", "198.51.100.10", 202)
	keyReport(t, f.invoke(false, false, nil, applyBlue), "host-2", "202", "198.51.100.10", "disagree")
}

func TestSwitchCreateWithUnusedSubnet(t *testing.T) {
	f := newSwitchRobot(t)
	f.catalog = "[]"
	writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\nsubnets: ["+switchSubnet(0)+"]\n")
	keyReport(t, f.invoke(true, false, nil, syncBlue), "192.0.2.0")
	f.invoke(true, true, []string{"create name=blue&vlan=4012"}, applyBlue)
	checkBlue(t, emptyBlue+"subnets: []\n")
}

func TestSwitchCreateDetail(t *testing.T) {
	for _, field := range []string{"name", "vlan", "cancelled", "server", "subnet"} {
		t.Run(field, func(t *testing.T) {
			f := newSwitchRobot(t)
			switch field {
			case "name":
				f.detail = strings.Replace(f.detail, "blue", "red", 1)
			case "vlan":
				f.network(42, 4013, "", "")
			case "cancelled":
				f.detail = strings.Replace(f.detail, "false", "true", 1)
			case "server":
				f.network(42, 4012, f.members(4), "")
			case "subnet":
				f.network(42, 4012, "", switchSubnet(0))
			}
			f.catalog = "[]"
			writeFile(t, switchFile, strings.Replace(ciBlue, "provider_id: 42\n", "", 1))
			keyReport(t, f.invoke(false, false, []string{"create name=blue&vlan=4012"}, applyBlue), "created", "ID 42", "verify")
		})
	}
}

func TestSwitchDetailDisagreesWithList(t *testing.T) {
	for _, change := range []struct{ from, to string }{{"blue", "red"}, {"4012", "4013"}, {"false", "true"}} {
		t.Run(change.to, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.detail = strings.Replace(f.detail, change.from, change.to, 1)
			writeFile(t, switchFile, emptyBlue)
			for _, cmd := range []string{applyBlue, cancelBlue} {
				keyReport(t, f.invoke(false, false, nil, cmd), "mismatch", "42")
			}
		})
	}
}

type editOnOutput struct {
	strings.Builder
	edit func()
}

func (w *editOnOutput) Write(p []byte) (int, error) {
	if w.edit != nil {
		w.edit()
		w.edit = nil
	}
	return w.Builder.Write(p)
}

func TestSwitchInputRechecks(t *testing.T) {
	for _, path := range []string{"topology/clusters/ci.yaml", "topology/hosts/host-1.yaml"} {
		for _, when := range []string{"before create", "after create"} {
			t.Run(path+"/"+when, func(t *testing.T) {
				f := newSwitchRobot(t)
				f.catalog = "[]"
				original := strings.Replace(ciBlue, "provider_id: 42\n", "", 1)
				writeFile(t, switchFile, original)
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				edit := func() { writeFile(t, path, string(data)+"# changed\n") }
				var out editOnOutput
				var writes []string
				if when == "before create" {
					out.edit = edit
				} else {
					f.afterWrite = edit
					writes = []string{"create name=blue&vlan=4012"}
				}
				err = hetzner.SyncSwitch(t.Context(), f.root, "blue", &out, io.Discard, true)
				if err == nil || !strings.Contains(err.Error(), path+" changed") || !slices.Equal(f.writes, writes) {
					t.Fatalf("error %v, writes %v, output %s", err, f.writes, out.String())
				}
				if when == "after create" {
					checkBlue(t, ciBlue)
				} else if blueContent(t) != original {
					t.Fatal("changed declaration before creation")
				}
			})
		}
	}
}

func TestSwitchEditBeforeCancel(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	edited := emptyBlue + "# edited\n"
	out := editOnOutput{edit: func() { writeFile(t, switchFile, edited) }}
	err := hetzner.DeleteSwitch(t.Context(), f.root, "blue", &out, io.Discard, true)
	if err == nil || !strings.Contains(err.Error(), "changed") || len(f.writes) != 0 || blueContent(t) != edited {
		t.Fatalf("error %v, writes %v, declaration %s", err, f.writes, blueContent(t))
	}
}

func TestVSwitchNamesAreShownWithoutTextDirection(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.catalog = strings.ReplaceAll(f.catalog, "blue", `blue\u202eevil`)
	for command, ok := range map[string]bool{"hetzner vswitch list": true, syncBlue: false} {
		out := f.invoke(ok, false, nil, command)
		keyReport(t, out, `blue\?evil`)
		if strings.Contains(out, "\u202e") {
			t.Errorf("%s: raw name in %q", command, out)
		}
	}
}

func TestHetznerVSwitchCancellationUnread(t *testing.T) {
	for fault, want := range map[string]string{"detail failed": "/vswitch/42", "list failed": "/vswitch"} {
		for _, answer := range []string{"", "already cancelled"} {
			t.Run(fault+" "+answer, func(t *testing.T) {
				f := newSwitchRobot(t)
				writeFile(t, switchFile, emptyBlue)
				f.fault = answer
				f.afterWrite = func() { f.catalog, f.detail = "[]", "" }
				http.DefaultTransport = afterCancel{f, fault}
				out := f.invoke(false, false, []string{"cancel cancellation_date=now"}, cancelBlue)
				keyReport(t, out, "unconfirmed for ID 42, kept .*verify in Robot: Robot GET "+want+"[: ]")
			})
		}
	}
}

// afterCancel gives the fake its next fault once it has answered the cancellation.
type afterCancel struct {
	*switchRobot
	next string
}

func (r afterCancel) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.switchRobot.RoundTrip(req)
	if req.Method == http.MethodDelete {
		r.fault = r.next
	}
	return resp, err
}

// robotSwitch is a row of Robot's list of vSwitches.
func robotSwitch(id, vlan int, name string, cancelled bool) string {
	return fmt.Sprintf(`{"id":%d,"vlan":%d,"name":%q,"cancelled":%t}`, id, vlan, name, cancelled)
}

func TestSwitchIsCreatedBesideOthersUnlessOneHasItsNameOrVLAN(t *testing.T) {
	const taken = "blue: Robot ID 43 already exists with this name or VLAN"
	for name, tc := range map[string]struct{ other, want string }{
		"another name and VLAN": {robotSwitch(43, 4013, "green", false), ""},
		"its name":              {robotSwitch(43, 4013, "blue", false), taken},
		"its VLAN":              {robotSwitch(43, 4012, "green", false), taken},
		"its own, cancelled":    {robotSwitch(43, 4012, "blue", true), ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, "name: blue\nvlan: 4012\nclusters: {}\n")
			f.catalog = "[" + tc.other + "]"
			var writes []string
			if tc.want == "" {
				writes = []string{"create name=blue&vlan=4012"}
			}
			if out := f.invoke(tc.want == "", tc.want == "", writes, applyBlue); !strings.Contains(out, tc.want) {
				t.Errorf("no %q in: %s", tc.want, out)
			}
		})
	}
}

func TestSwitchSyncWarnsOfDisconnectingAllOnlyWhenItWill(t *testing.T) {
	for name, tc := range map[string]struct {
		file    string
		members []int
		warns   bool
	}{
		"no cluster, servers on it": {emptyBlue, []int{0, 1}, true},
		"no cluster, no server":     {emptyBlue, nil, false},
		"a cluster, a server more":  {ciBlue, []int{0, 1, 2}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSwitchRobot(t)
			writeFile(t, switchFile, tc.file)
			f.network(42, 4012, f.members(tc.members...), "")
			out := f.invoke(true, false, nil, syncBlue)
			if strings.Contains(out, "Warning: explicit empty clusters will disconnect all servers") != tc.warns {
				t.Errorf("warns should be %t: %s", tc.warns, out)
			}
		})
	}
}

func TestSwitchStatusPassesOverAnotherThatIsCancelled(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.catalog = "[" + robotSwitch(43, 4013, "green", true) + "," + robotSwitch(42, 4012, "blue", false) + "]"
	keyReport(t, f.invoke(true, false, nil, statusBlue), "blue ID 42 VLAN 4012 active")
}

func TestHetznerVSwitchStatusShowsASubnetThatBreaksARule(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.network(42, 4012, "", `{"ip":"192.0.2.0","mask":29,"gateway":"192.0.9.1"}`)

	keyReport(t, f.invoke(true, false, nil, statusBlue), `192\.0\.2\.0/29 gateway 192\.0\.9\.1`)
}

func TestHetznerVSwitchSyncRepairsSubnetsThatBreakARule(t *testing.T) {
	for name, was := range map[string]string{
		"gateway outside":  `{ip: 192.0.2.0, mask: 29, gateway: 192.0.9.1}`,
		"not aligned":      `{ip: 192.0.2.3, mask: 29, gateway: 192.0.2.1}`,
		"mask too small":   `{ip: 192.0.2.0, mask: 16, gateway: 192.0.2.1}`,
		"newline in value": `{ip: 192.0.2.0, mask: 29, gateway: "bad\nnext"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newSwitchRobot(t)
			f.network(42, 4012, "", switchSubnet(0))
			writeFile(t, switchFile, emptyBlue+"subnets: ["+was+"]\n")

			out := f.invoke(true, true, nil, applyBlue)

			keyReport(t, out, "new subnet 192.0.2.0/29")
			if strings.Contains(out, "warning:") {
				t.Errorf("a warning about subnets that are replaced:\n%s", out)
			}
			checkBlue(t, emptyBlue+"subnets: ["+switchSubnet(0)+"]\n")
			if strings.Contains(out, "\nnext") {
				t.Errorf("a value broke the line:\n%s", out)
			}
		})
	}
}

func TestHetznerVSwitchSyncRefusesASubnetItCannotRead(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, "", switchSubnet(0))
	writeFile(t, switchFile, emptyBlue+"subnets: [{ip: 192.0.2.0, gateway: 192.0.2.1}]\n")

	keyReport(t, f.invoke(false, false, nil, applyBlue), "missing property 'mask'")
}

func TestHetznerVSwitchStatusKeepsOneLineForEachSubnet(t *testing.T) {
	f := newSwitchRobot(t)
	writeFile(t, switchFile, emptyBlue)
	f.network(42, 4012, "", `{"ip":"192.0.2.0","mask":29,"gateway":"bad\nnext"}`)

	keyReport(t, f.invoke(true, false, nil, statusBlue), `192\.0\.2\.0/29 gateway bad\?next`)
}

func TestHetznerVSwitchSyncStillWarnsOfAFaultItDoesNotReplace(t *testing.T) {
	f := newSwitchRobot(t)
	f.network(42, 4012, "", switchSubnet(0))
	writeFile(t, switchFile, emptyBlue+"subnets: [{ip: 192.0.2.0, mask: 29, gateway: 192.0.9.1}]\nsubnet: typo\n")

	keyReport(t, f.invoke(true, true, nil, applyBlue), "warning: .*blue.yaml", "new subnet 192.0.2.0/29")
}
