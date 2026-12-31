// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package release_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// fakeRegistry holds acme/platform:v1.2.3 at digest. It asks for a token when challenge is set, where REALM is its own
// token service, which gives out token for the scope of that artifact and answers status.
type fakeRegistry struct {
	digest, challenge, token string
	status                   int
}

// artifact starts the registry and returns the artifact's address there.
func (f fakeRegistry) artifact(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if q := r.URL.Query(); q.Get("service") != "mirror" || q.Get("scope") != "repository:acme/platform:pull" {
				t.Errorf("the token was asked for with %s", r.URL.RawQuery)
			}
			w.WriteHeader(f.status)
			fmt.Fprint(w, f.token)
		case r.Method != http.MethodHead:
			w.WriteHeader(http.StatusMethodNotAllowed)
		case f.challenge != "" && r.Header.Get("Authorization") != "Bearer anonymous":
			w.Header().Set("Www-Authenticate", strings.ReplaceAll(f.challenge, "REALM", "http://"+r.Host+"/token"))
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path != "/v2/acme/platform/manifests/v1.2.3":
			w.WriteHeader(http.StatusNotFound)
		case f.digest != "":
			w.Header().Set("Docker-Content-Digest", f.digest)
		}
	}))
	t.Cleanup(server.Close)
	return "oci://" + strings.TrimPrefix(server.URL, "http://") + "/acme/platform"
}

const challenge = `Bearer realm="REALM",service="mirror",scope="repository:acme/platform:pull"`

func TestTheRegistryGivesTheDigestATagNames(t *testing.T) {
	want := digestOf("v1.2.3")
	for name, f := range map[string]fakeRegistry{
		"open to anyone":                {digest: want},
		"open to an anonymous one":      {digest: want, challenge: challenge, token: `{"token": "anonymous"}`, status: http.StatusOK},
		"a token named as OAuth has it": {digest: want, challenge: challenge, token: `{"access_token": "anonymous"}`, status: http.StatusOK},
	} {
		if got, err := (release.Registry{}).Digest(f.artifact(t), "v1.2.3", true); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %s", name, got, err, want)
		}
	}
}

func TestTheRegistryIsAskedOverHTTPSUnlessTheArtifactIsInsecure(t *testing.T) {
	_, err := release.Registry{}.Digest(fakeRegistry{digest: digestOf("v1.2.3")}.artifact(t), "v1.2.3", false)
	if !errors.Is(err, http.ErrSchemeMismatch) {
		t.Errorf("error %v, want %v", err, http.ErrSchemeMismatch)
	}
}

func TestARegistryThatGivesNoDigestSaysWhy(t *testing.T) {
	digest := digestOf("v1.2.3")
	for name, c := range map[string]struct {
		registry  fakeRegistry
		tag, want string
	}{
		"no such tag":           {fakeRegistry{digest: digest}, "v9.9.9", "/acme/platform:v9.9.9: the registry answered 404 Not Found"},
		"no digest":             {fakeRegistry{}, "v1.2.3", "/acme/platform:v1.2.3: the registry sent no digest"},
		"a password":            {fakeRegistry{challenge: `Basic realm="REALM"`}, "v1.2.3", "the registry asks for credentials (\"Basic realm="},
		"no token service":      {fakeRegistry{challenge: `Bearer service="mirror"`}, "v1.2.3", `the registry asks for credentials ("Bearer service=\"mirror\"")`},
		"a token refused":       {fakeRegistry{challenge: challenge, token: `{"token": "anonymous"}`, status: http.StatusForbidden}, "v1.2.3", "the registry's token service answered 403 Forbidden"},
		"no token in the reply": {fakeRegistry{challenge: challenge, token: "sign in", status: http.StatusOK}, "v1.2.3", "the registry's token service answered 200 OK"},
	} {
		if _, err := (release.Registry{}).Digest(c.registry.artifact(t), c.tag, true); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one saying %q", name, err, c.want)
		}
	}
}

func TestOnlyAnOCIAddressHasADigest(t *testing.T) {
	for _, artifact := range []string{"https://registry.example.com/acme/platform", "oci:///acme/platform", "oci://%zz"} {
		_, err := release.Registry{}.Digest(artifact, "v1.2.3", false)
		if want := fmt.Sprintf("%q is not an oci:// address", artifact); err == nil || err.Error() != want {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}
