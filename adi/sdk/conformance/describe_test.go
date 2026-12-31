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
			{Name: "host", Kind: "text", Required: true, Help: "x"},
			{Name: "port", Kind: "number", Help: "x"},
			{Name: "tags", Kind: "list", Help: "x"},
		},
		Credentials: []*adiv1.Credential{{Name: "user", Required: true, Help: "x"}},
		CredentialGroups: []*adiv1.CredentialGroup{
			{Credentials: []*adiv1.Credential{{Name: "secret", Required: true, Help: "x"}}},
			{Credentials: []*adiv1.Credential{{Name: "file", Required: true, Help: "x"}, {Name: "hint", Help: "x"}}},
		},
	}
}

func working() *adiv1.Provider {
	return &adiv1.Provider{
		Settings: &structpb.Struct{Fields: map[string]*structpb.Value{
			"host": structpb.NewStringValue("h"), "port": structpb.NewNumberValue(1), "tags": structpb.NewListValue(&structpb.ListValue{}),
		}},
		Credentials: map[string]string{"user": "u", "file": "f"},
	}
}

func TestADescriptionThatIsMalformed(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*adiv1.DescribeResponse)
		want []string
	}{
		"none":              {func(*adiv1.DescribeResponse) {}, nil},
		"no name":           {func(d *adiv1.DescribeResponse) { d.Settings[0].Name = "" }, []string{"a key has no name"}},
		"no kind":           {func(d *adiv1.DescribeResponse) { d.Settings[0].Kind = "" }, []string{"host has no kind"}},
		"no help":           {func(d *adiv1.DescribeResponse) { d.Credentials[0].Help = " " }, []string{"user lacks one line of help"}},
		"help of two lines": {func(d *adiv1.DescribeResponse) { d.Credentials[0].Help = "a\nb" }, []string{"user lacks one line of help"}},
		"in both lists":     {func(d *adiv1.DescribeResponse) { d.Credentials[0].Name = "host" }, []string{"host is there twice"}},
		"in two groups": {func(d *adiv1.DescribeResponse) { d.CredentialGroups[1].Credentials[1].Name = "secret" },
			[]string{"secret is there twice"}},
		"an empty group": {func(d *adiv1.DescribeResponse) { d.CredentialGroups[0].Credentials = nil }, []string{"credential group 1 has no required key"}},
		"a group of optional keys": {func(d *adiv1.DescribeResponse) { d.CredentialGroups[1].Credentials[0].Required = false },
			[]string{"credential group 2 has no required key"}},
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
			delete(p.Settings.Fields, "tags")
		}, nil},
		"a setting not described": {func(d *adiv1.DescribeResponse, _ *adiv1.Provider) { d.Settings = d.Settings[1:] },
			[]string{"the setting host of the account is not described"}},
		"a credential not described": {func(d *adiv1.DescribeResponse, _ *adiv1.Provider) { d.Credentials = nil },
			[]string{"the credential user of the account is not described"}},
		"a setting that is not required": {func(d *adiv1.DescribeResponse, p *adiv1.Provider) { delete(p.Settings.Fields, "host") },
			[]string{"the setting host is required, and the account works without it"}},
		"a credential of the group that is not required": {func(d *adiv1.DescribeResponse, _ *adiv1.Provider) {
			d.CredentialGroups[1].Credentials[1].Required = true
		}, []string{"the credential hint is required, and the account works without it"}},
		"text for a number": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) {
			p.Settings.Fields["port"] = structpb.NewStringValue("1")
		}, []string{"the setting port is not a number in the account"}},
		"a number for text": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) {
			p.Settings.Fields["host"] = structpb.NewNumberValue(1)
		}, []string{"the setting host is not a text in the account"}},
		"a list for text": {func(d *adiv1.DescribeResponse, _ *adiv1.Provider) { d.Settings[2].Kind = "text" },
			[]string{"the setting tags is not a text in the account"}},
		"two ways of signing in": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) { p.Credentials["secret"] = "s" },
			[]string{"the account has credentials of 2 groups, want 1"}},
		"no way of signing in": {func(_ *adiv1.DescribeResponse, p *adiv1.Provider) { delete(p.Credentials, "file") },
			[]string{"the account has credentials of 0 groups, want 1"}},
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
