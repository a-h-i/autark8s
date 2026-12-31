// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package conformance

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

func described() *adiv1.DescribeResponse {
	return &adiv1.DescribeResponse{
		Settings: []*adiv1.Setting{
			{Name: "host", DataType: "string", Required: true, Help: "x"},
			{Name: "port", DataType: "number", Help: "x"},
			{Name: "note", DataType: "multiline-text", Help: "x"},
		},
		CredentialTypes: []*adiv1.CredentialType{
			{Name: "secret", Fields: []*adiv1.CredentialField{
				{Name: "user", DataType: "string", Required: true, Help: "x"}, {Name: "secret", DataType: "string", Required: true, Help: "x"},
			}},
			{Name: "key file", Fields: []*adiv1.CredentialField{
				{Name: "user", DataType: "string", Required: true, Help: "x"}, {Name: "file", DataType: "string", Required: true, Help: "x"}, {Name: "hint", DataType: "string", Help: "x"},
			}},
		},
	}
}

func working() *adiv1.Provider {
	return &adiv1.Provider{
		Settings: &structpb.Struct{Fields: map[string]*structpb.Value{
			"host": structpb.NewStringValue("h"), "port": structpb.NewNumberValue(1), "note": structpb.NewStringValue("a\nb"),
		}},
		Credentials: map[string]string{"user": "u", "file": "f"},
	}
}

func TestADescriptionThatIsMalformed(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*adiv1.DescribeResponse)
		want []string
	}{
		"none":    {func(*adiv1.DescribeResponse) {}, nil},
		"no name": {func(d *adiv1.DescribeResponse) { d.Settings[0].Name = "" }, []string{"a key has no name"}},
		"a setting without a data type": {func(d *adiv1.DescribeResponse) { d.Settings[0].DataType = "" },
			[]string{`host has the data type "", want one of ["string" "number" "multiline-text"]`}},
		"a setting of another data type": {func(d *adiv1.DescribeResponse) { d.Settings[0].DataType = "yes-no" },
			[]string{`host has the data type "yes-no", want one of ["string" "number" "multiline-text"]`}},
		"a field without a data type": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields[1].DataType = "" },
			[]string{`secret has the data type "", want one of ["string" "multiline-text"]`}},
		"a field that is a number": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields[1].DataType = "number" },
			[]string{`secret has the data type "number", want one of ["string" "multiline-text"]`}},
		"a multiline field": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields[1].DataType = "multiline-text" }, nil},
		"no help":           {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields[0].Help = " " }, []string{"user lacks one line of help"}},
		"help of two lines": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields[0].Help = "a\nb" }, []string{"user lacks one line of help"}},
		"a field with a setting's name": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[1].Fields[2].Name = "host" },
			[]string{"host is there twice"}},
		"a field twice in one type": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[1].Fields[2].Name = "user" },
			[]string{"user is there twice"}},
		"no type": {func(d *adiv1.DescribeResponse) { d.CredentialTypes = nil }, []string{"there is no credential type"}},
		"a type without a name": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[1].Name = " " },
			[]string{"credential type 2 lacks a name of one line"}},
		"two types of one name": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[1].Name = "secret" },
			[]string{"two credential types have the name secret"}},
		"a type without fields": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields = nil },
			[]string{`the credential type "secret" has no required field`}},
		"a type of optional fields": {func(d *adiv1.DescribeResponse) {
			d.CredentialTypes[1].Fields[0].Required, d.CredentialTypes[1].Fields[1].Required = false, false
		}, []string{`the credential type "key file" has no required field`}},
		"two types with the same required fields": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[1].Fields[1].Name = "secret" },
			[]string{`the credential type "key file" has all the required fields of "secret"`, `the credential type "secret" has all the required fields of "key file"`}},
		"a type that requires less of the same": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[0].Fields[1].Required = false },
			[]string{`the credential type "key file" has all the required fields of "secret"`}},
		"a type whose optional field completes another": {func(d *adiv1.DescribeResponse) { d.CredentialTypes[1].Fields[2].Name = "secret" },
			[]string{`the credential type "key file" has all the required fields of "secret"`}},
	} {
		t.Run(name, func(t *testing.T) {
			description := described()
			tc.edit(description)
			if got := malformed(description); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWhatAnOmissionMayGive(t *testing.T) {
	if required, optional := omissionFault(true, nil) == "", omissionFault(false, nil) == ""; required || !optional {
		t.Errorf("success: allowed %t without a required key and %t without an optional one, want false and true", required, optional)
	}
	for code, want := range map[sdk.Code]struct{ required, optional bool }{
		"":                   {false, false},
		sdk.InvalidArgument:  {true, false},
		sdk.NotFound:         {false, true},
		sdk.Unauthenticated:  {false, true},
		sdk.PermissionDenied: {false, true},
		sdk.Unavailable:      {false, true},
		sdk.Conflict:         {false, false},
		sdk.Unsupported:      {false, false},
		sdk.Internal:         {false, false},
		"made-up":            {false, false},
	} {
		err := &sdk.Error{Code: code}
		if required, optional := omissionFault(true, err) == "", omissionFault(false, err) == ""; required != want.required || optional != want.optional {
			t.Errorf("%q: allowed %t without a required key and %t without an optional one, want %t and %t", code, required, optional, want.required, want.optional)
		}
	}
}

func TestAnAccountThatIsNotAsDescribed(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*adiv1.DescribeResponse, *adiv1.Provider)
		want []string
	}{
		"none": {func(*adiv1.DescribeResponse, *adiv1.Provider) {}, nil},
		"optional keys left out": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) {
			delete(p.Settings.Fields, "port")
			delete(p.Settings.Fields, "note")
		}, nil},
		"a setting not described": {func(d *adiv1.DescribeResponse, _ *adiv1.Provider) { d.Settings = d.Settings[1:] },
			[]string{"the setting host of the account is not described"}},
		"a credential not described": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) { p.Credentials["pin"] = "1" },
			[]string{`the credential type "key file" has no field pin, and the account has it`}},
		"a setting that is not required": {func(d *adiv1.DescribeResponse, p *adiv1.Provider) { delete(p.Settings.Fields, "host") },
			[]string{"the setting host is required, and the account works without it"}},
		"a field that is not required": {func(d *adiv1.DescribeResponse, _ *adiv1.Provider) { d.CredentialTypes[1].Fields[2].Required = true },
			[]string{`the account has all the required fields of 0 credential types [], want 1`}},
		"a string for a number": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) {
			p.Settings.Fields["port"] = structpb.NewStringValue("1")
		}, []string{"the setting port is not a number in the account"}},
		"a number for a string": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) {
			p.Settings.Fields["host"] = structpb.NewNumberValue(1)
		}, []string{"the setting host is not a string in the account"}},
		"a list for text": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) {
			p.Settings.Fields["note"] = structpb.NewListValue(&structpb.ListValue{})
		}, []string{"the setting note is not a multiline-text in the account"}},
		"a credential of two types": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) { p.Credentials["secret"] = "s" },
			[]string{`the account has all the required fields of 2 credential types ["secret" "key file"], want 1`}},
		"a credential of no type": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) { delete(p.Credentials, "file") },
			[]string{`the account has all the required fields of 0 credential types [], want 1`}},
	} {
		t.Run(name, func(t *testing.T) {
			description, account := described(), working()
			tc.edit(description, account)
			if got := mismatches(description, account); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
