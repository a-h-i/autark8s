// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

func TestDescribeGivesWhatDecodeReads(t *testing.T) {
	type secretLogin struct {
		Secret string `json:"secret" help:"The secret"`
	}
	type fileLogin struct {
		File string `json:"file" help:"The file"`
		Hint string `json:"hint" adi:"optional" help:"The hint"`
	}
	type credentials struct {
		User string `json:"user" help:"The user"`
		secretLogin
		Key string `json:"key" adi:"optional,multiline" help:"The key"`
		fileLogin
	}
	type settings struct {
		Host  string  `json:"host" help:"The host"`
		Port  uint16  `json:"port" adi:"optional" help:"The port"`
		Ratio float64 `json:"ratio" help:"The ratio"`
	}
	want := &adiv1.DescribeResponse{
		Settings: []*adiv1.Setting{
			{Name: "host", Kind: "text", Required: true, Help: "The host"},
			{Name: "port", Kind: "number", Help: "The port"},
			{Name: "ratio", Kind: "number", Required: true, Help: "The ratio"},
		},
		Credentials: []*adiv1.Credential{
			{Name: "user", Required: true, Help: "The user"},
			{Name: "key", Multiline: true, Help: "The key"},
		},
		CredentialGroups: []*adiv1.CredentialGroup{
			{Credentials: []*adiv1.Credential{{Name: "secret", Required: true, Help: "The secret"}}},
			{Credentials: []*adiv1.Credential{{Name: "file", Required: true, Help: "The file"}, {Name: "hint", Help: "The hint"}}},
		},
	}
	if got := Describe(settings{}, credentials{}); !proto.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	var into credentials
	if err := Decode(map[string]string{"user": "u", "file": "f"}, &into); err != nil || into.User != "u" || into.File != "f" {
		t.Errorf("Decode gives %+v, %v", into, err)
	}
}

type login struct {
	User string `json:"user" help:"x"`
}

func TestDescribeRefusesWhatItCannotDescribe(t *testing.T) {
	type none struct{}
	// Made at run time, since go vet refuses such a field in the source.
	unexported := reflect.StructOf([]reflect.StructField{{
		Name: "host", PkgPath: "sdk", Type: reflect.TypeFor[string](), Tag: `json:"host" help:"x"`,
	}})
	for name, tc := range map[string]struct {
		settings, credentials any
		want                  string
	}{
		"a setting of another kind": {struct {
			Fast bool `json:"fast" help:"x"`
		}{}, none{}, "neither text nor a number"},
		"a multiline setting": {struct {
			Text string `json:"text" adi:"multiline" help:"x"`
		}{}, none{}, "can't be multiline"},
		"a credential that is a number": {none{}, struct {
			Pin int `json:"pin" help:"x"`
		}{}, "can only be text"},
		"no name": {struct {
			Host string `help:"x"`
		}{}, none{}, "lacks the tag json or help"},
		"no help": {none{}, struct {
			Token string `json:"token"`
		}{}, "lacks the tag json or help"},
		"a misspelt word": {struct {
			Host string `json:"host" adi:"optionl" help:"x"`
		}{}, none{}, `unknown word "optionl"`},
		"an embedded struct with a name": {none{}, struct {
			login `json:"login"`
		}{}, `unknown field "user"`},
		"an embedded pointer": {none{}, struct{ *login }{}, "not a struct"},
		"a number as a string": {struct {
			Port int `json:"port,string" help:"x"`
		}{}, none{}, "Decode refuses the settings"},
		"a field that JSON ignores": {struct {
			Host string `json:"-" help:"x"`
		}{}, none{}, `unknown field "-"`},
		"an unexported field": {reflect.Zero(unexported).Interface(), none{}, `unknown field "host"`},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if said, _ := recover().(string); !strings.Contains(said, tc.want) {
					t.Errorf("got the panic %q, want %q in it", said, tc.want)
				}
			}()
			Describe(tc.settings, tc.credentials)
		})
	}
}
