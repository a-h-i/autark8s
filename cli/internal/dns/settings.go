// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// providerByHand is the page that says how to state a provider without a command.
var providerByHand = release.DocsURL("") + "/project/dns/#a-provider-by-hand"

// Settings are the settings a driver takes. No error of it holds a value that was given.
type Settings struct {
	takes       []*adiv1.Setting
	credentials map[string]*adiv1.CredentialField
}

// Settings asks the driver which settings it takes. It refuses a driver too old to say so, and a type of setting it does not know.
func (d *Driver) Settings(ctx context.Context) (Settings, error) {
	answer, err := d.describe(ctx, providerByHand)
	if err != nil {
		return Settings{}, err
	}
	for _, s := range answer.GetSettings() {
		if !slices.Contains([]string{sdk.String, sdk.Number, sdk.MultilineText}, s.GetDataType()) {
			return Settings{}, fmt.Errorf("the setting %s of %s has the type %q, which this autark8s does not know: state the provider by hand: %s", printable.Text(s.GetName()), Executable(d.Name), s.GetDataType(), providerByHand)
		}
	}
	return Settings{answer.GetSettings(), Accepted{answer.GetCredentialTypes()}.fields()}, nil
}

// All are the settings in the order to ask for them.
func (s Settings) All() []*adiv1.Setting { return s.takes }

// Parse reads the settings that are given, each by its type, and refuses a name the driver does not take. An empty one is left out.
func (s Settings) Parse(given map[string]string) (map[string]any, error) {
	values := map[string]any{}
	var stops []error
	for _, name := range slices.Sorted(maps.Keys(given)) {
		i := slices.IndexFunc(s.takes, func(t *adiv1.Setting) bool { return t.GetName() == name })
		switch {
		case i < 0 && s.credentials[name] != nil:
			stops = append(stops, fmt.Errorf("--setting: %s is a credential: give it with --credentials", printable.Text(name)))
		case i < 0:
			stops = append(stops, fmt.Errorf("--setting: the driver does not take %q: it takes %s", printable.Text(name), s))
		case given[name] != "":
			value, err := ParseSetting(s.takes[i], given[name])
			if err != nil {
				stops = append(stops, fmt.Errorf("--setting %s: %w", name, err))
			}
			values[name] = value
		}
	}
	return values, errors.Join(stops...)
}

// ParseSetting is the text as the setting's type has it.
func ParseSetting(s *adiv1.Setting, text string) (any, error) {
	switch s.GetDataType() {
	case sdk.Number:
		if n, err := strconv.Atoi(text); err == nil {
			return n, nil
		}
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, errors.New("it is a number")
		}
		return n, nil
	case sdk.String:
		if strings.ContainsAny(text, "\r\n") {
			return nil, errors.New("it is one line")
		}
	}
	return text, nil
}

// Missing are the settings that the driver must have and values lacks, each as the flag that gives it.
func (s Settings) Missing(values map[string]any) []string {
	var missing []string
	for _, t := range s.takes {
		if _, ok := values[t.GetName()]; t.GetRequired() && !ok {
			missing = append(missing, fmt.Sprintf("--setting %s=<%s>", printable.Text(t.GetName()), printable.Text(t.GetHelp())))
		}
	}
	return missing
}

// String names every setting.
func (s Settings) String() string {
	var names []string
	for _, t := range s.takes {
		name := printable.Text(t.GetName())
		if !t.GetRequired() {
			name += " (optional)"
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
