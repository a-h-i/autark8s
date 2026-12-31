// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package route53 is the ADI driver for Amazon Route 53's public hosted zones.
package route53

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/ratelimit"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/route53"

	"github.com/a-h-i/autark8s/adi/sdk"
)

type settings struct {
	// Region picks the AWS partition and the STS endpoint: Route 53 and IAM have one endpoint for a partition.
	Region string `json:"region" adi:"optional" help:"AWS region, which picks the partition and where a role is taken; us-east-1 when absent"`
}

const defaultRegion = "us-east-1"

// Driver is the Route 53 driver at a version.
func Driver(version string) sdk.Driver { return driver(version, nil) }

// driver reaches AWS through client, or through the AWS SDK's own when it is nil.
func driver(version string, client aws.HTTPClient) sdk.Driver {
	return sdk.Driver{
		Name:        "route53",
		Version:     version,
		Description: sdk.Describe(settings{}, credentials{}, "access key", "role"),
		Capabilities: func(map[string]any) ([]string, error) {
			return []string{sdk.Zones, sdk.WriterGrants, sdk.AtomicBatch}, nil
		},
		Open: func(_ context.Context, given map[string]any, secrets map[string]string) (sdk.Provider, error) {
			var s settings
			if err := sdk.Decode(given, &s); err != nil {
				return nil, err
			}
			var c credentials
			if err := sdk.Decode(secrets, &c); err != nil {
				return nil, err
			}
			config := aws.Config{
				Region: cmp.Or(s.Region, defaultRegion), HTTPClient: client,
				Retryer: func() aws.Retryer { return patient(8) },
			}
			var err error
			if config.Credentials, err = login(c, config); err != nil {
				return nil, err
			}
			return &provider{dns: route53.NewFromConfig(config), iam: iam.NewFromConfig(config)}, nil
		},
	}
}

type provider struct {
	dns *route53.Client
	iam *iam.Client
}

const (
	// maxWait is the longest wait before a retry.
	maxWait = 2 * time.Second
	// lastCall is how long the last retry has before the operation's time limit. AWS answers sooner.
	lastCall = 2 * time.Second
)

// patience is a retryer that gives up while the operation still has time to say why.
type patience struct{ aws.RetryerV2 }

func patient(attempts int) aws.Retryer {
	return patience{retry.NewStandard(func(o *retry.StandardOptions) {
		o.MaxAttempts, o.MaxBackoff, o.RateLimiter = attempts, maxWait, ratelimit.None
	})}
}

var errNoTime = errors.New("no time is left for another try")

func (p patience) GetRetryToken(ctx context.Context, failure error) (func(error) error, error) {
	if limit, limited := ctx.Deadline(); limited && time.Until(limit) < maxWait+lastCall {
		return nil, errNoTime
	}
	return p.RetryerV2.GetRetryToken(ctx, failure)
}
