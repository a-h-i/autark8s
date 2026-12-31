// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// registry.go reads an OCI artifact's digest from its registry, for the pins that carry one.

package release

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Digests reads the digest an OCI artifact's tag points at; insecure reads it over plain HTTP.
type Digests interface {
	Digest(artifact, tag string, insecure bool) (string, error)
}

// Registry reads digests from an OCI registry, over HTTPS unless the artifact is insecure, with an anonymous bearer token when it asks for one.
type Registry struct{}

var bearer = regexp.MustCompile(`(\w+)="([^"]*)"`)

// Digest returns the digest of the manifest the artifact's tag points at.
func (Registry) Digest(artifact, tag string, insecure bool) (string, error) {
	u, err := url.Parse(artifact)
	if err != nil || u.Scheme != "oci" || u.Host == "" {
		return "", fmt.Errorf("%q is not an oci:// address", artifact)
	}
	scheme := "https"
	if insecure {
		scheme = "http"
	}
	manifest := fmt.Sprintf("%s://%s/v2/%s/manifests/%s", scheme, u.Host, strings.TrimPrefix(u.Path, "/"), tag)
	resp, err := head(manifest, "")
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		token, err := fetchToken(resp.Header.Get("Www-Authenticate"))
		if err != nil {
			return "", fmt.Errorf("%s: %w", artifact, err)
		}
		if resp, err = head(manifest, token); err != nil {
			return "", err
		}
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s:%s: the registry answered %s", artifact, tag, resp.Status)
	}
	digest := resp.Header.Get("Docker-Content-Digest")
	if !strings.HasPrefix(digest, "sha256:") {
		return "", fmt.Errorf("%s:%s: the registry sent no digest", artifact, tag)
	}
	return digest, nil
}

// head sends a HEAD request for a manifest, with the bearer token when there is one.
func head(address, token string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodHead, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	return resp, nil
}

// fetchToken gets an anonymous bearer token from the realm a 401 answer's challenge names.
func fetchToken(challenge string) (string, error) {
	params := map[string]string{}
	for _, m := range bearer.FindAllStringSubmatch(challenge, -1) {
		params[m[1]] = m[2]
	}
	if !strings.HasPrefix(challenge, "Bearer ") || params["realm"] == "" {
		return "", fmt.Errorf("the registry asks for credentials (%q)", challenge)
	}
	q := url.Values{"service": {params["service"]}, "scope": {params["scope"]}}
	resp, err := http.Get(params["realm"] + "?" + q.Encode())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
		return "", fmt.Errorf("the registry's token service answered %s", resp.Status)
	}
	if body.Token != "" {
		return body.Token, nil
	}
	return body.AccessToken, nil
}
