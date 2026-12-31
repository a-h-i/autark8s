// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package fake is a driver whose provider is a JSON file, so its zones outlive an exec call.
package fake

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// Token is the one credential the provider takes, under the key token.
const Token = "sentinel-token-of-the-fake-provider"

// Settings are the fake driver's settings.
type Settings struct {
	// State is the provider's file.
	State string `json:"state"`
	// Declares are the capabilities the driver declares, with spaces between them.
	Declares string `json:"declares"`
	// Panics makes records-list panic when it is not 0.
	Panics int `json:"panics"`
}

// State is what the provider holds.
type State struct {
	Zones map[string]*Zone `json:"zones"`
}

// Zone is a zone at the provider.
type Zone struct {
	Sets   []*adiv1.RecordSet `json:"sets"`
	Grants []Grant            `json:"grants"`
}

// Grant is a principal's right to write a zone.
type Grant struct {
	Principal string `json:"principal"`
	// Foreign says the driver did not make it.
	Foreign bool `json:"foreign"`
}

// Driver is the fake driver.
func Driver() sdk.Driver {
	return sdk.Driver{
		Name:    "fake",
		Version: "1.2.3",
		Description: &adiv1.DescribeResponse{
			Settings: []*adiv1.Setting{
				{Name: "state", DataType: sdk.String, Required: true, Help: "File that holds the provider's state"},
				{Name: "declares", DataType: sdk.String, Help: "Capabilities to declare, with spaces between them; none when absent"},
				{Name: "panics", DataType: sdk.Number, Help: "1 to make records-list panic; 0 when absent"},
			},
			CredentialTypes: []*adiv1.CredentialType{
				{Name: "token", Fields: []*adiv1.CredentialField{{Name: "token", DataType: sdk.String, Required: true, Help: "Token of the account"}}},
			},
		},
		Capabilities: func(settings map[string]any) ([]string, error) {
			var s Settings
			err := sdk.Decode(settings, &s)
			return strings.Fields(s.Declares), err
		},
		Open: func(_ context.Context, settings map[string]any, credentials map[string]string) (sdk.Provider, error) {
			var s Settings
			if err := sdk.Decode(settings, &s); err != nil {
				return nil, err
			}
			if s.State == "" || credentials["token"] == "" {
				return nil, sdk.Errorf(sdk.InvalidArgument, "the setting state or the credential token is missing")
			}
			if credentials["token"] != Token {
				return nil, sdk.Errorf(sdk.Unauthenticated, "the provider refused the token")
			}
			return &provider{path: s.State, panics: s.Panics != 0}, nil
		},
	}
}

// NewZone is an empty zone, with the sets a provider makes itself.
func NewZone(name string) *Zone {
	return &Zone{Sets: []*adiv1.RecordSet{
		{Name: name, Type: "SOA", Ttl: 3600, Values: []string{"ns1.fake.example. admin.fake.example. 1 3600 300 2419200 300"}},
		{Name: name, Type: "NS", Ttl: 3600, Values: []string{"ns1.fake.example.", "ns2.fake.example."}},
	}}
}

// Write puts the provider's state in its file.
func Write(path string, state State) error {
	text, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(path, text, 0o600)
}

// Read takes the provider's state from its file.
func Read(path string) (State, error) {
	state := State{}
	text, err := os.ReadFile(path)
	if err != nil {
		return state, err
	}
	return state, json.Unmarshal(text, &state)
}

type provider struct {
	path   string
	panics bool
	mu     sync.Mutex
}

// change runs edit on the state and writes it back, unless edit fails.
func (p *provider) change(edit func(*State) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	state, err := Read(p.path)
	if err != nil {
		return sdk.Errorf(sdk.Unavailable, "the provider's file: %v", err)
	}
	if err := edit(&state); err != nil {
		return err
	}
	return Write(p.path, state)
}

// zone runs use on a zone that must exist.
func (p *provider) zone(name string, use func(*Zone) error) error {
	return p.change(func(state *State) error {
		zone, ok := state.Zones[name]
		if !ok {
			return sdk.Errorf(sdk.NotFound, "there is no zone %s", name)
		}
		return use(zone)
	})
}

func (p *provider) Records(_ context.Context, name string) (sets []*adiv1.RecordSet, err error) {
	if p.panics {
		panic(Token)
	}
	err = p.zone(name, func(zone *Zone) error {
		sets = zone.Sets
		return nil
	})
	return sets, err
}

func (p *provider) Apply(_ context.Context, name string, changes []*adiv1.Change) error {
	return p.zone(name, func(zone *Zone) error {
		for _, change := range changes {
			target := sdk.Target(change)
			at := slices.IndexFunc(zone.Sets, func(set *adiv1.RecordSet) bool {
				return set.GetName() == target.GetName() && set.GetType() == target.GetType()
			})
			var current *adiv1.RecordSet
			if at >= 0 {
				current = zone.Sets[at]
			}
			step, err := sdk.Decide(current, change)
			switch {
			case err != nil:
				return err
			case step.Delete:
				zone.Sets = slices.Delete(zone.Sets, at, at+1)
			case step.Put != nil && at >= 0:
				zone.Sets[at] = step.Put
			case step.Put != nil && cnameClash(zone.Sets, step.Put):
				return sdk.Errorf(sdk.Conflict, "a CNAME can't share the name %s", target.GetName())
			case step.Put != nil:
				zone.Sets = append(zone.Sets, step.Put)
			}
		}
		return nil
	})
}

func cnameClash(sets []*adiv1.RecordSet, added *adiv1.RecordSet) bool {
	return slices.ContainsFunc(sets, func(set *adiv1.RecordSet) bool {
		return set.GetName() == added.GetName() && (set.GetType() == "CNAME" || added.GetType() == "CNAME")
	})
}

func describe(name string) *adiv1.Zone {
	return &adiv1.Zone{Name: name, NameServers: []string{"ns1.fake.example.", "ns2.fake.example."}}
}

func (p *provider) Zone(_ context.Context, name string) (*adiv1.Zone, error) {
	return describe(name), p.zone(name, func(*Zone) error { return nil })
}

func (p *provider) EnsureZone(_ context.Context, name string) (made *adiv1.Zone, created bool, err error) {
	err = p.change(func(state *State) error {
		if _, exists := state.Zones[name]; !exists {
			state.Zones[name], created = NewZone(name), true
		}
		return nil
	})
	return describe(name), created, err
}

func (p *provider) DeleteZone(_ context.Context, name string) error {
	return p.change(func(state *State) error {
		delete(state.Zones, name)
		return nil
	})
}

func (p *provider) Grants(_ context.Context, name string) (principals []*adiv1.Grant, err error) {
	err = p.zone(name, func(zone *Zone) error {
		for _, grant := range zone.Grants {
			principals = append(principals, &adiv1.Grant{Principal: grant.Principal, Foreign: grant.Foreign})
		}
		return nil
	})
	return principals, err
}

func (p *provider) Grant(_ context.Context, name, principal string) error {
	return p.zone(name, func(zone *Zone) error {
		for _, grant := range zone.Grants {
			if grant.Principal == principal {
				return nil
			}
		}
		zone.Grants = append(zone.Grants, Grant{Principal: principal})
		return nil
	})
}

func (p *provider) Revoke(_ context.Context, name, principal string) error {
	return p.change(func(state *State) error {
		if zone, ok := state.Zones[name]; ok {
			zone.Grants = slices.DeleteFunc(zone.Grants, func(grant Grant) bool {
				return grant.Principal == principal && !grant.Foreign
			})
		}
		return nil
	})
}
