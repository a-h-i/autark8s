// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package dnstest is a fake ADI driver for tests: the test binary itself, run under the name autark8s-dns-<driver>,
// holding its zones in a JSON file.
package dnstest

import (
	"cmp"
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
	stateVar = "ADI_FAKE_STATE"
	prefix   = "autark8s-dns-"
	capsVar  = "ADI_FAKE_CAPABILITIES_"
	saysVar  = "ADI_FAKE_DESCRIBES_"
)

// Serve runs the fake driver and exits when the test binary runs as one; a package's TestMain calls it first.
func Serve() {
	if name, ok := strings.CutPrefix(filepath.Base(os.Args[0]), prefix); ok {
		sdk.Main(driver(name))
	}
}

// State is what the fake holds: its zones, and a line per operation it ran.
type State struct {
	Zones map[string]*Zone `json:"zones"`
	Log   []string         `json:"log"`
	// Refuse are the sets, as "<name> <type>", whose change fails a records-apply, and "records-list <zone>", whose listing is denied.
	Refuse []string `json:"refuse,omitempty"`
}

// Zone is one zone at the fake.
type Zone struct {
	NameServers   []string          `json:"name_servers"`
	Records       []json.RawMessage `json:"records"`
	ForeignGrants []string          `json:"foreign_grants,omitempty"`
	Grants        []string          `json:"grants,omitempty"`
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

// Separate gives the driver name a state of its own, empty, as a provider that shares no zone with the others.
func (f Fake) Separate(t *testing.T, name string) Fake {
	t.Helper()
	own := Fake{filepath.Join(t.TempDir(), "state.json")}
	t.Setenv(stateVar+"_"+name, own.state)
	own.Write(t, State{})
	return own
}

// Capabilities sets the optional capabilities of the driver name.
func Capabilities(t *testing.T, name string, capabilities ...string) {
	t.Setenv(capsVar+name, strings.Join(capabilities, ","))
}

// Describes makes the driver name speak ADI 1.2: it takes the settings account and port, and an access key, a role or a key file. Without it, it is a driver too old for that.
func Describes(t *testing.T, name string) { t.Setenv(saysVar+name, "yes") }

type settings struct {
	Account string `json:"account" help:"Name of the account"`
	Port    uint16 `json:"port" adi:"optional" help:"Port of the server; 53 when absent"`
}

type credentials struct {
	accessKey `type:"access key"`
	role      `type:"role"`
	keyFile   `type:"key file"`
}

type accessKey struct {
	KeyID   string `json:"key_id" help:"ID of the key"`
	Token   string `json:"token" help:"Secret of the key"`
	Session string `json:"session" adi:"optional" help:"Session of a key that ends; none when absent"`
}

type role struct {
	Role      string `json:"role" help:"Name of the role"`
	TokenFile string `json:"token_file" help:"Path of the token's file where the driver runs"`
}

type keyFile struct {
	JSON string `json:"key_json" adi:"multiline" help:"Text of the key's JSON file"`
}

// AddZone adds an empty zone, with name servers ns1 and ns2 of fake.test.
func (f Fake) AddZone(t *testing.T, name string) {
	t.Helper()
	s := f.Read(t)
	s.Zones[name] = &Zone{NameServers: nameServers()}
	f.Write(t, s)
}

// RemoveZone takes a zone away, with its sets.
func (f Fake) RemoveZone(t *testing.T, name string) {
	t.Helper()
	s := f.Read(t)
	delete(s.Zones, name)
	f.Write(t, s)
}

// Put adds or replaces a set in a zone that exists.
func (f Fake) Put(t *testing.T, zone string, set *adiv1.RecordSet) {
	t.Helper()
	s := f.Read(t)
	z := s.Zones[zone]
	records, err := z.sets()
	if err != nil {
		t.Fatal(err)
	}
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
	sets, err := z.sets()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range sets {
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

func (z *Zone) sets() ([]*adiv1.RecordSet, error) {
	var sets []*adiv1.RecordSet
	for _, raw := range z.Records {
		set := &adiv1.RecordSet{}
		if err := protojson.Unmarshal(raw, set); err != nil {
			return nil, err
		}
		sets = append(sets, set)
	}
	return sets, nil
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
	var description *adiv1.DescribeResponse
	if os.Getenv(saysVar+name) != "" {
		description = sdk.Describe(settings{}, credentials{})
	}
	return sdk.Driver{
		Name:        name,
		Version:     "1.2.3",
		Description: description,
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
			return &provider{state: cmp.Or(os.Getenv(stateVar+"_"+name), os.Getenv(stateVar)), argv: strings.Join(os.Args, " ")}, nil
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
		if slices.Contains(s.Refuse, "records-list "+zone) {
			return sdk.Errorf(sdk.PermissionDenied, "the fake refuses to list %s", zone)
		}
		z, err := p.zone(s, zone)
		if err != nil {
			return err
		}
		sets, err = z.sets()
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
		sets, err := z.sets()
		if err != nil {
			return err
		}
		for _, c := range changes {
			target := sdk.Target(c)
			if slices.Contains(s.Refuse, target.Name+" "+target.Type) {
				z.setSets(sets)
				return sdk.Errorf(sdk.PermissionDenied, "the fake refuses %s %s", target.Name, target.Type)
			}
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

func (p *provider) Grants(_ context.Context, zone string) (grants []*adiv1.Grant, err error) {
	err = p.change("writer-grant-list "+zone, func(s *State) error {
		z, err := p.zone(s, zone)
		if err == nil {
			for _, principal := range z.Grants {
				grants = append(grants, &adiv1.Grant{Principal: principal, Foreign: false})
			}
			for _, principal := range z.ForeignGrants {
				grants = append(grants, &adiv1.Grant{Principal: principal, Foreign: true})
			}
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
