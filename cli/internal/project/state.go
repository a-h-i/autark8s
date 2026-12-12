// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionPattern = regexp.MustCompile(`^[a-z][a-z0-9-.]*$`)
)

// checkRegion refuses a region's name that is not lower-case letters, digits, dashes and dots.
func checkRegion(region string) error {
	if !regionPattern.MatchString(region) {
		return fmt.Errorf("region %q: lower-case letters, digits, dashes and dots, starting with a letter", region)
	}
	return nil
}

// stateLocation is where the clusters' OpenTofu state is kept: an S3-compatible bucket, its region
// and its endpoint's https URL.
type stateLocation struct {
	bucket, region, endpoint string
}

func (s stateLocation) validate() error {
	if !bucketPattern.MatchString(s.bucket) {
		return fmt.Errorf("bucket %q: 3 to 63 lower-case letters, digits, dots and hyphens, starting and ending with a letter or digit", s.bucket)
	}
	if err := checkRegion(s.region); err != nil {
		return err
	}
	if u, err := url.Parse(s.endpoint); err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(s.endpoint, "\"$") {
		return fmt.Errorf("endpoint %q: an https URL, without quotes or dollar signs", s.endpoint)
	}
	return nil
}

// SetState sets where every cluster's OpenTofu state is kept, in the project file at root: an
// S3-compatible bucket, its region and its endpoint's https URL.
func SetState(root, bucket, region, endpoint string) error {
	if err := (stateLocation{bucket, region, endpoint}).validate(); err != nil {
		return err
	}
	return editProject(root, func(file *yaml.Node) error {
		for _, kv := range [][2]string{{"bucket", bucket}, {"region", region}, {"endpoint", endpoint}} {
			if err := setIn(file, []string{"state", kv[0]}, kv[1]); err != nil {
				return err
			}
		}
		return nil
	})
}
