// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/internal/rootca"
	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// ShowCA answers the user's CA. It makes one when the record holds none, when the record's CA fails the rule, or when
// the workstation's system trust store no longer holds the record's root; a CA being removed is removed first.
func (e *Engine) ShowCA(ctx context.Context) (protocol.RootCA, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ca, err := e.workingCA(ctx)
	if err != nil {
		return protocol.RootCA{}, err
	}
	return caView(ca)
}

// workingCA is the user's CA, made or replaced as ShowCA says.
func (e *Engine) workingCA(ctx context.Context) (caRecord, error) {
	ca, found, err := e.store.ca(ctx)
	if err != nil {
		return caRecord{}, err
	}
	if found && ca.State == caRemoving {
		if err := e.finishCARemoval(ctx); err != nil {
			return caRecord{}, err
		}
		found = false
	}
	if found && withinRule(ca, e.uid) {
		sum, trusted, err := e.networks.TrustedRoot(ctx)
		if err != nil {
			return caRecord{}, err
		}
		if trusted && sum == fingerprint(ca.Root) {
			return ca, nil
		}
	}
	return e.newCA(ctx)
}

// withinRule says whether a recorded CA passes the rule as this engine has it, for the recorded key.
func withinRule(ca caRecord, uid uint32) bool {
	key, err := parseKey(ca.Key)
	if err != nil {
		return false
	}
	_, _, err = rootca.CheckIssued(ca.Root, ca.Intermediate, &key.PublicKey, uid)
	return err == nil
}

// parseKey reads an ECDSA key the record holds in PKCS #8 DER. Its failure never carries the key.
func parseKey(pkcs8 []byte) (*ecdsa.PrivateKey, error) {
	key, err := x509.ParsePKCS8PrivateKey(pkcs8)
	ec, ok := key.(*ecdsa.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("the record holds a key that is not an ECDSA key")
	}
	return ec, nil
}

// newKey draws an ECDSA P-256 key, and answers it with its PKCS #8 DER.
func newKey() (*ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, errors.New("a new key could not be encoded")
	}
	return key, pkcs8, nil
}

// certificatePEM is a certificate, in DER, as PEM.
func certificatePEM(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// newCA makes the engine's key, has the network daemon make a root and sign an intermediate for the key, checks both
// with the rule, and records them in place of the record's CA.
func (e *Engine) newCA(ctx context.Context) (caRecord, error) {
	key, pkcs8, err := newKey()
	if err != nil {
		return caRecord{}, err
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return caRecord{}, err
	}
	root, intermediate, err := e.networks.MakeRoot(ctx, public)
	if err != nil {
		return caRecord{}, reworded(err, func(message string) string {
			return message + ". Run autark8s-dev ca show again once the network daemon answers"
		})
	}
	if _, _, err := rootca.CheckIssued(root, intermediate, &key.PublicKey, e.uid); err != nil {
		return caRecord{}, fail(protocol.CodeInternal, "the network daemon answered a CA outside the rule: %v", err)
	}
	ca := caRecord{Key: pkcs8, Intermediate: intermediate, Root: root, State: caHeld}
	return ca, e.store.inTx(ctx, func(tx storeTx) error { return tx.putCA(ctx, ca) })
}

// RemoveCA takes the user's CA out of the record, and its root out of the system trust store. With a CA held it is
// refused while a namespace exists, since a namespace's services may rest on it. Without one it still asks for the
// user's root to be taken out of the store.
func (e *Engine) RemoveCA(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	ca, found, err := e.store.ca(ctx)
	if err != nil {
		return err
	}
	if !found {
		serve.NothingRemoved(ctx)
	}
	if found && ca.State == caHeld {
		records, err := e.store.namespaces(ctx)
		if err != nil {
			return err
		}
		if len(records) != 0 {
			names := make([]string, len(records))
			for i, r := range records {
				names[i] = r.Name
			}
			return fail(protocol.CodeConflict, "the CA is shared by every namespace, and namespaces exist: %s. Remove them first with autark8s-dev namespace rm <name>",
				strings.Join(names, ", "))
		}
		if err := e.store.inTx(ctx, func(tx storeTx) error { return tx.setCARemoving(ctx) }); err != nil {
			return err
		}
	}
	return e.finishCARemoval(ctx)
}

// FinishCARemoval finishes a removal of the user's CA that was cut off before the engine stopped.
func (e *Engine) FinishCARemoval(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	ca, found, err := e.store.ca(ctx)
	if err != nil || !found || ca.State != caRemoving {
		return err
	}
	return e.finishCARemoval(ctx)
}

// finishCARemoval takes the user's root out of the system trust store, then the CA out of the record.
func (e *Engine) finishCARemoval(ctx context.Context) error {
	if err := e.networks.UntrustRoot(ctx); err != nil {
		return reworded(err, func(message string) string {
			return message + ". The CA is being removed: run autark8s-dev ca rm again once the network daemon answers"
		})
	}
	return e.store.inTx(ctx, func(tx storeTx) error { return tx.removeCA(ctx) })
}

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// caView is what a client is shown of a CA: its two certificates, never its key.
func caView(ca caRecord) (protocol.RootCA, error) {
	root, err := x509.ParseCertificate(ca.Root)
	if err != nil {
		return protocol.RootCA{}, fmt.Errorf("the record's root: %w", err)
	}
	return protocol.RootCA{
		Certificate:  certificatePEM(ca.Root),
		Subject:      root.Subject.String(),
		SHA256:       fingerprint(ca.Root),
		NotAfter:     root.NotAfter.UTC(),
		Intermediate: certificatePEM(ca.Intermediate),
	}, nil
}
