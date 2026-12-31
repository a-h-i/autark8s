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
// no value of the account. Run calls it with its own account; a driver with several credential types calls it with an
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
	accounts, fault := withoutEachKey(describe(t, driver), account)
	if fault != "" {
		t.Fatalf("describe: %s", fault)
	}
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
	for _, without := range accounts {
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
	if refused {
		if err == nil || sdk.AsError(err).Code != sdk.InvalidArgument {
			return fmt.Sprintf("the key is described as required, and the driver gives %v, want %s", err, sdk.InvalidArgument)
		}
		return ""
	}
	atProvider := []sdk.Code{sdk.NotFound, sdk.Unauthenticated, sdk.PermissionDenied, sdk.Unavailable}
	if err != nil && !slices.Contains(atProvider, sdk.AsError(err).Code) {
		return fmt.Sprintf("the account has every required key, and the driver gives %v", err)
	}
	return ""
}

// malformed gives what is wrong with a description by itself.
func malformed(description *adiv1.DescribeResponse) []string {
	var faults []string
	check := func(seen map[string]bool, name, help, dataType string, allowed ...string) {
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
		if !slices.Contains(allowed, dataType) {
			faults = append(faults, fmt.Sprintf("%s has the data type %q, want one of %q", name, dataType, allowed))
		}
	}
	settings := map[string]bool{}
	for _, setting := range description.GetSettings() {
		check(settings, setting.GetName(), setting.GetHelp(), setting.GetDataType(), sdk.String, sdk.Number, sdk.MultilineText)
	}
	types := description.GetCredentialTypes()
	if len(types) == 0 {
		faults = append(faults, "there is no credential type")
	}
	names := map[string]bool{}
	for i, credentialType := range types {
		name := credentialType.GetName()
		switch {
		case strings.TrimSpace(name) == "" || strings.Contains(name, "\n"):
			faults = append(faults, fmt.Sprintf("credential type %d lacks a name of one line", i+1))
		case names[name]:
			faults = append(faults, "two credential types have the name "+name)
		}
		names[name] = true
		seen := maps.Clone(settings)
		for _, field := range credentialType.GetFields() {
			check(seen, field.GetName(), field.GetHelp(), field.GetDataType(), sdk.String, sdk.MultilineText)
		}
		if len(required(credentialType)) == 0 {
			faults = append(faults, fmt.Sprintf("the credential type %q has no required field", name))
			continue
		}
		for j, other := range types {
			if i != j && holds(other, required(credentialType)) {
				faults = append(faults, fmt.Sprintf("the credential type %q has all the required fields of %q", other.GetName(), name))
			}
		}
	}
	return faults
}

// required gives the names of a type's required fields.
func required(credentialType *adiv1.CredentialType) []string {
	var names []string
	for _, field := range credentialType.GetFields() {
		if field.GetRequired() {
			names = append(names, field.GetName())
		}
	}
	return names
}

// holds says whether a type has a field of each name.
func holds(credentialType *adiv1.CredentialType, names []string) bool {
	for _, name := range names {
		if !slices.ContainsFunc(credentialType.GetFields(), func(field *adiv1.CredentialField) bool { return field.GetName() == name }) {
			return false
		}
	}
	return true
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
		case given && !hasDataType(value, setting.GetDataType()):
			faults = append(faults, "the setting "+name+" is not a "+setting.GetDataType()+" in the account")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		faults = append(faults, "the setting "+name+" of the account is not described")
	}

	credentialType, fault := typeOf(description, account)
	if fault != "" {
		return append(faults, fault)
	}
	for _, name := range slices.Sorted(maps.Keys(account.GetCredentials())) {
		if !holds(credentialType, []string{name}) {
			faults = append(faults, fmt.Sprintf("the credential type %q has no field %s, and the account has it", credentialType.GetName(), name))
		}
	}
	return faults
}

func hasDataType(value *structpb.Value, dataType string) bool {
	switch value.GetKind().(type) {
	case *structpb.Value_StringValue:
		return dataType == sdk.String || dataType == sdk.MultilineText
	case *structpb.Value_NumberValue:
		return dataType == sdk.Number
	}
	return false
}

// typeOf gives the type of the account's credential, the one whose required fields are all there, or what is wrong.
func typeOf(description *adiv1.DescribeResponse, account *adiv1.Provider) (*adiv1.CredentialType, string) {
	var fitting []*adiv1.CredentialType
	var names []string
	for _, credentialType := range description.GetCredentialTypes() {
		lacks := func(name string) bool {
			_, given := account.GetCredentials()[name]
			return !given
		}
		if !slices.ContainsFunc(required(credentialType), lacks) {
			fitting = append(fitting, credentialType)
			names = append(names, credentialType.GetName())
		}
	}
	if len(fitting) != 1 {
		return nil, fmt.Sprintf("the account has all the required fields of %d credential types %q, want 1", len(fitting), names)
	}
	return fitting[0], ""
}

// lacking is an account without one of its keys.
type lacking struct {
	key      string
	required bool
	account  *adiv1.Provider
}

// withoutEachKey gives a working account without one described key at a time, for each key it has, or what is wrong with
// its credential.
func withoutEachKey(description *adiv1.DescribeResponse, account *adiv1.Provider) ([]lacking, string) {
	credentialType, fault := typeOf(description, account)
	if fault != "" {
		return nil, fault
	}
	var accounts []lacking
	for _, setting := range description.GetSettings() {
		if _, given := account.GetSettings().GetFields()[setting.GetName()]; given {
			without := proto.CloneOf(account)
			delete(without.GetSettings().GetFields(), setting.GetName())
			accounts = append(accounts, lacking{setting.GetName(), setting.GetRequired(), without})
		}
	}
	for _, field := range credentialType.GetFields() {
		if _, given := account.GetCredentials()[field.GetName()]; given {
			without := proto.CloneOf(account)
			delete(without.GetCredentials(), field.GetName())
			accounts = append(accounts, lacking{field.GetName(), field.GetRequired(), without})
		}
	}
	return accounts, ""
}
