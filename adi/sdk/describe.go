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
// the word optional. A credential whose value can have several lines has the word multiline there. A struct embedded in
// credentials is a way of signing in, the first the one to offer.
//
// It panics on a field it can't describe. A driver with such a setting writes its Description out.
func Describe(settings, credentials any) *adiv1.DescribeResponse {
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
	for i := range taken.NumField() {
		field := taken.Field(i)
		if !field.Anonymous {
			description.Credentials = append(description.Credentials, credential(field))
			continue
		}
		group := &adiv1.CredentialGroup{}
		for j := range field.Type.NumField() {
			group.Credentials = append(group.Credentials, credential(field.Type.Field(j)))
		}
		description.CredentialGroups = append(description.CredentialGroups, group)
	}
	return description
}

func credential(field reflect.StructField) *adiv1.Credential {
	k := readKey(field)
	if kind(field) != Text {
		panic(k.name + " is a credential, which can only be text")
	}
	return &adiv1.Credential{Name: k.name, Required: k.required, Multiline: k.multiline, Help: k.help}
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
