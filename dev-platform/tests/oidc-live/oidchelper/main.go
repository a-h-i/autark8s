// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command oidchelper plays the browser and the client of an OIDC sign-in for the live proof, with the system's roots
// and resolver. Usage:
//
//	oidchelper signin <issuer> <name>           sign in by the code flow with PKCE, hold the ID token to the key set and the
//	                                            userinfo endpoint to it, and print {"token","claims"}
//	oidchelper wrong-verifier <issuer> <name>   the same, with another verifier in the token request
//	oidchelper verify <issuer> <token file>     fail unless the issuer's key set verifies the token
//	oidchelper key <issuer>                     print the issuer's one public key, in PEM
//	oidchelper grants <issuer> <name>           fail when another grant than the code flow's answers a token for a user's name
package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"
)

const (
	clientID = "oidc-live"
	redirect = "http://localhost:18000/callback"
)

// browser follows no redirect, since the proof reads the code in the one to the client.
var browser = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// metadata is what a client reads of an issuer's discovery document.
type metadata struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	UserInfo      string `json:"userinfo_endpoint"`
	Keys          string `json:"jwks_uri"`
}

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	if len(args) < 2 {
		log.Print("usage: oidchelper signin|wrong-verifier|grants <issuer> <name> | verify <issuer> <token file> | key <issuer>")
		os.Exit(2)
	}
	m, err := discover(args[1])
	if err != nil {
		log.Fatal(err)
	}
	switch {
	case args[0] == "signin" && len(args) == 3:
		err = signIn(m, args[2])
	case args[0] == "wrong-verifier" && len(args) == 3:
		var tokens map[string]any
		if tokens, err = codeFlow(m, args[2], "nonce", true); err == nil {
			err = fmt.Errorf("a wrong verifier got %d answers", len(tokens))
		}
	case args[0] == "verify" && len(args) == 3:
		var token []byte
		if token, err = os.ReadFile(args[2]); err == nil {
			_, err = verify(m, strings.TrimSpace(string(token)))
		}
	case args[0] == "key" && len(args) == 2:
		err = printKey(m)
	case args[0] == "grants" && len(args) == 3:
		err = grants(m, args[2])
	default:
		err = errors.New("wrong use")
	}
	if err != nil {
		log.Fatal(err)
	}
}

// getJSON reads a JSON answer, and fails unless it is 200.
func getJSON(request *http.Request, into any) error {
	answer, err := browser.Do(request)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(io.LimitReader(answer.Body, 1<<20))
	if err != nil {
		return err
	}
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s: %s", request.URL.Path, answer.Status, body)
	}
	return json.Unmarshal(body, into)
}

func get(address string) *http.Request {
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, address, nil)
	if err != nil {
		log.Fatal(err)
	}
	return request
}

func post(address string, form url.Values) *http.Request {
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		log.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

// discover reads an issuer's discovery document, and holds it to the issuer's URL as a client does.
func discover(issuer string) (metadata, error) {
	var m metadata
	if err := getJSON(get(issuer+"/.well-known/openid-configuration"), &m); err != nil {
		return m, err
	}
	if m.Issuer != issuer {
		return m, fmt.Errorf("the document is of issuer %s, not %s", m.Issuer, issuer)
	}
	return m, nil
}

// codeFlow signs a name in at the sign-in page and answers the token endpoint's answer for the code.
func codeFlow(m metadata, name, nonce string, wrongVerifier bool) (map[string]any, error) {
	verifier := rand.Text() + rand.Text()
	challenge := sha256.Sum256([]byte(verifier))
	state := rand.Text()
	page := m.Authorization + "?" + url.Values{"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {redirect},
		"scope": {"openid profile email"}, "state": {state}, "nonce": {nonce},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}.Encode()
	shown, err := browser.Do(get(page))
	if err != nil {
		return nil, err
	}
	html, err := io.ReadAll(shown.Body)
	_ = shown.Body.Close()
	if err != nil || shown.StatusCode != http.StatusOK || !strings.Contains(string(html), `name="username"`) {
		return nil, fmt.Errorf("the sign-in page answered %s, %v", shown.Status, err)
	}
	answer, err := browser.Do(post(page, url.Values{"username": {name}, "claims": {""}}))
	if err != nil {
		return nil, err
	}
	_ = answer.Body.Close()
	back, err := url.Parse(answer.Header.Get("Location"))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(back.String(), redirect) || back.Query().Get("state") != state || back.Query().Get("code") == "" {
		return nil, fmt.Errorf("the sign-in answered %s to %s", answer.Status, back.Redacted())
	}
	if wrongVerifier {
		verifier = rand.Text() + rand.Text()
	}
	var tokens map[string]any
	return tokens, getJSON(post(m.Token, url.Values{"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")},
		"client_id": {clientID}, "redirect_uri": {redirect}, "code_verifier": {verifier}}), &tokens)
}

// publicKey reads the issuer's one key, and its ID.
func publicKey(m metadata) (*rsa.PublicKey, string, error) {
	var set struct {
		Keys []struct{ Kid, N, E string }
	}
	if err := getJSON(get(m.Keys), &set); err != nil {
		return nil, "", err
	}
	if len(set.Keys) != 1 {
		return nil, "", fmt.Errorf("the key set holds %d keys", len(set.Keys))
	}
	n, nErr := base64.RawURLEncoding.DecodeString(set.Keys[0].N)
	e, eErr := base64.RawURLEncoding.DecodeString(set.Keys[0].E)
	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}, set.Keys[0].Kid, errors.Join(nErr, eErr)
}

// verify holds a token to the issuer's key set, its URL and its time, and answers its claims.
func verify(m metadata, token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a signed token")
	}
	var header struct{ Alg, Kid string }
	var claims map[string]any
	for i, into := range []any{&header, &claims} {
		text, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(text, into); err != nil {
			return nil, err
		}
	}
	key, id, err := publicKey(m)
	if err != nil {
		return nil, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, err
	}
	if header.Alg != "RS256" || header.Kid != id {
		return nil, fmt.Errorf("it is signed with %s by key %s, and the key set holds %s", header.Alg, header.Kid, id)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], signature); err != nil {
		return nil, err
	}
	if ends, ok := claims["exp"].(float64); !ok || time.Now().After(time.Unix(int64(ends), 0)) {
		return nil, fmt.Errorf("it ended at %v", claims["exp"])
	}
	if claims["iss"] != m.Issuer {
		return nil, fmt.Errorf("it is of issuer %v", claims["iss"])
	}
	return claims, nil
}

func signIn(m metadata, name string) error {
	nonce := rand.Text()
	tokens, err := codeFlow(m, name, nonce, false)
	if err != nil {
		return err
	}
	token, _ := tokens["id_token"].(string)
	claims, err := verify(m, token)
	if err != nil {
		return fmt.Errorf("the ID token: %w", err)
	}
	if claims["aud"] != clientID || claims["nonce"] != nonce {
		return fmt.Errorf("the ID token is for %v, with nonce %v", claims["aud"], claims["nonce"])
	}
	access, _ := tokens["access_token"].(string)
	request := get(m.UserInfo)
	request.Header.Set("Authorization", "Bearer "+access)
	var info map[string]any
	if err := getJSON(request, &info); err != nil {
		return err
	}
	for _, claim := range []string{"sub", "preferred_username", "roles", "email", "email_verified"} {
		if !reflect.DeepEqual(claims[claim], info[claim]) {
			return fmt.Errorf("the ID token's %s is %v, and the userinfo endpoint's %v", claim, claims[claim], info[claim])
		}
	}
	for _, ours := range []string{"iss", "aud", "nonce", "iat", "nbf", "exp", "jti"} {
		delete(claims, ours)
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"token": token, "claims": claims})
}

func printKey(m metadata) error {
	key, _, err := publicKey(m)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return err
	}
	return pem.Encode(os.Stdout, &pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

// grants asks for a token by each other grant the mock server takes, as a user it holds.
func grants(m metadata, name string) error {
	encode := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	forged := encode(`{"alg":"HS256"}`) + "." + encode(`{"sub":"`+name+`","roles":["admin"],"scope":"openid"}`) + "." + encode("forged")
	for _, form := range []url.Values{
		{"grant_type": {"client_credentials"}},
		{"grant_type": {"password"}, "username": {name}, "password": {"any"}},
		{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {forged}},
		{"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "subject_token": {forged}, "audience": {clientID},
			"subject_token_type": {"urn:ietf:params:oauth:token-type:access_token"}},
	} {
		form.Set("scope", "openid")
		form.Set("subject", name)
		request := post(m.Token, form)
		request.SetBasicAuth(clientID, "any")
		answer, err := browser.Do(request)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(answer.Body)
		_ = answer.Body.Close()
		if err != nil {
			return err
		}
		fmt.Printf("%s: %s\n", form.Get("grant_type"), answer.Status)
		if answer.StatusCode < 400 || strings.Contains(string(body), "_token\"") {
			return fmt.Errorf("the grant %s answered a token", form.Get("grant_type"))
		}
	}
	return nil
}
