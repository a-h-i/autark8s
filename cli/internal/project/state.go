// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"
	"regexp"
)

var (
	stateBucket   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	stateRegion   = regexp.MustCompile(`^[a-z][a-z0-9.-]*$`)
	stateEndpoint = regexp.MustCompile(`^https://[^/\s"$]+`)
)

// SetState sets where every cluster's OpenTofu state is kept, in the project file at root: an
// S3-compatible bucket, its region and its endpoint's https URL.
func SetState(root, bucket, region, endpoint string) error {
	switch {
	case !stateBucket.MatchString(bucket):
		return fmt.Errorf("%q is not a bucket's name: 3 to 63 lower-case letters, digits, dots and hyphens", bucket)
	case !stateRegion.MatchString(region):
		return fmt.Errorf("%q is not a region: lower-case letters, digits, dots and hyphens", region)
	case !stateEndpoint.MatchString(endpoint):
		return fmt.Errorf("%q is not the https URL of an S3 endpoint", endpoint)
	}
	for _, kv := range [][2]string{{"bucket", bucket}, {"region", region}, {"endpoint", endpoint}} {
		if err := setValue(root, []string{"state", kv[0]}, kv[1]); err != nil {
			return err
		}
	}
	return nil
}
