// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk

import (
	"fmt"
	"reflect"
	"strings"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
)

// Kinds of a setting that every caller knows.
const (
	Text   = "text"
	Number = "number"
)

// Describe gives the description of the structs a driver passes to Decode, so a key it reads is a key it describes.
//
// Each field has its name in the tag json and its line of help in the tag help. It is required unless the tag adi has
// the word optional. A credential's field whose value can have several lines has the word multiline there.
//
// A struct embedded in credentials is one credential type, which also has the fields outside the embedded structs.
// Without an embedded struct, credentials is the one type. The names of the types come last, in the structs' order,
// which is the order to offer them in.
//
// It takes flat structs: exported strings and numbers, and in credentials embedded structs of strings with no tag of
// their own. It panics on any other field, on a type without a name, and on tags with which Decode would refuse a key it
// describes. A driver that needs more writes its Description out.
func Describe(settings, credentials any, typeNames ...string) *adiv1.DescribeResponse {
	description := &adiv1.DescribeResponse{}
	given := reflect.TypeOf(settings)
	for i := range given.NumField() {
		field := given.Field(i)
		k := readKey(field)
		if k.multiline {
			panic(k.name + " is a setting, which can't be multiline")
		}
		description.Settings = append(description.Settings, &adiv1.Setting{Name: k.name, Kind: kind(field), Required: k.required, Help: k.help})
	}
	taken := reflect.TypeOf(credentials)
	description.CredentialTypes = credentialTypes(taken)
	if len(typeNames) != len(description.CredentialTypes) {
		panic(fmt.Sprintf("the credentials have %d types, and %d names are given", len(description.CredentialTypes), len(typeNames)))
	}
	for i, name := range typeNames {
		if name == "" {
			panic(fmt.Sprintf("the name of credential type %d is empty", i+1))
		}
		description.CredentialTypes[i].Name = name
	}
	mustDecode(description, given, taken)
	return description
}

// credentialTypes gives the types a credentials struct holds, without their names.
func credentialTypes(credentials reflect.Type) []*adiv1.CredentialType {
	var embedded []int
	for i := range credentials.NumField() {
		field := credentials.Field(i)
		if !field.Anonymous {
			continue
		}
		if field.Type.Kind() != reflect.Struct {
			panic(field.Name + " is embedded, and not a struct")
		}
		embedded = append(embedded, i)
	}
	if len(embedded) == 0 {
		return []*adiv1.CredentialType{{Fields: credentialFields(credentials, -1)}}
	}
	var types []*adiv1.CredentialType
	for _, i := range embedded {
		types = append(types, &adiv1.CredentialType{Fields: credentialFields(credentials, i)})
	}
	return types
}

// credentialFields gives the fields of the type whose embedded struct is at an index, in the struct's order.
func credentialFields(credentials reflect.Type, own int) []*adiv1.CredentialField {
	var fields []*adiv1.CredentialField
	for i := range credentials.NumField() {
		field := credentials.Field(i)
		switch {
		case !field.Anonymous:
			fields = append(fields, credentialField(field))
		case i == own:
			for j := range field.Type.NumField() {
				fields = append(fields, credentialField(field.Type.Field(j)))
			}
		}
	}
	return fields
}

func credentialField(field reflect.StructField) *adiv1.CredentialField {
	k := readKey(field)
	if kind(field) != Text {
		panic(k.name + " is a credential's field, which can only be text")
	}
	return &adiv1.CredentialField{Name: k.name, Required: k.required, Multiline: k.multiline, Help: k.help}
}

// mustDecode panics unless Decode takes every key of a description into the structs it was made from.
func mustDecode(description *adiv1.DescribeResponse, settings, credentials reflect.Type) {
	values := map[string]any{}
	for _, setting := range description.GetSettings() {
		values[setting.GetName()] = "x"
		if setting.GetKind() == Number {
			values[setting.GetName()] = 1
		}
	}
	secrets := map[string]string{}
	for _, credentialType := range description.GetCredentialTypes() {
		for _, field := range credentialType.GetFields() {
			secrets[field.GetName()] = "x"
		}
	}
	if err := Decode(values, reflect.New(settings).Interface()); err != nil {
		panic(fmt.Sprintf("Decode refuses the settings as described: %v", err))
	}
	if err := Decode(secrets, reflect.New(credentials).Interface()); err != nil {
		panic(fmt.Sprintf("Decode refuses the credentials as described: %v", err))
	}
}

func kind(field reflect.StructField) string {
	switch field.Type.Kind() {
	case reflect.String:
		return Text
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return Number
	}
	panic(fmt.Sprintf("%s is a %s, which is neither text nor a number", field.Name, field.Type))
}

// key is what a field's tags say.
type key struct {
	name, help          string
	required, multiline bool
}

func readKey(field reflect.StructField) key {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	k := key{name: name, help: field.Tag.Get("help"), required: true}
	if k.name == "" || k.help == "" {
		panic(field.Name + " lacks the tag json or help")
	}
	for word := range strings.SplitSeq(field.Tag.Get("adi"), ",") {
		switch word {
		case "":
		case "optional":
			k.required = false
		case "multiline":
			k.multiline = true
		default:
			panic(fmt.Sprintf("%s has the unknown word %q in its tag adi", field.Name, word))
		}
	}
	return k
}
