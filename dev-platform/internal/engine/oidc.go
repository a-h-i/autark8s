// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	mathrand "math/rand/v2"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
	"software.sslmate.com/src/go-pkcs12"
)

// OIDCImage is mock-oauth2-server 8.1.0, pinned by digest; the digest is of an image index.
const OIDCImage = "ghcr.io/navikt/mock-oauth2-server@sha256:67da92438a93d4a79d5b7104c3bca6c150a12c21d8f5de154269bec741a2d531"

// OIDCPort is the port the OIDC service listens on, on its namespace's first gateway.
const OIDCPort = 8444

// oidcLabel is the label right under a namespace's suffix that names its OIDC service.
const oidcLabel = "oidc"

// oidcIssuer is the ID of the one issuer the service is configured for: the path of its URL.
const oidcIssuer = "default"

// oidcKeyBits is the size of an OIDC service's signing key.
const oidcKeyBits = 2048

// oidcConfDir is the OIDC service's configuration folder, mounted read-only.
const oidcConfDir = "/etc/oidc"

// The files of the configuration folder.
const (
	oidcConfigFile   = "config.json"
	oidcKeystoreFile = "keystore.p12"
)

// oidcAddress is where a namespace's OIDC service listens: its first gateway, on the OIDC port.
func oidcAddress(ns namespaceRecord) netip.AddrPort {
	return netip.AddrPortFrom(ns.Gateways[0].Addr(), OIDCPort)
}

// oidcName is the name of an OIDC service under its namespace's suffix.
func oidcName(suffix string) string { return oidcLabel + "." + suffix }

// oidcIssuerURL is the issuer's URL, as a client is configured with it and its tokens name it.
func oidcIssuerURL(suffix string) string {
	return fmt.Sprintf("https://%s:%d/%s", oidcName(suffix), OIDCPort, oidcIssuer)
}

// oidcContainer runs the mock server with its image's own command, listening on one address alone.
func oidcContainer(at netip.AddrPort, folder string) Container {
	return Container{
		Image:  OIDCImage,
		Mounts: []Mount{{Host: filepath.Join(folder, "etc"), Path: oidcConfDir, ReadOnly: true}},
		Env: []string{"JSON_CONFIG_PATH=" + oidcConfDir + "/" + oidcConfigFile, "SERVER_HOSTNAME=" + at.Addr().String(),
			fmt.Sprintf("SERVER_PORT=%d", at.Port())},
		Command: []string{"java", "--sun-misc-unsafe-memory-access=allow", "-cp", "@/app/jib-classpath-file",
			"no.nav.security.mock.oauth2.StandaloneMockOAuth2ServerKt"},
	}
}

// oidcMapping gives a token request the claims of the first mapping whose pattern matches a parameter's whole value.
type oidcMapping struct {
	Parameter string         `json:"requestParam"`
	Match     string         `json:"match"`
	Claims    map[string]any `json:"claims"`
}

// oidcRefusal are claims the mock server fails to answer a token with: an end that is no time.
var oidcRefusal = map[string]any{"exp": "refused"}

// oidcMappings give each user's claims to the one who signs in by that name, and refuse every other name and every
// grant but the authorization code and its refresh.
func oidcMappings(users []oidcUserRecord) []oidcMapping {
	mappings := []oidcMapping{{Parameter: "grant_type", Match: "(?!(authorization_code|refresh_token)$).*", Claims: oidcRefusal}}
	for _, u := range users {
		claims := map[string]any{"sub": u.Name, "preferred_username": u.Name}
		if len(u.Roles) > 0 {
			claims["roles"] = u.Roles
		}
		if u.Email != "" {
			claims["email"], claims["email_verified"] = u.Email, true
		}
		mappings = append(mappings, oidcMapping{Parameter: "subject", Match: regexp.QuoteMeta(u.Name), Claims: claims})
	}
	return append(mappings, oidcMapping{Parameter: "grant_type", Match: "*", Claims: oidcRefusal})
}

// oidcKey reads the signing key an OIDC service's record holds.
func oidcKey(rec serviceRecord) (*rsa.PrivateKey, error) {
	der, err := base64.StdEncoding.DecodeString(rec.Secret)
	if err == nil {
		var parsed any
		if parsed, err = x509.ParsePKCS8PrivateKey(der); err == nil {
			if key, ok := parsed.(*rsa.PrivateKey); ok {
				return key, nil
			}
		}
	}
	return nil, fail(protocol.CodeInternal, "the record holds no valid signing key for the OIDC service")
}

// oidcJWK is an RSA private key as a JSON Web Key.
func oidcJWK(key *rsa.PrivateKey) (string, error) {
	number := func(n *big.Int) string { return base64.RawURLEncoding.EncodeToString(n.Bytes()) }
	text, err := json.Marshal(map[string]string{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": oidcIssuer,
		"n": number(key.N), "e": number(big.NewInt(int64(key.E))), "d": number(key.D),
		"p": number(key.Primes[0]), "q": number(key.Primes[1]),
		"dp": number(key.Precomputed.Dp), "dq": number(key.Precomputed.Dq), "qi": number(key.Precomputed.Qinv),
	})
	return string(text), err
}

// oidcKeystore is a certificate with its chain and key as a PKCS #12 keystore, and the keystore's password. Both follow
// from the certificate alone, so the files of one certificate are always the same.
func oidcKeystore(certificate certificateRecord) (keystore, password string, err error) {
	chain, err := x509.ParseCertificates(certificate.Chain)
	if err != nil {
		return "", "", err
	}
	if len(chain) == 0 {
		return "", "", errors.New("the certificate is empty")
	}
	key, err := parseKey(certificate.Key)
	if err != nil {
		return "", "", err
	}
	derived := func(use string) []byte {
		mac := hmac.New(sha256.New, certificate.Key)
		mac.Write([]byte(use))
		mac.Write(certificate.Chain)
		return mac.Sum(nil)
	}
	password = hex.EncodeToString(derived("password"))
	salts := mathrand.NewChaCha8([32]byte(derived("salts")))
	held, err := pkcs12.Modern2023.WithRand(salts).Encode(key, chain[0], chain[1:], password)
	return string(held), password, err
}

// oidcConfig is the mock server's configuration: one issuer, which signs with the engine's key for the users of the
// record.
func oidcConfig(key *rsa.PrivateKey, users []oidcUserRecord, keystorePassword string) (string, error) {
	jwk, err := oidcJWK(key)
	if err != nil {
		return "", err
	}
	text, err := json.MarshalIndent(map[string]any{
		"interactiveLogin": true,
		"httpServer": map[string]any{"type": "NettyWrapper", "ssl": map[string]any{
			"keystoreFile": oidcConfDir + "/" + oidcKeystoreFile, "keystoreType": "PKCS12", "keystorePassword": keystorePassword, "keyPassword": keystorePassword}},
		"tokenProvider":  map[string]any{"keyProvider": map[string]any{"initialKeys": jwk, "algorithm": "RS256"}},
		"tokenCallbacks": []any{map[string]any{"issuerId": oidcIssuer, "requestMappings": oidcMappings(users)}},
	}, "", "  ")
	return string(text) + "\n", err
}

// oidcService is the OIDC service, mock-oauth2-server. It reads its files, the users among them, as it starts.
type oidcService struct {
	client OIDCClient
	record reader
}

func (oidcService) about(suffix string) about {
	return about{Label: "OIDC", Image: OIDCImage, Names: []string{oidcName(suffix)}}
}

func (oidcService) newSecret() (string, error) {
	key, err := rsa.GenerateKey(rand.Reader, oidcKeyBits)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	return base64.StdEncoding.EncodeToString(der), err
}

func (s oidcService) define(ctx context.Context, of instance) (definition, error) {
	users, err := s.record.oidcUsers(ctx, of.Namespace.Name)
	if err != nil {
		return definition{}, err
	}
	key, err := oidcKey(of.Record)
	if err != nil {
		return definition{}, err
	}
	keystore, password, err := oidcKeystore(of.Certificate)
	if err != nil {
		return definition{}, err
	}
	config, err := oidcConfig(key, users, password)
	server := OIDCServer{At: oidcAddress(of.Namespace), Name: oidcName(of.Suffix), Root: of.Root}
	return definition{
		Container: oidcContainer(server.At, of.Folder),
		Files:     map[string]string{"etc/" + oidcConfigFile: config, "etc/" + oidcKeystoreFile: keystore},
		Ready:     func(ctx context.Context) error { return s.client.Ready(ctx, server, &key.PublicKey) },
	}, err
}

func (s oidcService) view(ctx context.Context, of instance, _ bool, into *protocol.Service) error {
	ca, _, err := s.record.ca(ctx)
	into.Address, into.Issuer = oidcAddress(of.Namespace).String(), oidcIssuerURL(of.Suffix)
	into.Root = certificatePEM(ca.Root)
	return err
}

// applyOIDC has an OIDC service that runs, or that systemd is stopping or starting, take the users of the record, with the certificate it has. One that does not
// come up with them stays stopped, and is recorded as failed.
func (e *Engine) applyOIDC(ctx context.Context, ns namespaceRecord, rec serviceRecord) error {
	unit := serviceUnit(ns.Name, protocol.ServiceOIDC)
	state, err := e.serviceState(ctx, unit)
	if err != nil || state != protocol.ServiceRunning && state != protocol.ServiceStarting && state != protocol.ServiceStopping {
		return err
	}
	certificate, _, err := e.store.certificate(ctx, ns.Name, protocol.ServiceOIDC)
	if err != nil {
		return err
	}
	failure := e.run(ctx, ns, rec, oidcService{client: e.services.OIDC, record: e.store.reader}, certificate, false)
	ending, cancel := afterRequest(ctx)
	defer cancel()
	if failure != nil {
		stopErr := e.services.Containers.Stop(ending, unit)
		if stopErr == nil {
			failure = reworded(failure, func(message string) string { return "it did not start with the change, and is stopped: " + message })
		}
		failure = errors.Join(failure, stopErr)
	}
	return errors.Join(failure, e.store.inTx(ending, func(tx storeTx) error {
		return tx.setServiceFailed(ending, ns.Name, protocol.ServiceOIDC, failure != nil)
	}))
}

var (
	oidcUserName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)
	oidcRole     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$`)
	oidcEmail    = regexp.MustCompile(`^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)
)

// The most roles an OIDC user has, and the longest its email address may be.
const (
	maxOIDCRoles = 32
	maxOIDCEmail = 254
)

func checkOIDCUserName(name string) error {
	if !oidcUserName.MatchString(name) {
		return fail(protocol.CodeInvalid, "%q is not a user's name: 1 to 64 letters, digits, dots, underscores, hyphens and at signs, starting with a letter or digit", name)
	}
	return nil
}

// oidcUser is the user a request names, its roles in order and each once.
func oidcUser(name string, spec protocol.UserSpec) (oidcUserRecord, error) {
	if err := checkOIDCUserName(name); err != nil {
		return oidcUserRecord{}, err
	}
	for _, role := range spec.Roles {
		if !oidcRole.MatchString(role) {
			return oidcUserRecord{}, fail(protocol.CodeInvalid, "%q is not a role: 1 to 64 letters, digits, dots, underscores, colons, slashes and hyphens, starting with a letter or digit", role)
		}
	}
	roles := slices.Compact(slices.Sorted(slices.Values(spec.Roles)))
	if len(roles) > maxOIDCRoles {
		return oidcUserRecord{}, fail(protocol.CodeInvalid, "a user has at most %d roles, and %d were given", maxOIDCRoles, len(roles))
	}
	if spec.Email != "" && (len(spec.Email) > maxOIDCEmail || !oidcEmail.MatchString(spec.Email)) {
		return oidcUserRecord{}, fail(protocol.CodeInvalid, "%q is not an email address, such as alice@example.com", spec.Email)
	}
	return oidcUserRecord{Name: name, Roles: roles, Email: spec.Email}, nil
}

// Users lists the users of a namespace's OIDC service.
func (e *Engine) Users(ctx context.Context, name string) ([]protocol.User, error) {
	if _, err := e.recordedService(ctx, name, protocol.ServiceOIDC); err != nil {
		return nil, err
	}
	records, err := e.store.oidcUsers(ctx, name)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.User, 0, len(records))
	for _, u := range records {
		out = append(out, protocol.User(u))
	}
	return out, nil
}

// changeUsers changes the users of a namespace's OIDC service in the record, and has a running service take them; a
// stopped one takes them as it starts.
func (e *Engine) changeUsers(ctx context.Context, name, changed string, change func(held []oidcUserRecord) error) ([]protocol.User, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return nil, err
	}
	rec, err := e.recordedService(ctx, name, protocol.ServiceOIDC)
	if err != nil {
		return nil, err
	}
	held, err := e.store.oidcUsers(ctx, name)
	if err != nil {
		return nil, err
	}
	if err := change(held); err != nil {
		return nil, err
	}
	if err := e.applyOIDC(ctx, ns, rec); err != nil {
		return nil, reworded(err, func(message string) string {
			return fmt.Sprintf("%s in the record, but the engine could not confirm that namespace %s's OIDC service took it: %s. To finish, run autark8s-dev service start oidc --namespace %s",
				changed, name, message, name)
		})
	}
	return e.Users(ctx, name)
}

// AddUser adds a user to a namespace's OIDC service. One it holds with the same roles and email is answered as it is,
// and with others refused.
func (e *Engine) AddUser(ctx context.Context, name, user string, spec protocol.UserSpec) ([]protocol.User, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	asked, err := oidcUser(user, spec)
	if err != nil {
		return nil, err
	}
	return e.changeUsers(ctx, name, "user "+user+" is added", func(held []oidcUserRecord) error {
		i := slices.IndexFunc(held, func(u oidcUserRecord) bool { return u.Name == user })
		switch {
		case i < 0:
			return e.store.inTx(ctx, func(tx storeTx) error { return tx.insertOIDCUser(ctx, name, asked) })
		case !slices.Equal(held[i].Roles, asked.Roles) || held[i].Email != asked.Email:
			return fail(protocol.CodeConflict, "namespace %s holds a user named %s, with other roles or another email: remove it first with autark8s-dev user rm %s --namespace %s",
				name, user, user, name)
		}
		return nil
	})
}

// RemoveUser removes a user from a namespace's OIDC service. A user it does not hold is removed.
func (e *Engine) RemoveUser(ctx context.Context, name, user string) ([]protocol.User, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	if err := checkOIDCUserName(user); err != nil {
		return nil, err
	}
	return e.changeUsers(ctx, name, "user "+user+" is removed", func([]oidcUserRecord) error {
		return e.store.inTx(ctx, func(tx storeTx) error {
			removed, err := tx.removeOIDCUser(ctx, name, user)
			if err == nil && !removed {
				serve.NothingRemoved(ctx)
			}
			return err
		})
	})
}
