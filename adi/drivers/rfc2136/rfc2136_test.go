// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
)

// account is the provider that reaches a server at an address with one of its keys.
func account(t *testing.T, server, port, name, secret string) *adiv1.Provider {
	t.Helper()
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := structpb.NewStruct(map[string]any{"server": server, "port": number})
	if err != nil {
		t.Fatal(err)
	}
	return &adiv1.Provider{Settings: settings, Credentials: map[string]string{"tsig_key_name": name, "tsig_secret": secret}}
}

func (s *nameServer) account(t *testing.T) *adiv1.Provider {
	t.Helper()
	host, port, err := net.SplitHostPort(s.address.String())
	if err != nil {
		t.Fatal(err)
	}
	return account(t, host, port, keyName, secret)
}

var driver = adiv1.NewDriverClient(client.InProcess(Driver("test")))

func apply(t *testing.T, account *adiv1.Provider, zone string, changes ...*adiv1.Change) error {
	t.Helper()
	_, err := driver.RecordsApply(t.Context(), &adiv1.RecordsApplyRequest{Provider: account, Zone: zone, Changes: changes})
	return err
}

func list(t *testing.T, account *adiv1.Provider, zone string) ([]*adiv1.RecordSet, error) {
	t.Helper()
	response, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account, Zone: zone})
	return response.GetRecords(), err
}

func record(name, kind string, values ...string) *adiv1.RecordSet {
	return &adiv1.RecordSet{Name: name + "." + zone, Type: kind, Ttl: 60, Values: values}
}

func create(set *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Create{Create: set}}
}

func update(from, to *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: from, To: to}}}
}

func remove(set *adiv1.RecordSet) *adiv1.Change {
	return &adiv1.Change{Change: &adiv1.Change_Delete{Delete: set}}
}

func wantError(t *testing.T, err error, code sdk.Code, retryable bool, text string) {
	t.Helper()
	var failure *sdk.Error
	if !errors.As(err, &failure) || failure.Code != code || failure.Retryable != retryable || !strings.Contains(failure.Message, text) {
		t.Errorf("got %#v, want the code %s, retryable %t, and %q in the message", err, code, retryable, text)
	}
}

func TestConformance(t *testing.T) {
	s := serve(t, zone)
	conformance.Run(t, conformance.Setup{Driver: client.InProcess(Driver("test")), Provider: s.account(t), Zone: zone})
}

func TestAnInvalidAccountIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		settings    map[string]any
		credentials map[string]string
		text        string
	}{
		"no server":          {map[string]any{"server": ""}, nil, "server is missing"},
		"a port in server":   {map[string]any{"server": "ns.example.com:53"}, nil, "goes in the setting port"},
		"a port of 0":        {map[string]any{"port": 0}, nil, "port is 0"},
		"a setting unknown":  {map[string]any{"transport": "udp"}, nil, "transport"},
		"no key name":        {nil, map[string]string{"tsig_key_name": ""}, "tsig_key_name is missing"},
		"a bad key name":     {nil, map[string]string{"tsig_key_name": "a..b"}, "tsig_key_name is not a DNS name"},
		"no secret":          {nil, map[string]string{"tsig_secret": ""}, "tsig_secret is missing"},
		"a secret of text":   {nil, map[string]string{"tsig_secret": "sentinel!"}, "tsig_secret is not base64"},
		"an algorithm of no": {nil, map[string]string{"tsig_algorithm": "hmac-sha1"}, "hmac-sha256, hmac-sha384, hmac-sha512"},
	} {
		t.Run(name, func(t *testing.T) {
			settings := map[string]any{"server": "127.0.0.1"}
			credentials := map[string]string{"tsig_key_name": keyName, "tsig_secret": secret}
			for key, value := range tc.settings {
				settings[key] = value
			}
			for key, value := range tc.credentials {
				credentials[key] = value
			}
			given, err := structpb.NewStruct(settings)
			if err != nil {
				t.Fatal(err)
			}
			_, err = list(t, &adiv1.Provider{Settings: given, Credentials: credentials}, zone)
			wantError(t, err, sdk.InvalidArgument, false, tc.text)
			if strings.Contains(err.Error(), "sentinel") {
				t.Errorf("the error holds the secret: %v", err)
			}
		})
	}
}

func TestEveryDescribedKeyDecodes(t *testing.T) {
	conformance.Decodes(t, Driver("test").Description, &settings{}, &credentials{})
}

func TestDescribeWithEveryKey(t *testing.T) {
	// A host that no name server has: without the port, nothing on this machine's port 53 is asked.
	a := account(t, "dns.invalid", "10053", keyName, secret)
	a.Credentials["tsig_algorithm"] = "hmac-sha256"
	d := client.InProcess(Driver("test"))
	conformance.Describe(t, d, a)
	conformance.Omissions(t, d, a)
}

func TestTheDefaultPort(t *testing.T) {
	opened, err := Driver("test").Open(t.Context(), map[string]any{"server": "127.0.0.1"}, map[string]string{"tsig_key_name": keyName, "tsig_secret": secret})
	if err != nil {
		t.Fatal(err)
	}
	if got := opened.(*provider).address; got != "127.0.0.1:53" {
		t.Errorf("got the address %s, want the port 53", got)
	}
}

func TestEachAlgorithmSigns(t *testing.T) {
	s := serve(t, zone)
	for _, algorithm := range append(algorithms, "") {
		signed := ""
		s.answer = func(_ dns.ResponseWriter, request *dns.Msg) bool {
			signed = request.IsTsig().Algorithm
			return false
		}
		a, want := s.account(t), "hmac-sha512."
		if algorithm != "" {
			a.Credentials["tsig_algorithm"], want = algorithm, algorithm+"."
		}
		if _, err := list(t, a, zone); err != nil || signed != want {
			t.Errorf("%q: signed with %s, %v", algorithm, signed, err)
		}
	}
}

func TestAServersRefusals(t *testing.T) {
	s := serve(t, zone)
	answers := refusals(t, s.account(t), zone)
	want := map[string]sdk.Code{
		"a key with another secret": sdk.Unauthenticated,
		"a key it doesn't know":     sdk.Unauthenticated,
		"a key with no rights":      sdk.PermissionDenied,
		"a zone it doesn't serve":   sdk.NotFound,
		"a CNAME beside an A":       sdk.Conflict,

		"a create of a set made since it was read":     sdk.Conflict,
		"an update of a set changed since it was read": sdk.Conflict,
		"a delete of a set changed since it was read":  sdk.Conflict,
	}
	for name, code := range want {
		if answers[name] != code {
			t.Errorf("%s: got %q, want %q", name, answers[name], code)
		}
	}
}

func TestAnAnswersCode(t *testing.T) {
	for rcode, want := range map[int]struct {
		code      sdk.Code
		retryable bool
	}{
		dns.RcodeServerFailure:  {sdk.Unavailable, true},
		dns.RcodeNotImplemented: {sdk.Unsupported, false},
		dns.RcodeFormatError:    {sdk.Internal, false},
		dns.RcodeRefused:        {sdk.PermissionDenied, false},
	} {
		s := serve(t, zone)
		s.answer = func(w dns.ResponseWriter, request *dns.Msg) bool {
			_ = w.WriteMsg(new(dns.Msg).SetRcode(request, rcode))
			return true
		}
		_, err := list(t, s.account(t), zone)
		wantError(t, err, want.code, want.retryable, dns.RcodeToString[rcode])
	}
}

func TestConformanceOnAServerWhoseNotAuthIsBare(t *testing.T) {
	s := serve(t, zone)
	s.bare = true
	conformance.Run(t, conformance.Setup{Driver: client.InProcess(Driver("test")), Provider: s.account(t), Zone: zone})
}

// Only a server that answers for the parent says that a zone is not there. A caller that believed it of a zone whose key
// is wrong would write into the parent.
func TestABareNotAuthIsSettledByAQuery(t *testing.T) {
	const ask = "doesn't take the key"
	other := func(change func(a *adiv1.Provider)) func(*testing.T, *nameServer) *adiv1.Provider {
		return func(t *testing.T, s *nameServer) *adiv1.Provider {
			a := s.account(t)
			change(a)
			return a
		}
	}
	good := other(func(*adiv1.Provider) {})
	reply := func(rcode int, change func(reply *dns.Msg)) func(w dns.ResponseWriter, request *dns.Msg) bool {
		return func(w dns.ResponseWriter, request *dns.Msg) bool {
			if request.IsTsig() != nil {
				return false
			}
			answer := new(dns.Msg).SetRcode(request, rcode)
			change(answer)
			_ = w.WriteMsg(answer)
			return true
		}
	}
	for name, tc := range map[string]struct {
		zone    string
		account func(*testing.T, *nameServer) *adiv1.Provider
		probe   func(w dns.ResponseWriter, request *dns.Msg) bool
		code    sdk.Code
		text    string
	}{
		"a served zone, another secret":  {zone, other(func(a *adiv1.Provider) { a.Credentials["tsig_secret"] = encoded("another secret") }), nil, sdk.Unauthenticated, ask},
		"a served zone, an unknown key":  {zone, other(func(a *adiv1.Provider) { a.Credentials["tsig_key_name"] = "unknown" }), nil, sdk.Unauthenticated, ask},
		"a served zone, another's key":   {zone, other(func(a *adiv1.Provider) { a.Credentials["tsig_key_name"] = stranger }), nil, sdk.Unauthenticated, ask},
		"a name in a served zone":        {"child." + zone, good, nil, sdk.NotFound, "doesn't serve this zone"},
		"a name in no served zone":       {"example.net", good, nil, sdk.Unauthenticated, "or doesn't serve"},
		"a server that hides its SOA":    {"child." + zone, good, reply(dns.RcodeServerFailure, func(*dns.Msg) {}), sdk.Unauthenticated, "or doesn't serve"},
		"a delegated name":               {"child." + zone, good, reply(dns.RcodeSuccess, func(m *dns.Msg) { m.Ns = []dns.RR{must(dns.NewRR("child." + zone + ". 60 IN NS ns.example.net."))} }), sdk.Unauthenticated, "or doesn't serve"},
		"a resolver's missing name":      {"child." + zone, good, reply(dns.RcodeNameError, func(m *dns.Msg) { m.Ns = []dns.RR{soaOf(zone + ".")} }), sdk.Unauthenticated, "or doesn't serve"},
		"a server that stops the second": {"child." + zone, good, func(w dns.ResponseWriter, request *dns.Msg) bool { return request.IsTsig() == nil && w.Close() == nil }, sdk.Unauthenticated, "or doesn't serve"},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			s.bare, s.answer = true, tc.probe
			_, err := list(t, tc.account(t, s), tc.zone)
			wantError(t, err, tc.code, false, tc.text)
			set := &adiv1.RecordSet{Name: "a." + tc.zone, Type: "A", Values: []string{"192.0.2.1"}}
			wantError(t, apply(t, tc.account(t, s), tc.zone, create(set)), tc.code, false, tc.text)
		})
	}
}

func TestASignedNotAuthIsVerified(t *testing.T) {
	for _, algorithm := range algorithms {
		for name, tc := range map[string]struct {
			secret string
			code   sdk.Code
		}{
			"the server's":   {secret, sdk.NotFound},
			"someone else's": {encoded("another secret"), sdk.Unauthenticated},
		} {
			t.Run(algorithm+", "+name, func(t *testing.T) {
				s := serve(t, zone)
				s.answer = func(w dns.ResponseWriter, request *dns.Msg) bool {
					answer := new(dns.Msg).SetRcode(request, dns.RcodeNotAuth)
					answer.SetTsig(keyName+".", algorithm+".", fudge, time.Now().Unix())
					raw, _, err := dns.TsigGenerate(answer, tc.secret, request.IsTsig().MAC, false)
					if err != nil {
						t.Error(err)
					}
					_, _ = w.Write(raw)
					return true
				}
				a := s.account(t)
				a.Credentials["tsig_algorithm"] = algorithm
				_, err := list(t, a, zone)
				wantError(t, err, tc.code, false, "")
			})
		}
	}
}

func TestAnAnswerThatIsNotTheServersIsRefused(t *testing.T) {
	soa := must(dns.NewRR(zone + ". 60 IN SOA ns. host. 1 2 3 4 5"))
	for name, tc := range map[string]struct {
		sign func(answer *dns.Msg)
		text string
	}{
		"unsigned": {func(*dns.Msg) {}, "did not sign"},
		"signed at another time": {func(answer *dns.Msg) {
			answer.SetTsig(keyName+".", dns.HmacSHA512, fudge, time.Now().Add(-time.Hour).Unix())
		}, "signature"},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			s.answer = func(w dns.ResponseWriter, request *dns.Msg) bool {
				answer := new(dns.Msg).SetReply(request)
				answer.Answer = []dns.RR{soa, soa}
				tc.sign(answer)
				_ = w.WriteMsg(answer)
				return true
			}
			_, err := list(t, s.account(t), zone)
			wantError(t, err, sdk.Unauthenticated, false, tc.text)
		})
	}
}

// signed is a message as it goes on the wire, signed with a secret over the MAC of the message before it.
func signed(t *testing.T, message *dns.Msg, secret, before string) (raw []byte, mac string) {
	t.Helper()
	message.SetTsig(keyName+".", dns.HmacSHA512, fudge, time.Now().Unix())
	raw, mac, err := dns.TsigGenerate(message, secret, before, message.Question == nil)
	if err != nil {
		t.Error(err)
	}
	return raw, mac
}

func TestEachMessageOfATransferIsVerified(t *testing.T) {
	soa, address := must(dns.NewRR(zone+". 60 IN SOA ns. host. 1 2 3 4 5")), must(dns.NewRR("a."+zone+". 60 IN A 192.0.2.1"))
	for name, second := range map[string]func(message *dns.Msg, requestMAC, firstMAC string) []byte{
		"signed": func(message *dns.Msg, _, firstMAC string) []byte {
			raw, _ := signed(t, message, secret, firstMAC)
			return raw
		},
		"unsigned": func(message *dns.Msg, _, _ string) []byte {
			raw, err := message.Pack()
			if err != nil {
				t.Error(err)
			}
			return raw
		},
		"signed with another secret": func(message *dns.Msg, _, firstMAC string) []byte {
			raw, _ := signed(t, message, encoded("another secret"), firstMAC)
			return raw
		},
		"signed over another message": func(message *dns.Msg, requestMAC, _ string) []byte {
			raw, _ := signed(t, message, secret, requestMAC)
			return raw
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			s.answer = func(w dns.ResponseWriter, request *dns.Msg) bool {
				first, last := new(dns.Msg).SetReply(request), new(dns.Msg).SetReply(request)
				first.Answer, last.Answer, last.Question = []dns.RR{soa}, []dns.RR{address, soa}, nil
				requestMAC := request.IsTsig().MAC
				raw, firstMAC := signed(t, first, secret, requestMAC)
				_, _ = w.Write(raw)
				_, _ = w.Write(second(last, requestMAC, firstMAC))
				return true
			}
			got, err := list(t, s.account(t), zone)
			if name == "signed" {
				if err != nil || len(got) != 1 {
					t.Errorf("got %v, %v, want one set", got, err)
				}
				return
			}
			wantError(t, err, sdk.Unauthenticated, false, "sign")
		})
	}
}

func TestTheFakeOutlivesAnEndedTransfer(t *testing.T) {
	s := serve(t, zone)
	for i := range 3000 {
		s.put(zone, fmt.Sprintf(`many-%d.%s. 60 IN TXT %s`, i, zone, strings.Repeat(`"`+strings.Repeat("x", 250)+`" `, 8)))
	}
	request := new(dns.Msg).SetAxfr(zone + ".")
	raw, _ := signed(t, request, secret, "")
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", s.address.String())
	if err != nil {
		t.Fatal(err)
	}
	wire := &dns.Conn{Conn: conn}
	if _, err := wire.Write(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := wire.ReadMsgHeader(nil); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if _, err := list(t, s.account(t), zone); err != nil {
		t.Error(err)
	}
}

func TestAClockApartIsSaid(t *testing.T) {
	s := serve(t, zone)
	s.answer = func(w dns.ResponseWriter, request *dns.Msg) bool {
		answer := new(dns.Msg).SetRcode(request, dns.RcodeNotAuth)
		answer.SetTsig(keyName+".", dns.HmacSHA512, fudge, time.Now().Unix())
		answer.IsTsig().Error = dns.RcodeBadTime
		_ = w.WriteMsg(answer)
		return true
	}
	_, err := list(t, s.account(t), zone)
	wantError(t, err, sdk.Unauthenticated, false, "clock")
}

func TestAServerThatIsGoneIsUnavailable(t *testing.T) {
	s := serve(t, zone)
	s.answer = func(w dns.ResponseWriter, _ *dns.Msg) bool { return w.Close() == nil }
	_, err := list(t, s.account(t), zone)
	wantError(t, err, sdk.Unavailable, true, "no answer")

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	_ = listener.Close()
	_, err = list(t, account(t, "127.0.0.1", port, keyName, secret), zone)
	wantError(t, err, sdk.Unavailable, true, "refused")
}

func TestAConflictInABatchWritesNothing(t *testing.T) {
	s := serve(t, zone)
	s.put(zone, "taken."+zone+". 60 IN A 192.0.2.1")
	err := apply(t, s.account(t), zone, create(record("free", "A", "192.0.2.1")), create(record("taken", "A", "192.0.2.2")))
	wantError(t, err, sdk.Conflict, false, "taken.example.com")
	if s.updates != 0 {
		t.Errorf("the server took %d updates, want none", s.updates)
	}
}

func TestASetThatChangesDuringTheCallIsNotOverwritten(t *testing.T) {
	old, wanted := record("a", "A", "192.0.2.1"), record("a", "A", "192.0.2.2")
	for name, tc := range map[string]struct {
		existing string
		change   *adiv1.Change
	}{
		"create": {"", create(wanted)},
		"update": {"a.example.com. 60 IN A 192.0.2.1", update(old, wanted)},
		"delete": {"a.example.com. 60 IN A 192.0.2.1", remove(old)},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			if tc.existing != "" {
				s.put(zone, tc.existing)
			}
			s.beforeUpdate = func(z contents) {
				z[setKey{"a.example.com.", dns.TypeA}] = []dns.RR{must(dns.NewRR("a.example.com. 60 IN A 192.0.2.9"))}
			}
			bystander := create(record("bystander", "A", "192.0.2.1"))
			wantError(t, apply(t, s.account(t), zone, tc.change, bystander), sdk.Conflict, true, "changed during the call")
			if got := s.get(zone, "a.example.com", dns.TypeA); !slices.Equal(got, []string{"192.0.2.9"}) {
				t.Errorf("the zone holds %v, want the other writer's set", got)
			}
			if got := s.get(zone, "bystander.example.com", dns.TypeA); got != nil {
				t.Errorf("the rest of the batch was written: %v", got)
			}
		})
	}
}

func TestAnUpdateTheServerIgnoresIsAFailure(t *testing.T) {
	old := record("a", "A", "192.0.2.1")
	for name, change := range map[string]*adiv1.Change{
		"create": create(record("b", "A", "192.0.2.1")),
		"update": update(old, record("a", "A", "192.0.2.2")),
		"delete": remove(old),
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			s.put(zone, "a."+zone+". 60 IN A 192.0.2.1")
			s.answer = func(w dns.ResponseWriter, request *dns.Msg) bool {
				if request.Opcode != dns.OpcodeUpdate {
					return false
				}
				answer := new(dns.Msg).SetReply(request)
				answer.SetTsig(keyName+".", dns.HmacSHA512, fudge, time.Now().Unix())
				_ = w.WriteMsg(answer)
				return true
			}
			wantError(t, apply(t, s.account(t), zone, change), sdk.Conflict, false, "answered success")
		})
	}
}

// The largest batch of long texts takes several messages, and the deletes still come first.
func TestABatchLongerThanAMessageIsSplit(t *testing.T) {
	s := serve(t, zone)
	text := strings.Repeat("0123456789", 200)
	var creates, swaps []*adiv1.Change
	for i := range sdk.MaxChanges {
		set := record(fmt.Sprintf("many-%d", i), "TXT", text)
		creates = append(creates, create(set))
		if i < sdk.MaxChanges/2 {
			swaps = append(swaps, create(record(fmt.Sprintf("many-%d", i), "CNAME", "target.example.net")), remove(set))
		}
	}
	for _, batch := range [][]*adiv1.Change{creates, swaps} {
		before := s.updates
		if err := apply(t, s.account(t), zone, batch...); err != nil {
			t.Fatal(err)
		}
		if s.updates-before < 2 {
			t.Errorf("the batch took %d updates, want several", s.updates-before)
		}
	}
}

func TestAFailureAfterTheFirstUpdateSaysWhatWasWritten(t *testing.T) {
	s := serve(t, zone)
	var creates []*adiv1.Change
	for i := range sdk.MaxChanges {
		creates = append(creates, create(record(fmt.Sprintf("many-%d", i), "TXT", strings.Repeat("0123456789", 200))))
	}
	last := fmt.Sprintf("many-%d.%s.", sdk.MaxChanges-1, zone)
	s.beforeUpdate = func(z contents) {
		if s.updates > 0 {
			z[setKey{last, dns.TypeTXT}] = []dns.RR{must(dns.NewRR(last + " 60 IN TXT theirs"))}
		}
	}
	err := apply(t, s.account(t), zone, creates...)
	wantError(t, err, sdk.Conflict, true, fmt.Sprintf("the server made %d of the batch's", s.updates))
	if s.updates == 0 {
		t.Error("the server took no update")
	}
}

func TestASetLongerThanAMessageIsRefused(t *testing.T) {
	s := serve(t, zone)
	long := create(record("long", "TXT", strings.Repeat("x", 70_000)))
	wantError(t, apply(t, s.account(t), zone, long), sdk.InvalidArgument, false, "doesn't fit")
}

// An update must expect the strings as the server holds them, not as the driver would cut them.
func TestATextThatSomeoneElseCutIsUpdated(t *testing.T) {
	s := serve(t, zone)
	s.put(zone, `a.`+zone+`. 60 IN TXT "one " "text"`)
	if err := apply(t, s.account(t), zone, update(record("a", "TXT", "one text"), record("a", "TXT", `a "new" \ é`))); err != nil {
		t.Fatal(err)
	}
	got, err := list(t, s.account(t), zone)
	if want := record("a", "TXT", `a "new" \ é`); err != nil || len(got) != 1 || !proto.Equal(got[0], want) {
		t.Errorf("got %v, %v, want %v", got, err, want)
	}
}

func TestWhatIsListed(t *testing.T) {
	for name, tc := range map[string]struct {
		record string
		want   *adiv1.RecordSet
	}{
		"a text that is not UTF-8":   {`a.example.com. 60 IN TXT "\255"`, record("a", "TXT")},
		"another type with a host":   {`a.example.com. 60 IN DNAME target.example.net.`, record("a", "DNAME", "target.example.net")},
		"a host before other data":   {`a.example.com. 60 IN HTTPS 1 svc.example.net. alpn="h2"`, record("a", "HTTPS", `1 svc.example.net alpn="h2"`)},
		"the root, and a quoted dot": {`a.example.com. 60 IN NAPTR 1 2 "u" "E2U+sip" "!^.*$!sip:x@y .!" .`, record("a", "NAPTR", `1 2 "u" "E2U+sip" "!^.*$!sip:x@y .!" .`)},
		"a type with no name":        {`a.example.com. 60 IN TYPE65280 \# 4 0a000001`, record("a", "TYPE65280", `\# 4 0a000001`)},
		"a signature":                {`a.example.com. 60 IN RRSIG A 8 3 60 20300101000000 20200101000000 1 example.com. AAAA`, nil},
		"a digest of the zone":       {`example.com. 60 IN ZONEMD 1 1 1 ` + strings.Repeat("ab", 48), nil},
		"a name in upper case":       {`A.Example.COM. 60 IN A 192.0.2.1`, record("a", "A", "192.0.2.1")},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			s.put(zone, tc.record)
			got, err := list(t, s.account(t), zone)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if len(got) != 0 {
					t.Errorf("got %v, want nothing", got)
				}
				return
			}
			if len(got) != 1 || !proto.Equal(got[0], tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if len(tc.want.GetValues()) == 0 {
				return
			}
			// What is listed can be deleted, and made again.
			for _, change := range []*adiv1.Change{remove(got[0]), create(got[0])} {
				if err := apply(t, s.account(t), zone, change); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAValueTheServerSpellsInAnotherWay(t *testing.T) {
	for name, tc := range map[string]struct{ kind, given, other, listed string }{
		"a DS digest in lower case":   {"DS", "12345 13 2 " + strings.Repeat("ab", 32), "12345 13 2 " + strings.Repeat("cd", 32), "12345 13 2 " + strings.Repeat("AB", 32)},
		"a TLSA hash in upper case":   {"TLSA", "3 1 1 ABCDEF", "3 1 1 ABCD00", "3 1 1 abcdef"},
		"an SSHFP hash in upper case": {"SSHFP", "4 2 ABCDEF", "4 2 ABCD00", "4 2 ABCDEF"},
		"a numbered type":             {"TYPE65280", `\# 2 ABCD`, `\# 2 AB00`, `\# 2 abcd`},
		"an empty value":              {"TYPE65280", `\# 0`, `\# 2 AB00`, `\# 0`},
		"a CAA value beyond ASCII":    {"CAA", `0 issue "é"`, `0 issue "è"`, `0 issue "\195\169"`},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, zone)
			given, other := record("a", tc.kind, tc.given), record("a", tc.kind, tc.other)
			for _, step := range []struct {
				name   string
				change *adiv1.Change
			}{
				{"create", create(given)},
				{"create, again", create(given)},
				{"update", update(given, other)},
				{"update back", update(other, given)},
				{"update back, again", update(other, given)},
			} {
				if err := apply(t, s.account(t), zone, step.change); err != nil {
					t.Fatalf("%s: %v", step.name, err)
				}
			}
			got, err := list(t, s.account(t), zone)
			if err != nil || len(got) != 1 || !slices.Equal(got[0].GetValues(), []string{tc.listed}) {
				t.Fatalf("got %v, %v, want %q", got, err, tc.listed)
			}
			wantError(t, apply(t, s.account(t), zone, remove(other)), sdk.Conflict, false, "it should hold")
			if err := apply(t, s.account(t), zone, remove(given)); err != nil {
				t.Errorf("delete: %v", err)
			}
		})
	}
}

// Two spellings of one value are one record.
func TestAValueGivenInTwoSpellingsIsOne(t *testing.T) {
	s := serve(t, zone)
	if err := apply(t, s.account(t), zone, create(record("a", "TLSA", "3 1 1 ABCDEF", "3 1 1 abcdef", "3 1 1 00ff"))); err != nil {
		t.Error(err)
	}
}

func TestATypeThatIsNoRecordIsUnsupported(t *testing.T) {
	s := serve(t, zone)
	for _, kind := range []string{"ANY", "AXFR", "OPT", "RRSIG", "NONSENSE", "ZONEMD", "TYPE1", "TYPE65534", "TYPE70000"} {
		wantError(t, apply(t, s.account(t), zone, create(record("a", kind, "x"))), sdk.Unsupported, false, kind)
	}
	wantError(t, apply(t, s.account(t), zone, create(record("a", "SSHFP", "x"))), sdk.InvalidArgument, false, "not a value")
}
