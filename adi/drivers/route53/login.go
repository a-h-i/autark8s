// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package route53

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	awscredentials "github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type credentials struct {
	accessKey   `type:"access key"`
	webIdentity `type:"role"`
}

type accessKey struct {
	AccessKeyID     string `json:"access_key_id" help:"Access key ID of the IAM user"`
	SecretAccessKey string `json:"secret_access_key" help:"Secret access key of the IAM user"`
}

type webIdentity struct {
	RoleARN              string `json:"role_arn" help:"ARN of the IAM role to take"`
	WebIdentityTokenFile string `json:"web_identity_token_file" help:"Path of a file with an OIDC token that the role trusts"`
}

// login gives the account's credentials. A role is taken on the first call to AWS, and again when its session ends.
func login(c credentials, config aws.Config) (aws.CredentialsProvider, error) {
	key, role := c.AccessKeyID != "" || c.SecretAccessKey != "", c.RoleARN != "" || c.WebIdentityTokenFile != ""
	if key == role {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credentials must be either access_key_id and secret_access_key, or role_arn and web_identity_token_file")
	}
	needed := []struct{ name, value string }{{"access_key_id", c.AccessKeyID}, {"secret_access_key", c.SecretAccessKey}}
	if role {
		needed = []struct{ name, value string }{{"role_arn", c.RoleARN}, {"web_identity_token_file", c.WebIdentityTokenFile}}
	}
	for _, credential := range needed {
		if credential.value == "" {
			return nil, sdk.Errorf(sdk.InvalidArgument, "the credential %s is missing", credential.name)
		}
	}
	if key {
		return awscredentials.NewStaticCredentialsProvider(c.AccessKeyID, c.SecretAccessKey, ""), nil
	}
	if !arn.IsARN(c.RoleARN) {
		return nil, sdk.Errorf(sdk.InvalidArgument, "the credential role_arn is not an ARN")
	}
	config.Retryer = func() aws.Retryer { return patient(3) }
	return aws.NewCredentialsCache(roleLogin{stscreds.NewWebIdentityRoleProvider(
		sts.NewFromConfig(config), c.RoleARN, tokenFile(c.WebIdentityTokenFile),
		func(o *stscreds.WebIdentityRoleOptions) { o.RoleSessionName = "autark8s-dns-route53" },
	)}), nil
}

// roleLogin marks its failures, so they are told from those of the call that needed the login.
type roleLogin struct{ aws.CredentialsProvider }

func (l roleLogin) Retrieve(ctx context.Context) (aws.Credentials, error) {
	taken, err := l.CredentialsProvider.Retrieve(ctx)
	if err != nil {
		return taken, loginError{err}
	}
	return taken, nil
}

type loginError struct{ error }

func (e loginError) Unwrap() error { return e.error }

// RetryableError keeps the AWS SDK from trying the call again: the login had its own retries.
func (loginError) RetryableError() bool { return false }

// tokenFile reads the file on each login, since whoever issues the token rotates it.
type tokenFile string

func (f tokenFile) GetIdentityToken() ([]byte, error) {
	text, err := os.ReadFile(string(f))
	var path *fs.PathError
	switch token := strings.TrimSpace(string(text)); {
	case errors.As(err, &path):
		return nil, tokenFileError("can't be read: " + path.Err.Error())
	case err != nil:
		return nil, tokenFileError("can't be read")
	case token == "":
		return nil, tokenFileError("is empty")
	default:
		return []byte(token), nil
	}
}

// tokenFileError is what is wrong with the token's file. It does not name the file, which is a credential's value.
type tokenFileError string

func (e tokenFileError) Error() string {
	return "the file of the credential web_identity_token_file " + string(e)
}
