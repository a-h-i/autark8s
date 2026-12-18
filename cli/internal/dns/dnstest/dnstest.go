// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package dnstest is a fake ADI driver for tests: the test binary itself, run under the name autark8s-dns-<driver>,
// holding its zones in a JSON file.
package dnstest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// Credential is the one credential the fake takes, under the key token.
const Credential = "fake-token"

const (
	stateVar   = "ADI_FAKE_STATE"
	prefix     = "autark8s-dns-"
	capsVar    = "ADI_FAKE_CAPABILITIES_"
	versionVar = "ADI_FAKE_VERSION"
)

// Main runs the fake driver when the test binary runs as one, and the package's tests otherwise.
func Main(m *testing.M) {
	if name, ok := strings.CutPrefix(filepath.Base(os.Args[0]), prefix); ok {
		sdk.Main(driver(name))
	}
	os.Exit(m.Run())
}

// State is what the fake holds: its zones, and a line per operation it ran.
type State struct {
	Zones map[string]*Zone `json:"zones"`
	Log   []string         `json:"log"`
}

// Zone is one zone at the fake.
type Zone struct {
	NameServers []string          `json:"name_servers"`
	Records     []json.RawMessage `json:"records"`
	Grants      []string          `json:"grants,omitempty"`
}

// Fake is the fake drivers of one test.
type Fake struct{ state string }

// Install puts a fake driver for each name on PATH, sharing one state; each has the capabilities set with Capabilities.
func Install(t *testing.T, names ...string) Fake {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range names {
		if err := os.Symlink(self, filepath.Join(bin, prefix+name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	f := Fake{filepath.Join(t.TempDir(), "state.json")}
	t.Setenv(stateVar, f.state)
	f.Write(t, State{})
	return f
}

// Capabilities sets the optional capabilities of the driver name.
func Capabilities(t *testing.T, name string, capabilities ...string) {
	t.Setenv(capsVar+name, strings.Join(capabilities, ","))
}

// Version sets the driver version every fake answers with.
func Version(t *testing.T, version string) { t.Setenv(versionVar, version) }

// AddZone adds an empty zone, with name servers ns1 and ns2 of fake.test.
func (f Fake) AddZone(t *testing.T, name string) {
	t.Helper()
	s := f.Read(t)
	s.Zones[name] = &Zone{NameServers: nameServers()}
	f.Write(t, s)
}

// Put adds or replaces a set in a zone that exists.
func (f Fake) Put(t *testing.T, zone string, set *adiv1.RecordSet) {
	t.Helper()
	s := f.Read(t)
	z := s.Zones[zone]
	records := z.sets()
	records = slices.DeleteFunc(records, func(r *adiv1.RecordSet) bool { return r.Name == set.Name && r.Type == set.Type })
	z.setSets(append(records, set))
	f.Write(t, s)
}

// Sets is a zone's sets as "<name> <type> <values, comma-separated>", sorted.
func (f Fake) Sets(t *testing.T, zone string) []string {
	t.Helper()
	z := f.Read(t).Zones[zone]
	if z == nil {
		return nil
	}
	var lines []string
	for _, r := range z.sets() {
		values := slices.Clone(r.Values)
		slices.Sort(values)
		lines = append(lines, r.Name+" "+r.Type+" "+strings.Join(values, ","))
	}
	slices.Sort(lines)
	return lines
}

// Read reads the state.
func (f Fake) Read(t *testing.T) State {
	t.Helper()
	s, err := readState(f.state)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Write replaces the state.
func (f Fake) Write(t *testing.T, s State) {
	t.Helper()
	if err := writeState(f.state, s); err != nil {
		t.Fatal(err)
	}
}

func readState(path string) (State, error) {
	s := State{Zones: map[string]*Zone{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, err
	}
	if s.Zones == nil {
		s.Zones = map[string]*Zone{}
	}
	return s, nil
}

func writeState(path string, s State) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func (z *Zone) sets() []*adiv1.RecordSet {
	var sets []*adiv1.RecordSet
	for _, raw := range z.Records {
		set := &adiv1.RecordSet{}
		if protojson.Unmarshal(raw, set) == nil {
			sets = append(sets, set)
		}
	}
	return sets
}

func (z *Zone) setSets(sets []*adiv1.RecordSet) {
	z.Records = nil
	for _, set := range sets {
		raw, _ := protojson.Marshal(set)
		z.Records = append(z.Records, raw)
	}
}

func nameServers() []string { return []string{"ns1.fake.test", "ns2.fake.test"} }

func driver(name string) sdk.Driver {
	version := os.Getenv(versionVar)
	if version == "" {
		version = "1.2.3"
	}
	return sdk.Driver{
		Name:    name,
		Version: version,
		Capabilities: func(map[string]any) ([]string, error) {
			caps := os.Getenv(capsVar + name)
			if caps == "" {
				return nil, nil
			}
			return strings.Split(caps, ","), nil
		},
		Open: func(_ context.Context, _ map[string]any, credentials map[string]string) (sdk.Provider, error) {
			if credentials["token"] != Credential {
				return nil, sdk.Errorf(sdk.Unauthenticated, "the token is not the fake's")
			}
			return &provider{state: os.Getenv(stateVar), argv: strings.Join(os.Args, " ")}, nil
		},
	}
}

type provider struct {
	sdk.Unimplemented
	state, argv string
}

// change reads the state, runs do on it, logs the operation and writes it back.
func (p *provider) change(line string, do func(s *State) error) error {
	s, err := readState(p.state)
	if err != nil {
		return err
	}
	s.Log = append(s.Log, line+" argv="+p.argv)
	err = do(&s)
	if werr := writeState(p.state, s); werr != nil {
		return werr
	}
	return err
}

func (p *provider) zone(s *State, name string) (*Zone, error) {
	z := s.Zones[name]
	if z == nil {
		return nil, sdk.Errorf(sdk.NotFound, "no zone %s", name)
	}
	return z, nil
}

func (p *provider) Records(_ context.Context, zone string) (sets []*adiv1.RecordSet, err error) {
	err = p.change("records-list "+zone, func(s *State) error {
		z, err := p.zone(s, zone)
		if err == nil {
			sets = z.sets()
		}
		return err
	})
	return sets, err
}

func (p *provider) Apply(_ context.Context, zone string, changes []*adiv1.Change) error {
	return p.change("records-apply "+zone, func(s *State) error {
		z, err := p.zone(s, zone)
		if err != nil {
			return err
		}
		sets := z.sets()
		for _, c := range changes {
			target := sdk.Target(c)
			i := slices.IndexFunc(sets, func(r *adiv1.RecordSet) bool { return r.Name == target.Name && r.Type == target.Type })
			var current *adiv1.RecordSet
			if i >= 0 {
				current = sets[i]
			}
			step, err := sdk.Decide(current, c)
			if err != nil {
				return err
			}
			switch {
			case step.Delete:
				sets = slices.Delete(sets, i, i+1)
			case step.Put != nil && i >= 0:
				sets[i] = step.Put
			case step.Put != nil:
				sets = append(sets, step.Put)
			}
		}
		z.setSets(sets)
		return nil
	})
}

func (p *provider) Zone(_ context.Context, zone string) (found *adiv1.Zone, err error) {
	err = p.change("zone-get "+zone, func(s *State) error {
		z, err := p.zone(s, zone)
		if err == nil {
			found = &adiv1.Zone{Name: zone, NameServers: z.NameServers}
		}
		return err
	})
	return found, err
}

func (p *provider) EnsureZone(_ context.Context, zone string) (made *adiv1.Zone, created bool, err error) {
	err = p.change("zone-ensure "+zone, func(s *State) error {
		if s.Zones[zone] == nil {
			s.Zones[zone], created = &Zone{NameServers: nameServers()}, true
		}
		made = &adiv1.Zone{Name: zone, NameServers: s.Zones[zone].NameServers}
		return nil
	})
	return made, created, err
}

func (p *provider) DeleteZone(_ context.Context, zone string) error {
	return p.change("zone-delete "+zone, func(s *State) error {
		delete(s.Zones, zone)
		return nil
	})
}

func (p *provider) Grants(_ context.Context, zone string) (grants []string, err error) {
	err = p.change("writer-grant-list "+zone, func(s *State) error {
		z, err := p.zone(s, zone)
		if err == nil {
			grants = z.Grants
		}
		return err
	})
	return grants, err
}

func (p *provider) Grant(_ context.Context, zone, principal string) error {
	return p.change("writer-grant "+zone+" "+principal, func(s *State) error {
		z, err := p.zone(s, zone)
		if err == nil && !slices.Contains(z.Grants, principal) {
			z.Grants = append(z.Grants, principal)
		}
		return err
	})
}

func (p *provider) Revoke(_ context.Context, zone, principal string) error {
	return p.change("writer-revoke "+zone+" "+principal, func(s *State) error {
		if z := s.Zones[zone]; z != nil {
			z.Grants = slices.DeleteFunc(z.Grants, func(g string) bool { return g == principal })
		}
		return nil
	})
}
