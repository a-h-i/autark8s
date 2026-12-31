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
		User        string `json:"user" help:"The user"`
		secretLogin `type:"secret"`
		Key         string `json:"key" adi:"optional,multiline" help:"The key"`
		fileLogin   `type:"key file"`
	}
	type settings struct {
		Host  string  `json:"host" help:"The host"`
		Port  uint16  `json:"port" adi:"optional" help:"The port"`
		Ratio float64 `json:"ratio" help:"The ratio"`
		Zones string  `json:"zones" adi:"optional,multiline" help:"The zones"`
	}
	want := &adiv1.DescribeResponse{
		Settings: []*adiv1.Setting{
			{Name: "host", DataType: "string", Required: true, Help: "The host"},
			{Name: "port", DataType: "number", Help: "The port"},
			{Name: "ratio", DataType: "number", Required: true, Help: "The ratio"},
			{Name: "zones", DataType: "multiline-text", Help: "The zones"},
		},
		CredentialTypes: []*adiv1.CredentialType{
			{Name: "secret", Fields: []*adiv1.CredentialField{
				{Name: "user", DataType: "string", Required: true, Help: "The user"},
				{Name: "secret", DataType: "string", Required: true, Help: "The secret"},
				{Name: "key", DataType: "multiline-text", Help: "The key"},
			}},
			{Name: "key file", Fields: []*adiv1.CredentialField{
				{Name: "user", DataType: "string", Required: true, Help: "The user"},
				{Name: "key", DataType: "multiline-text", Help: "The key"},
				{Name: "file", DataType: "string", Required: true, Help: "The file"},
				{Name: "hint", DataType: "string", Help: "The hint"},
			}},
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

func TestDescribeWithoutAnEmbeddedStructGivesOneType(t *testing.T) {
	want := &adiv1.DescribeResponse{CredentialTypes: []*adiv1.CredentialType{
		{Name: "password", Fields: []*adiv1.CredentialField{{Name: "user", DataType: "string", Required: true, Help: "x"}}},
	}}
	if got := Describe(struct{}{}, login{}, "password"); !proto.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestATypesNameGoesWithItsStruct(t *testing.T) {
	password := &adiv1.CredentialType{Name: "password", Fields: []*adiv1.CredentialField{{Name: "user", DataType: "string", Required: true, Help: "x"}}}
	token := &adiv1.CredentialType{Name: "token", Fields: []*adiv1.CredentialField{{Name: "token", DataType: "string", Required: true, Help: "x"}}}
	for name, tc := range map[string]struct {
		credentials any
		want        []*adiv1.CredentialType
	}{
		"one order": {struct {
			login      `type:"password"`
			tokenLogin `type:"token"`
		}{}, []*adiv1.CredentialType{password, token}},
		"the reverse": {struct {
			tokenLogin `type:"token"`
			login      `type:"password"`
		}{}, []*adiv1.CredentialType{token, password}},
	} {
		t.Run(name, func(t *testing.T) {
			want := &adiv1.DescribeResponse{CredentialTypes: tc.want}
			if got := Describe(struct{}{}, tc.credentials); !proto.Equal(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
}

type login struct {
	User string `json:"user" help:"x"`
}

type tokenLogin struct {
	Token string `json:"token" help:"x"`
}

func TestDescribeRefusesWhatItCannotDescribe(t *testing.T) {
	type none struct{}
	// Made at run time, since go vet refuses such a field in the source.
	unexported := reflect.StructOf([]reflect.StructField{{
		Name: "host", PkgPath: "sdk", Type: reflect.TypeFor[string](), Tag: `json:"host" help:"x"`,
	}})
	for name, tc := range map[string]struct {
		settings, credentials any
		names                 []string
		want                  string
	}{
		"a setting of another type": {struct {
			Fast bool `json:"fast" help:"x"`
		}{}, none{}, nil, "neither a string nor a number"},
		"a multiline number": {struct {
			Port int `json:"port" adi:"multiline" help:"x"`
		}{}, none{}, nil, "can't be multiline"},
		"a credential that is a number": {none{}, struct {
			Pin int `json:"pin" help:"x"`
		}{}, nil, "can't be a number"},
		"no name": {struct {
			Host string `help:"x"`
		}{}, none{}, nil, "lacks the tag json or help"},
		"no help": {none{}, struct {
			Token string `json:"token"`
		}{}, nil, "lacks the tag json or help"},
		"a misspelt word": {struct {
			Host string `json:"host" adi:"optionl" help:"x"`
		}{}, none{}, nil, `unknown word "optionl"`},
		"an embedded struct with a name": {none{}, struct {
			login `type:"password" json:"login"`
		}{}, []string{}, `unknown field "user"`},
		"an embedded pointer": {none{}, struct{ *login }{}, nil, "not a struct"},
		"a number as a string": {struct {
			Port int `json:"port,string" help:"x"`
		}{}, none{}, nil, "Decode refuses the settings"},
		"a field that JSON ignores": {struct {
			Host string `json:"-" help:"x"`
		}{}, none{}, nil, `unknown field "-"`},
		"an unexported field":           {reflect.Zero(unexported).Interface(), none{}, nil, `unknown field "host"`},
		"a flat type without a name":    {none{}, login{}, []string{}, "needs one name"},
		"a flat type with two names":    {none{}, login{}, []string{"a", "b"}, "needs one name"},
		"a flat type with a blank name": {none{}, login{}, []string{" "}, "needs one name"},
		"an embedded struct without a name": {none{}, struct {
			login `type:"password"`
			tokenLogin
		}{}, []string{}, "tokenLogin is embedded, and lacks the tag type"},
		"a name beside an embedded struct's": {none{}, struct {
			login `type:"password"`
		}{}, nil, "have their own"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if said, _ := recover().(string); !strings.Contains(said, tc.want) {
					t.Errorf("got the panic %q, want %q in it", said, tc.want)
				}
			}()
			names := tc.names
			if names == nil {
				names = []string{"login"}
			}
			Describe(tc.settings, tc.credentials, names...)
		})
	}
}
