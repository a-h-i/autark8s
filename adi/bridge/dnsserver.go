// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// updateAnswerWithin is less than the 2 seconds cert-manager waits for an answer. The driver goes on after it, and
// cert-manager's next try gets the result.
const updateAnswerWithin = 1500 * time.Millisecond

// challengeLabel is the first label of every name cert-manager's solver writes.
const challengeLabel = "_acme-challenge"

// updateServer takes the RFC 2136 updates of cert-manager's rfc2136 solver, each signed with the TSIG key named after
// the provider whose zone it writes.
type updateServer struct {
	providers map[string]*provider
	writers   map[string]map[string]*textWriter
}

func newUpdateServer(ctx context.Context, providers map[string]*provider) *updateServer {
	s := &updateServer{providers: providers, writers: map[string]map[string]*textWriter{}}
	for name, p := range providers {
		s.writers[name] = map[string]*textWriter{}
		for _, zone := range p.zones {
			s.writers[name][zone] = &textWriter{ctx: ctx, p: p, zone: zone, latest: map[text]*textUpdate{}}
		}
	}
	return s
}

// UpdateServers gives the servers of the RFC 2136 endpoint, for UDP and TCP on one address.
func UpdateServers(ctx context.Context, address string, files Files, providers map[string]*provider) ([]*dns.Server, error) {
	for name := range providers {
		if _, err := files.tsigSecret(name); err != nil {
			return nil, err
		}
	}
	handler := newUpdateServer(ctx, providers)
	var servers []*dns.Server
	for _, network := range []string{"udp", "tcp"} {
		servers = append(servers, &dns.Server{
			Addr: address, Net: network, Handler: handler, TsigProvider: tsigKeys{files, providers},
			MsgAcceptFunc: func(header dns.Header) dns.MsgAcceptAction {
				switch {
				case header.Bits&(1<<15) != 0:
					return dns.MsgIgnore
				case int(header.Bits>>11)&0xF != dns.OpcodeUpdate:
					return dns.MsgRejectNotImplemented
				}
				return dns.MsgAccept
			},
		})
	}
	return servers, nil
}

func (s *updateServer) ServeDNS(w dns.ResponseWriter, request *dns.Msg) {
	reply := new(dns.Msg)
	reply.SetReply(request)
	signature := request.IsTsig()
	key, zone := "", ""
	if signature != nil {
		key = canonicalName(signature.Hdr.Name)
	}
	if len(request.Question) == 1 {
		zone = canonicalName(request.Question[0].Name)
	}
	var err error
	switch {
	case signature == nil:
		reply.Rcode, err = dns.RcodeRefused, fmt.Errorf("the update is not signed")
	case w.TsigStatus() != nil:
		reply.Rcode, err = dns.RcodeNotAuth, fmt.Errorf("the signature: %w", w.TsigStatus())
	default:
		reply.Rcode, err = s.update(key, zone, request)
		reply.SetTsig(signature.Hdr.Name, signature.Algorithm, 300, time.Now().Unix())
	}
	log := slog.With("key", key, "zone", zone, "from", w.RemoteAddr().String(), "answer", dns.RcodeToString[reply.Rcode])
	switch {
	case err == nil:
		log.Info("update made")
	case reply.Rcode == dns.RcodeSuccess:
		log.Warn("removal answered, nothing written", "reason", err)
	default:
		log.Error("update not made", "error", err)
	}
	if err := w.WriteMsg(reply); err != nil {
		log.Error("the answer was not sent", "error", err)
	}
}

// update makes a signed update, and gives the answer's code and why nothing was written.
func (s *updateServer) update(key, zone string, request *dns.Msg) (int, error) {
	if len(request.Answer) > 0 {
		return dns.RcodeNotImplemented, fmt.Errorf("the bridge takes no prerequisites")
	}
	writer := s.writers[key][zone]
	if writer == nil {
		err := fmt.Errorf("the zones of the provider %s are %s", key, strings.Join(s.providers[key].zones, ", "))
		// Nothing was written there, and a refusal would keep cert-manager's challenge, and its namespace, from going.
		if len(request.Ns) > 0 && !slices.ContainsFunc(request.Ns, func(rr dns.RR) bool { return rr.Header().Class != dns.ClassNONE }) {
			return dns.RcodeSuccess, err
		}
		return dns.RcodeRefused, err
	}
	for _, rr := range request.Ns {
		record, isText := rr.(*dns.TXT)
		class := rr.Header().Class
		if !isText || len(record.Txt) == 0 || (class != dns.ClassINET && class != dns.ClassNONE) {
			return dns.RcodeRefused, fmt.Errorf("the bridge only adds and removes single TXT records")
		}
		if !inZone(canonicalName(record.Hdr.Name), zone) {
			return dns.RcodeNotZone, fmt.Errorf("%s is not in the zone", record.Hdr.Name)
		}
		if !strings.HasPrefix(canonicalName(record.Hdr.Name), challengeLabel+".") {
			return dns.RcodeRefused, fmt.Errorf("%s is not an ACME challenge's name: the bridge only writes %s names", record.Hdr.Name, challengeLabel)
		}
	}
	var updates []*textUpdate
	for _, rr := range request.Ns {
		record := rr.(*dns.TXT)
		value := text{canonicalName(record.Hdr.Name), strings.Join(record.Txt, "")}
		updates = append(updates, writer.submit(value, record.Hdr.Class == dns.ClassINET, record.Hdr.Ttl))
	}
	late := time.After(updateAnswerWithin)
	for _, u := range updates {
		select {
		case <-u.done:
			if u.err != nil {
				return dns.RcodeServerFailure, u.err
			}
		case <-late:
			return dns.RcodeServerFailure, fmt.Errorf("the driver is still writing it; the next try gets the result")
		}
	}
	return dns.RcodeSuccess, nil
}

// tsigKeys signs and checks with the secrets the files hold now, one key for each provider.
type tsigKeys struct {
	files     Files
	providers map[string]*provider
}

var tsigHashes = map[string]func() hash.Hash{
	dns.HmacSHA256: sha256.New, dns.HmacSHA384: sha512.New384, dns.HmacSHA512: sha512.New,
}

func (k tsigKeys) Generate(message []byte, t *dns.TSIG) ([]byte, error) {
	name := canonicalName(t.Hdr.Name)
	if k.providers[name] == nil {
		return nil, dns.ErrSecret
	}
	newHash := tsigHashes[dns.CanonicalName(t.Algorithm)]
	if newHash == nil {
		return nil, dns.ErrKeyAlg
	}
	encoded, err := k.files.tsigSecret(name)
	if err != nil {
		return nil, err
	}
	secret, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(secret) == 0 {
		return nil, fmt.Errorf("the TSIG secret of %s is not base64, or is empty", name)
	}
	mac := hmac.New(newHash, secret)
	mac.Write(message)
	return mac.Sum(nil), nil
}

func (k tsigKeys) Verify(message []byte, t *dns.TSIG) error {
	want, err := k.Generate(message, t)
	if err != nil {
		return err
	}
	got, err := hex.DecodeString(t.MAC)
	if err != nil || !hmac.Equal(want, got) {
		return dns.ErrSig
	}
	return nil
}
