// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package conformance

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// Describe tests what a driver says it takes against a working account. It calls no operation but describe, and prints
// no value of the account. Run calls it with its own account; a driver with several ways of signing in calls it with an
// account for each of the others.
func Describe(t *testing.T, driver grpc.ClientConnInterface, account *adiv1.Provider) {
	description := describe(t, driver)
	for _, fault := range append(malformed(description), mismatches(description, account)...) {
		t.Errorf("describe: %s", fault)
	}
}

// Omissions tests that a driver needs the keys it calls required and no others, by leaving out each key of a working
// account in turn. Without an optional key, such as a server's port, the driver signs in wherever its default points, so
// give it only an account whose credentials may go there, such as a fake's. Run never calls it.
func Omissions(t *testing.T, driver grpc.ClientConnInterface, account *adiv1.Provider) {
	// Not patient: a default can point at a provider that is not there.
	once := adiv1.NewDriverClient(timed{driver, t})
	try := func(name string, account *adiv1.Provider, refused bool) {
		t.Run(name, func(t *testing.T) {
			_, err := once.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: account, Zone: "adi-conformance.invalid"})
			if fault := omissionFault(refused, err); fault != "" {
				t.Error(fault)
			}
		})
	}
	try("with every key", account, false)
	for _, without := range withoutEachKey(describe(t, driver), account) {
		try("without "+without.key, without.account, without.required)
	}
}

func describe(t *testing.T, driver grpc.ClientConnInterface) *adiv1.DescribeResponse {
	t.Helper()
	description, err := adiv1.NewDriverClient(patient{timed{driver, t}, t}).Describe(t.Context(), &adiv1.DescribeRequest{})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	return description
}

// omissionFault gives what is wrong with a driver's answer to an account that it should, or should not, refuse as
// incomplete. A complete one can still fail at the provider.
func omissionFault(refused bool, err error) string {
	code := sdk.Code("")
	if failure := sdk.AsError(err); failure != nil {
		code = failure.Code
	}
	atProvider := []sdk.Code{"", sdk.NotFound, sdk.Unauthenticated, sdk.PermissionDenied, sdk.Unavailable}
	switch {
	case refused && code != sdk.InvalidArgument:
		return fmt.Sprintf("the key is described as required, and the driver gives %v, want %s", err, sdk.InvalidArgument)
	case !refused && !slices.Contains(atProvider, code):
		return fmt.Sprintf("the account has every required key, and the driver gives %v", err)
	}
	return ""
}

// Decodes tests that sdk.Decode takes every key of a description into the structs a driver decodes its accounts into,
// each given by its pointer.
func Decodes(t *testing.T, description *adiv1.DescribeResponse, settings, credentials any) {
	t.Helper()
	values, secrets := map[string]any{}, map[string]string{}
	for _, setting := range description.GetSettings() {
		values[setting.GetName()] = map[string]any{sdk.Text: "x", sdk.Number: 1}[setting.GetKind()]
	}
	taken := description.GetCredentials()
	for _, group := range description.GetCredentialGroups() {
		taken = slices.Concat(taken, group.GetCredentials())
	}
	for _, credential := range taken {
		secrets[credential.GetName()] = "x"
	}
	if err := sdk.Decode(values, settings); err != nil {
		t.Errorf("the settings %v: %v", slices.Sorted(maps.Keys(values)), err)
	}
	if err := sdk.Decode(secrets, credentials); err != nil {
		t.Errorf("the credentials %v: %v", slices.Sorted(maps.Keys(secrets)), err)
	}
}

// malformed gives what is wrong with a description by itself.
func malformed(description *adiv1.DescribeResponse) []string {
	var faults []string
	seen := map[string]bool{}
	check := func(name, help string) {
		switch {
		case name == "":
			faults = append(faults, "a key has no name")
		case seen[name]:
			faults = append(faults, name+" is there twice")
		}
		seen[name] = true
		if strings.TrimSpace(help) == "" || strings.Contains(help, "\n") {
			faults = append(faults, name+" lacks one line of help")
		}
	}
	for _, setting := range description.GetSettings() {
		check(setting.GetName(), setting.GetHelp())
		if setting.GetKind() == "" {
			faults = append(faults, setting.GetName()+" has no kind")
		}
	}
	for _, credential := range description.GetCredentials() {
		check(credential.GetName(), credential.GetHelp())
	}
	for i, group := range description.GetCredentialGroups() {
		if !slices.ContainsFunc(group.GetCredentials(), (*adiv1.Credential).GetRequired) {
			faults = append(faults, fmt.Sprintf("credential group %d has no required key", i+1))
		}
		for _, credential := range group.GetCredentials() {
			check(credential.GetName(), credential.GetHelp())
		}
	}
	return faults
}

// mismatches gives where a working account is not what the description says.
func mismatches(description *adiv1.DescribeResponse, account *adiv1.Provider) []string {
	var faults []string
	settings := maps.Clone(account.GetSettings().GetFields())
	for _, setting := range description.GetSettings() {
		name := setting.GetName()
		value, given := settings[name]
		delete(settings, name)
		switch {
		case !given && setting.GetRequired():
			faults = append(faults, "the setting "+name+" is required, and the account works without it")
		case given && !hasKind(value, setting.GetKind()):
			faults = append(faults, "the setting "+name+" is not a "+setting.GetKind()+" in the account")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		faults = append(faults, "the setting "+name+" of the account is not described")
	}

	credentials := maps.Clone(account.GetCredentials())
	described := description.GetCredentials()
	groups := groupsOf(description, account)
	if len(description.GetCredentialGroups()) > 0 && len(groups) != 1 {
		faults = append(faults, fmt.Sprintf("the account has credentials of %d groups, want 1", len(groups)))
	}
	for _, group := range groups {
		described = slices.Concat(described, group.GetCredentials())
	}
	for _, credential := range described {
		if _, given := credentials[credential.GetName()]; !given && credential.GetRequired() {
			faults = append(faults, "the credential "+credential.GetName()+" is required, and the account works without it")
		}
		delete(credentials, credential.GetName())
	}
	for _, name := range slices.Sorted(maps.Keys(credentials)) {
		faults = append(faults, "the credential "+name+" of the account is not described")
	}
	return faults
}

// hasKind says whether a value is of a kind, as far as the kind is one that every caller knows.
func hasKind(value *structpb.Value, kind string) bool {
	switch value.GetKind().(type) {
	case *structpb.Value_StringValue:
		return kind != sdk.Number
	case *structpb.Value_NumberValue:
		return kind != sdk.Text
	}
	return kind != sdk.Text && kind != sdk.Number
}

// groupsOf gives the credential groups that the account has a credential of.
func groupsOf(description *adiv1.DescribeResponse, account *adiv1.Provider) []*adiv1.CredentialGroup {
	var groups []*adiv1.CredentialGroup
	for _, group := range description.GetCredentialGroups() {
		if slices.ContainsFunc(group.GetCredentials(), func(credential *adiv1.Credential) bool {
			_, given := account.GetCredentials()[credential.GetName()]
			return given
		}) {
			groups = append(groups, group)
		}
	}
	return groups
}

// lacking is an account without one of its keys.
type lacking struct {
	key      string
	required bool
	account  *adiv1.Provider
}

// withoutEachKey gives a working account without one described key at a time, for each key it has.
func withoutEachKey(description *adiv1.DescribeResponse, account *adiv1.Provider) []lacking {
	var accounts []lacking
	for _, setting := range description.GetSettings() {
		if _, given := account.GetSettings().GetFields()[setting.GetName()]; given {
			without := proto.CloneOf(account)
			delete(without.GetSettings().GetFields(), setting.GetName())
			accounts = append(accounts, lacking{setting.GetName(), setting.GetRequired(), without})
		}
	}
	credentials := description.GetCredentials()
	for _, group := range groupsOf(description, account) {
		credentials = slices.Concat(credentials, group.GetCredentials())
	}
	for _, credential := range credentials {
		if _, given := account.GetCredentials()[credential.GetName()]; given {
			without := proto.CloneOf(account)
			delete(without.GetCredentials(), credential.GetName())
			accounts = append(accounts, lacking{credential.GetName(), credential.GetRequired(), without})
		}
	}
	return accounts
}
