// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package azure

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type credentials struct {
	TenantID       string `json:"tenant_id" help:"Tenant ID of the service principal"`
	ClientID       string `json:"client_id" help:"Application (client) ID of the service principal"`
	secretLogin    `type:"client secret"`
	federatedLogin `type:"federated token"`
}

type secretLogin struct {
	ClientSecret string `json:"client_secret" help:"Client secret of the service principal"`
}

type federatedLogin struct {
	FederatedTokenFile string `json:"federated_token_file" help:"Path of a file with an OIDC token that the service principal trusts"`
}

// login gives the service principal's credential. It reaches Microsoft Entra ID on the first call to Azure.
func login(c credentials, options policy.ClientOptions) (azcore.TokenCredential, error) {
	if (c.ClientSecret == "") == (c.FederatedTokenFile == "") {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credentials must have exactly one of client_secret and federated_token_file")
	}
	var credential azcore.TokenCredential
	var err error
	if c.FederatedTokenFile == "" {
		credential, err = azidentity.NewClientSecretCredential(c.TenantID, c.ClientID, c.ClientSecret,
			&azidentity.ClientSecretCredentialOptions{ClientOptions: options})
	} else {
		read := func(context.Context) (string, error) { return readToken(c.FederatedTokenFile) }
		credential, err = azidentity.NewClientAssertionCredential(c.TenantID, c.ClientID, read,
			&azidentity.ClientAssertionCredentialOptions{ClientOptions: options})
		credential = federated{credential, c.FederatedTokenFile}
	}
	if err != nil {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credentials: %v", err)
	}
	return credential, nil
}

// federated is a credential that says so when its token file is why a login fails: azidentity's error drops the cause.
type federated struct {
	azcore.TokenCredential
	file string
}

func (f federated) GetToken(ctx context.Context, options policy.TokenRequestOptions) (azcore.AccessToken, error) {
	token, err := f.TokenCredential.GetToken(ctx, options)
	if err != nil {
		if _, unreadable := readToken(f.file); unreadable != nil {
			return token, unreadable
		}
	}
	return token, err
}

// readToken reads the file on each login, since whoever issues the token rotates it.
func readToken(file string) (string, error) {
	text, err := os.ReadFile(file)
	var path *fs.PathError
	switch token := strings.TrimSpace(string(text)); {
	case errors.As(err, &path):
		return "", tokenFileError("can't be read: " + path.Err.Error())
	case err != nil:
		return "", tokenFileError("can't be read")
	case token == "":
		return "", tokenFileError("is empty")
	default:
		return token, nil
	}
}

// tokenFileError is what is wrong with the federated token's file. It does not name the file, which is a credential's
// value.
type tokenFileError string

func (e tokenFileError) Error() string {
	return "the file of the credential federated_token_file " + string(e)
}

// NonRetriable keeps the Azure SDK from trying again.
func (tokenFileError) NonRetriable() {}
