// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
)

const (
	zone  = "example.com"
	other = "example.org"
)

// account is a DNS provider in memory.
type account struct {
	sdk.Unimplemented

	mu   sync.Mutex
	sets map[string][]*adiv1.RecordSet
	// refused is a name the provider takes no change of.
	refused string
	// down fails every operation.
	down bool
	// delay is how long each operation takes.
	delay time.Duration
	// beforeApply runs once, before the next batch is judged.
	beforeApply func()

	lists, applies int
}

func newAccount() *account {
	return &account{sets: map[string][]*adiv1.RecordSet{zone: nil, other: nil}}
}

func (a *account) Records(_ context.Context, zone string) ([]*adiv1.RecordSet, error) {
	time.Sleep(a.delay)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lists++
	if a.down {
		return nil, sdk.Errorf(sdk.Unavailable, "the provider is down")
	}
	return slices.Clone(a.sets[zone]), nil
}

func (a *account) Apply(_ context.Context, zone string, changes []*adiv1.Change) error {
	time.Sleep(a.delay)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.applies++
	if a.beforeApply != nil {
		a.beforeApply()
		a.beforeApply = nil
	}
	if a.down {
		return sdk.Errorf(sdk.Unavailable, "the provider is down")
	}
	sets := slices.Clone(a.sets[zone])
	for _, change := range changes {
		target := sdk.Target(change)
		if target.GetName() == a.refused {
			return sdk.Errorf(sdk.PermissionDenied, "%s is refused", a.refused)
		}
		at := slices.IndexFunc(sets, func(set *adiv1.RecordSet) bool {
			return set.GetName() == target.GetName() && set.GetType() == target.GetType()
		})
		var current *adiv1.RecordSet
		if at >= 0 {
			current = sets[at]
		}
		step, err := sdk.Decide(current, change)
		switch {
		case err != nil:
			return err
		case step.Delete:
			sets = slices.Delete(sets, at, at+1)
		case step.Put != nil && at >= 0:
			sets[at] = step.Put
		case step.Put != nil:
			sets = append(sets, step.Put)
		}
	}
	a.sets[zone] = sets
	return nil
}

func (a *account) put(zone, name, kind string, values ...string) {
	a.sets[zone] = append(a.sets[zone], &adiv1.RecordSet{Name: name, Type: kind, Ttl: 300, Values: values})
}

// holds gives a zone's sets as "<name> <type> <values>", sorted.
func (a *account) holds(zone string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	lines := []string{}
	for _, set := range a.sets[zone] {
		lines = append(lines, set.GetName()+" "+set.GetType()+" "+strings.Join(set.GetValues(), ","))
	}
	slices.Sort(lines)
	return lines
}

func (a *account) calls() (lists, applies int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lists, a.applies
}

// provider is the bridge's provider of an account, with no driver process.
func (a *account) provider(name string, zones ...string) *provider {
	driver := adiv1.NewDriverClient(client.InProcess(sdk.Driver{
		Name:         "fake",
		Capabilities: func(map[string]any) ([]string, error) { return nil, nil },
		Open:         func(context.Context, map[string]any, map[string]string) (sdk.Provider, error) { return a, nil },
	}))
	return &provider{
		name: name, zones: zones,
		account: func() (*adiv1.Provider, error) { return &adiv1.Provider{}, nil },
		client:  func(context.Context) (adiv1.DriverClient, error) { return driver, nil },
	}
}

func wantHeld(t *testing.T, a *account, zone string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := a.holds(zone); !slices.Equal(got, want) {
		t.Errorf("%s holds\n  %s\nwant\n  %s", zone, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// logged runs do and gives what the bridge logs meanwhile.
func logged(do func()) string {
	var out bytes.Buffer
	log.SetOutput(&out)
	func() {
		defer log.SetOutput(os.Stderr)
		do()
	}()
	return out.String()
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
