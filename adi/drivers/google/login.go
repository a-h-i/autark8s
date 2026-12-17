// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package google

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"cloud.google.com/go/auth"
	googlecredentials "cloud.google.com/go/auth/credentials"
	"google.golang.org/api/dns/v1"

	"github.com/a-h-i/autark8s/adi/sdk"
)

// login gives the account's credentials. It reaches Google on the first call to Cloud DNS.
func login(config string, client *http.Client) (*auth.Credentials, error) {
	if config == "" {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential credentials_json is missing")
	}
	var file struct {
		Type   googlecredentials.CredType `json:"type"`
		Source map[string]any             `json:"credential_source"`
	}
	if json.Unmarshal([]byte(config), &file) != nil {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential credentials_json is not a JSON object")
	}
	if file.Type != googlecredentials.ServiceAccount && file.Type != googlecredentials.ExternalAccount {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the type in the credential credentials_json must be service_account or external_account")
	}
	for source := range file.Source {
		if source != "file" && source != "format" {
			return nil, sdk.Errorf(sdk.InvalidArgument, "the credential_source in the credential credentials_json must be a file")
		}
	}
	given, err := googlecredentials.NewCredentialsFromJSON(file.Type, []byte(config), &googlecredentials.DetectOptions{
		Scopes: []string{dns.CloudPlatformScope}, Client: client,
	})
	if err != nil {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential credentials_json is not a complete %s configuration", file.Type)
	}
	return auth.NewCredentials(&auth.CredentialsOptions{TokenProvider: account{given}}), nil
}

// account gives tokens, and the protocol's errors where a login fails.
type account struct{ auth.TokenProvider }

func (a account) Token(ctx context.Context) (*auth.Token, error) {
	token, err := a.TokenProvider.Token(ctx)
	if err != nil {
		return nil, loginFailure(err)
	}
	return token, nil
}

var (
	loginStatus = regexp.MustCompile(`status code (\d{3})`)
	loginReason = regexp.MustCompile(`"(?:error_description|message)"\s*:\s*("(?:[^"\\]|\\.)*")`)
)

// loginFailure names no value of the credentials: the auth library's own text can hold a path or a response's body.
func loginFailure(err error) *sdk.Error {
	status, said := 0, err.Error()
	var refused *auth.Error
	if errors.As(err, &refused) && refused.Response != nil {
		status, said = refused.Response.StatusCode, string(refused.Body)
	} else if found := loginStatus.FindStringSubmatch(said); found != nil {
		status, _ = strconv.Atoi(found[1])
	}
	var file *fs.PathError
	var call *url.Error
	var network net.Error
	switch {
	case errors.As(err, &file):
		return sdk.Errorf(sdk.InvalidArgument, "the token file that credentials_json names can't be read: %v", file.Err)
	case isTemporaryStatus(status), status == 0 && (errors.As(err, &call) || errors.As(err, &network)), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return sdk.Errorf(sdk.Unavailable, "Google can't log the account in for now")
	case status == 0:
		return sdk.Errorf(sdk.InvalidArgument, "the key or the token of credentials_json can't be read")
	}
	reason := ""
	if found := loginReason.FindStringSubmatch(said); found != nil {
		_ = json.Unmarshal([]byte(found[1]), &reason)
	}
	return sdk.Errorf(sdk.Unauthenticated, "Google refused the account: %s", cmp.Or(reason, http.StatusText(status)))
}
