// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/miekg/dns"

	"github.com/a-h-i/autark8s/adi/sdk"
)

const (
	// dialTimeout ends the wait for a server that doesn't answer before the operation's own limit does.
	dialTimeout = 5 * time.Second
	// fudge is how far apart, in seconds, the server's clock and this one may be: what RFC 8945 recommends.
	fudge = 300
)

// key is a TSIG key: its name and algorithm as they are in a message, and its secret in base64.
type key struct{ name, algorithm, secret string }

func (k key) String() string { return strings.TrimSuffix(k.name, ".") }

// exchange sends a signed request over TCP and hands each answer to next, until next says it was the last. It fails on
// an answer that is not signed with the key, and on one that is not a success; doing says what the request is for.
func (p *provider) exchange(ctx context.Context, doing string, request *dns.Msg, next func(answer *dns.Msg) (last bool, err error)) error {
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", p.address)
	if err != nil {
		return sdk.Errorf(sdk.Unavailable, "%s: %v", doing, err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	request.SetTsig(p.key.name, p.key.algorithm, fudge, time.Now().Unix())
	message, mac, err := dns.TsigGenerate(request, p.key.secret, "", false)
	if err != nil {
		return sdk.Errorf(sdk.Internal, "%s: the request can't be written: %v", doing, err)
	}
	wire := &dns.Conn{Conn: conn}
	if _, err := wire.Write(message); err != nil {
		return p.lost(ctx, doing, err)
	}
	for first := true; ; first = false {
		raw, err := wire.ReadMsgHeader(nil)
		if err != nil {
			return p.lost(ctx, doing, err)
		}
		answer := new(dns.Msg)
		if err := answer.Unpack(raw); err != nil || answer.Id != request.Id {
			return sdk.Errorf(sdk.Internal, "%s: %s answered with something else than DNS to this request", doing, p.address)
		}
		if err := p.authentic(doing, answer); err != nil {
			return err
		}
		// The DNS library verifies no answer with this code.
		if answer.Rcode == dns.RcodeNotAuth {
			return p.refused(doing, answer.Rcode)
		}
		if err := dns.TsigVerify(raw, p.key.secret, mac, !first); err != nil {
			return sdk.Errorf(sdk.Unauthenticated, "%s: the signature of the answer from %s is wrong: %v", doing, p.address, err)
		}
		mac = answer.IsTsig().MAC
		if err := p.refused(doing, answer.Rcode); err != nil {
			return err
		}
		if last, err := next(answer); last || err != nil {
			return err
		}
	}
}

// lost is the error for a connection that broke, or that ctx ended.
func (p *provider) lost(ctx context.Context, doing string, err error) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return sdk.Errorf(sdk.Unavailable, "%s: no answer from %s: %v", doing, p.address, err)
}

// authentic tells whether the server took the request's signature and signed its answer.
func (p *provider) authentic(doing string, answer *dns.Msg) error {
	signature := answer.IsTsig()
	if signature == nil {
		if answer.Rcode != dns.RcodeSuccess {
			return p.refused(doing, answer.Rcode)
		}
		return sdk.Errorf(sdk.Unauthenticated, "%s: %s did not sign its answer", doing, p.address)
	}
	why := ""
	switch signature.Error {
	case dns.RcodeSuccess:
		return nil
	case dns.RcodeBadKey:
		why = "it has no such key with this algorithm"
	case dns.RcodeBadSig:
		why = "the secret is another one"
	case dns.RcodeBadTime:
		why = "its clock and this one are too far apart"
	default:
		why = dns.RcodeToString[int(signature.Error)]
	}
	return sdk.Errorf(sdk.Unauthenticated, "%s: %s refused the TSIG key %s: %s", doing, p.address, p.key, why)
}

// refused is the error for an answer's code, or nil for a success.
func (p *provider) refused(doing string, rcode int) error {
	answered := p.address + " answered " + dns.RcodeToString[rcode]
	switch rcode {
	case dns.RcodeSuccess:
		return nil
	case dns.RcodeNotAuth:
		return sdk.Errorf(sdk.NotFound, "%s: %s: it doesn't serve this zone, or doesn't take the key %s for it", doing, answered, p.key)
	case dns.RcodeRefused:
		return sdk.Errorf(sdk.PermissionDenied, "%s: %s: the key %s may lack the right to transfer or update the zone, or the server doesn't take such a record", doing, answered, p.key)
	case dns.RcodeYXDomain, dns.RcodeYXRrset, dns.RcodeNXRrset, dns.RcodeNameError:
		changed := sdk.Errorf(sdk.Conflict, "%s: %s: a set changed during the call", doing, answered)
		changed.Retryable = true
		return changed
	case dns.RcodeServerFailure:
		return sdk.Errorf(sdk.Unavailable, "%s: %s", doing, answered)
	case dns.RcodeNotImplemented:
		return sdk.Errorf(sdk.Unsupported, "%s: %s: it doesn't take this kind of request", doing, answered)
	}
	return sdk.Errorf(sdk.Internal, "%s: %s", doing, answered)
}
