// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rfc2136

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"strings"

	"github.com/miekg/dns"
)

// key is a TSIG key: its name and algorithm as they are in a message, and its secret in base64.
type key struct{ name, algorithm, secret string }

func (k key) String() string { return strings.TrimSuffix(k.name, ".") }

const (
	// rcodeByte is where a message's header holds its answer code, in the low four bits.
	rcodeByte = 3
	rcodeBits = 0x0f
)

// verify checks an answer's signature, which covers before, the MAC of the message it follows. It changes the answer.
func (k key) verify(answer []byte, before string, timersOnly bool) error {
	// The DNS library refuses to verify a NOTAUTH, so it gets the answer without its code, and verifier puts it back.
	rcode := answer[rcodeByte] & rcodeBits
	answer[rcodeByte] &^= rcodeBits
	return dns.TsigVerifyWithProvider(answer, verifier{k, len(before) / 2, rcode}, before, timersOnly)
}

// verifier is the DNS library's TSIG provider for one answer.
type verifier struct {
	key
	// before is the length of the MAC that the answer follows.
	before int
	rcode  byte
}

// Generate is the MAC of what a signature covers: the length and the bytes of the MAC before, the message, and the
// signature's variables.
func (v verifier) Generate(covered []byte, _ *dns.TSIG) ([]byte, error) {
	secret, err := base64.StdEncoding.DecodeString(v.secret)
	if err != nil {
		return nil, err
	}
	hashes := map[string]func() hash.Hash{dns.HmacSHA256: sha256.New, dns.HmacSHA384: sha512.New384, dns.HmacSHA512: sha512.New}
	covered[2+v.before+rcodeByte] |= v.rcode
	mac := hmac.New(hashes[v.algorithm], secret)
	mac.Write(covered)
	return mac.Sum(nil), nil
}

func (v verifier) Verify(covered []byte, signature *dns.TSIG) error {
	want, err := v.Generate(covered, signature)
	if err != nil {
		return err
	}
	got, err := hex.DecodeString(signature.MAC)
	if err != nil || !hmac.Equal(got, want) {
		return dns.ErrSig
	}
	return nil
}
