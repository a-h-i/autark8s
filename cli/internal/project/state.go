// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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

// Backends names the OpenTofu state backends a cluster's state can be kept in.
var Backends = []string{"s3"}

// S3State is state kept in an S3-compatible bucket: its name, its endpoint's https URL and its region.
type S3State struct {
	Bucket   string `yaml:"bucket"`
	Endpoint string `yaml:"endpoint"`
	Region   string `yaml:"region"`
}

func (s S3State) validate() error {
	if !bucketPattern.MatchString(s.Bucket) {
		return fmt.Errorf("bucket %q: 3 to 63 lower-case letters, digits, dots and hyphens, starting and ending with a letter or digit", s.Bucket)
	}
	if err := checkRegion(s.Region); err != nil {
		return err
	}
	if u, err := url.Parse(s.Endpoint); err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(s.Endpoint, "\"$") {
		return fmt.Errorf("endpoint %q: an https URL, without quotes or dollar signs", s.Endpoint)
	}
	return nil
}

// StateBackend is where one cluster's OpenTofu state is kept: exactly one backend, named by its key.
type StateBackend struct {
	S3 *S3State `yaml:"s3"`
}

// Empty says no backend is named.
func (b StateBackend) Empty() bool { return b.S3 == nil }

func (b StateBackend) validate() error {
	if b.S3 == nil {
		return fmt.Errorf("no state backend: one of %s", strings.Join(Backends, ", "))
	}
	return b.S3.validate()
}

// StateSettings is the project file's state block: the backend a new cluster takes when it is given none.
type StateSettings struct {
	Default *StateBackend `yaml:"default"`
}

// ParseState reads the state block of the settings, and refuses the flat block of v0.1.0, which autark8s update moves.
func ParseState(settings *yamledit.Node) (StateSettings, error) {
	var file struct {
		State any `yaml:"state"`
	}
	if err := settings.Decode(&file); err != nil || file.State == nil {
		return StateSettings{}, err
	}
	state, ok := file.State.(map[string]any)
	if !ok {
		return StateSettings{}, errors.New("state is a mapping")
	}
	for _, key := range slices.Sorted(maps.Keys(state)) {
		if key != "default" {
			return StateSettings{}, fmt.Errorf("state.%s: the state's settings are under state.default.s3; run autark8s update, which moves them", key)
		}
	}
	if state["default"] == nil {
		return StateSettings{}, nil
	}
	backend, ok := state["default"].(map[string]any)
	if !ok || len(backend) != 1 {
		return StateSettings{}, fmt.Errorf("state.default: a state backend is one key, its name: one of %s", strings.Join(Backends, ", "))
	}
	for key := range backend {
		if !slices.Contains(Backends, key) {
			return StateSettings{}, fmt.Errorf("state.default: %s is not a state backend: one of %s", key, strings.Join(Backends, ", "))
		}
	}
	var stated struct {
		State StateSettings `yaml:"state"`
	}
	err := settings.Decode(&stated)
	return stated.State, err
}
