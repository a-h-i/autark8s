// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// describeProtocol is the ADI version that brought describe.
const describeProtocol = "1.2"

// writerByHand is the page that says how to make a writer's file without a driver that describes itself.
var writerByHand = release.DocsURL("") + "/project/dns/#the-writer-by-hand"

// Accepted is what a driver takes as credentials: one type of its types, whole. No error of it holds a name or a value that was
// given and that the driver does not have.
type Accepted struct{ types []*adiv1.CredentialType }

// Accepts asks the driver which credentials it takes. It refuses a driver too old to say so.
func (d *Driver) Accepts(ctx context.Context) (Accepted, error) {
	answer, err := d.describe(ctx, writerByHand)
	if err != nil {
		return Accepted{}, err
	}
	if len(answer.GetCredentialTypes()) == 0 {
		return Accepted{}, fmt.Errorf("%s describe: it names no type of credential", Executable(d.Name))
	}
	return Accepted{answer.GetCredentialTypes()}, nil
}

// describe asks the driver what it takes. Its refusal of an old driver names the page byHand.
func (d *Driver) describe(ctx context.Context, byHand string) (*adiv1.DescribeResponse, error) {
	name := Executable(d.Name)
	if !slices.Contains(d.protocols, describeProtocol) {
		if d.Chosen {
			return nil, fmt.Errorf("%s %s is too old to say which credentials it takes, which needs ADI %s. mise gave that version: it holds back releases younger than its minimum release age (`minimum_release_age`). Run this again once the newer release is old enough. Or pin that release now in mise.toml by its full version, all three numbers (%s shows the pin), and run this again. The releases: https://github.com/%s/releases", name, d.Version, describeProtocol, providerByHand, release.Repository)
		}
		return nil, fmt.Errorf("%s %s is too old to say which credentials it takes, which needs ADI %s: raise its version in mise.toml, then run `mise lock %s` and `mise install`. For a driver with no such release, make the file by hand: %s", name, d.Version, describeProtocol, name, byHand)
	}
	answer, err := d.client.Describe(ctx, &adiv1.DescribeRequest{})
	if err != nil {
		return nil, fmt.Errorf("%s describe: %w", name, err)
	}
	return answer, nil
}

// ParseCredentials reads one JSON or YAML mapping of names to strings. No error of it holds any of the text.
func ParseCredentials(raw []byte) (map[string]string, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("they are not UTF-8 text")
	}
	var mapping map[string]any
	if json.Unmarshal(raw, &mapping) != nil {
		mapping = nil
		file, err := yamledit.Parse(raw)
		if err != nil || len(file.Docs()) != 1 || file.Docs()[0].Decode(&mapping) != nil {
			return nil, errors.New("they are not one JSON or YAML mapping of names to values")
		}
	}
	given := map[string]string{}
	for name, value := range mapping {
		switch value := value.(type) {
		case string:
			given[name] = value
		case nil:
			given[name] = ""
		default:
			return nil, errors.New("a value of them is not text: put each value in quotes")
		}
	}
	return given, nil
}

// Take is what is given without the empty values, and the types it can be, whole or with more added. It refuses a name the driver
// does not take, names of several types, and several lines where the driver takes one.
func (a Accepted) Take(given map[string]string) (map[string]string, []*adiv1.CredentialType, error) {
	fields := a.fields()
	taken := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		value := given[name]
		field, known := fields[name]
		switch {
		case !known:
			return nil, nil, fmt.Errorf("they have a name that the driver does not take, which is not shown, since it can be a value: it takes %s", a)
		case !utf8.ValidString(value):
			return nil, nil, fmt.Errorf("%s is not UTF-8 text", shown(field))
		case !field.GetMultiline() && strings.ContainsAny(value, "\r\n"):
			return nil, nil, fmt.Errorf("%s has several lines, and the driver takes one: a YAML value after `|` ends in a line break, so put it in quotes", shown(field))
		case value != "":
			taken[name] = value
		}
	}
	var fits []*adiv1.CredentialType
	for _, t := range a.types {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(taken)), func(name string) bool { return fieldOf(t, name) == nil }) {
			fits = append(fits, t)
		}
	}
	if len(fits) == 0 {
		return nil, nil, fmt.Errorf("they mix several types of credential: give those of one: %s", a)
	}
	return taken, fits, nil
}

// Whole is what is given without the empty values, and refuses all but one whole type of credential, naming everything that is missing.
func (a Accepted) Whole(given map[string]string) (map[string]string, error) {
	taken, fits, err := a.Take(given)
	if err != nil {
		return nil, err
	}
	var whole, lacking []string
	for _, t := range fits {
		var lacks []string
		for _, f := range t.GetFields() {
			if f.GetRequired() && taken[f.GetName()] == "" {
				lacks = append(lacks, shown(f))
			}
		}
		if len(lacks) == 0 {
			whole = append(whole, printable.Text(t.GetName()))
			continue
		}
		lacking = append(lacking, printable.Text(t.GetName())+" lacks "+strings.Join(lacks, ", "))
	}
	switch len(whole) {
	case 0:
		return nil, errors.New(strings.Join(lacking, "; or "))
	case 1:
		return taken, nil
	}
	return nil, fmt.Errorf("they fit several types of credential: %s", strings.Join(whole, ", "))
}

// String names every type with its fields.
func (a Accepted) String() string {
	var types []string
	for _, t := range a.types {
		types = append(types, TypeLine(t))
	}
	return strings.Join(types, "; or ")
}

// TypeLine is a type of credential with its fields, for a person.
func TypeLine(t *adiv1.CredentialType) string {
	var names []string
	for _, f := range t.GetFields() {
		name := shown(f)
		if !f.GetRequired() {
			name += " (optional)"
		}
		names = append(names, name)
	}
	return printable.Text(t.GetName()) + ": " + strings.Join(names, ", ")
}

func (a Accepted) fields() map[string]*adiv1.CredentialField {
	all := map[string]*adiv1.CredentialField{}
	for _, t := range a.types {
		for _, f := range t.GetFields() {
			all[f.GetName()] = cmp.Or(all[f.GetName()], f)
		}
	}
	return all
}

func fieldOf(t *adiv1.CredentialType, name string) *adiv1.CredentialField {
	i := slices.IndexFunc(t.GetFields(), func(f *adiv1.CredentialField) bool { return f.GetName() == name })
	if i < 0 {
		return nil
	}
	return t.GetFields()[i]
}

func shown(f *adiv1.CredentialField) string { return printable.Text(f.GetName()) }

// ProjectCredentials decrypts the project's own credentials for the provider into memory, with an admin's key.
func ProjectCredentials(ctx context.Context, env tool.Env, p project.DNSProvider) (map[string]string, error) {
	if _, err := os.Stat(filepath.Join(env.Root(), p.Credentials)); err != nil {
		return nil, err
	}
	values, err := secrets.Values(ctx, env, p.Credentials)
	if err != nil {
		return nil, secrets.Unquoted("decrypt "+p.Credentials, err)
	}
	return values, nil
}

// SealProjectCredentials is the provider's credentials file, encrypted by the project's rule for it and not written.
func SealProjectCredentials(ctx context.Context, env tool.Env, p project.DNSProvider, values map[string]string) ([]byte, error) {
	var fields []secrets.Field
	for _, name := range slices.Sorted(maps.Keys(values)) {
		fields = append(fields, secrets.Field{Key: []string{name}, Value: values[name]})
	}
	return secrets.Sealed(ctx, env, p.Credentials, values, fields...)
}
