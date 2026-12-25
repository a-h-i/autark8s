// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/check/home"
)

var schemas = map[string]func() (*jsonschema.Schema, error){
	"topology/hosts":     schema("host"),
	"topology/clusters":  schema("cluster"),
	"topology/vswitches": schema("vswitch"),
	".":                  schema("project"),
}

func schema(name string) func() (*jsonschema.Schema, error) {
	return sync.OnceValues(func() (*jsonschema.Schema, error) {
		path := "share/schemas/" + name + ".schema.json"
		raw, err := home.FS.ReadFile(path)
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		c := jsonschema.NewCompiler()
		c.UseLoader(jsonschema.SchemeURLLoader{})
		c.AssertFormat()
		url := "file:///" + path
		if err := c.AddResource(url, doc); err != nil {
			return nil, err
		}
		return c.Compile(url)
	})
}

// SchemaFile reports whether a project-relative path has a topology or project schema.
func SchemaFile(path string) bool {
	dir := filepath.Dir(path)
	return path == "autark8s.yaml" || dir != "." && schemas[dir] != nil && strings.HasSuffix(path, ".yaml")
}

// Validate returns the checked document for a project-relative path.
func Validate(path string, raw []byte) (map[string]any, error) {
	return validate(path, raw, false)
}

// ValidateInventory requires one document per topology file.
func ValidateInventory(path string, raw []byte) (map[string]any, error) {
	return validate(path, raw, true)
}

func validate(path string, raw []byte, single bool) (map[string]any, error) {
	if !SchemaFile(path) {
		return nil, fmt.Errorf("%s: no schema", path)
	}
	s, err := schemas[filepath.Dir(path)]()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var value any
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&value); err != nil && err != io.EOF {
		return nil, fmt.Errorf("%s: invalid YAML%s", path, NearLine(err))
	}
	if single && decoder.Decode(new(yaml.Node)) != io.EOF {
		return nil, fmt.Errorf("%s: expected one YAML document", path)
	}
	if err := s.Validate(value); err != nil {
		var lines []string
		diagnostics(err.(*jsonschema.ValidationError), &lines)
		slices.Sort(lines)
		return nil, errors.New(path + ":\n" + strings.Join(slices.Compact(lines), "\n"))
	}
	doc := value.(map[string]any)
	if file := filepath.Base(path); path != "autark8s.yaml" && doc["name"] != strings.TrimSuffix(file, ".yaml") {
		return nil, fmt.Errorf("%s: name is %s, but the file is %s", path, doc["name"], file)
	}
	if filepath.Dir(path) == "topology/clusters" {
		pools := doc["node_pools"].(map[string]any)
		owners := map[string]string{}
		for _, pool := range slices.Sorted(maps.Keys(pools)) {
			nodes := pools[pool].(map[string]any)["nodes"].(map[string]any)
			for _, name := range slices.Sorted(maps.Keys(nodes)) {
				if first, ok := owners[name]; ok {
					return nil, fmt.Errorf("%s: duplicate node %s in node_pools %s and %s", path, name, first, pool)
				}
				owners[name] = pool
			}
		}
	}
	return doc, nil
}

var parserLine = regexp.MustCompile(`^yaml: (?:unmarshal errors:\n  )?line (\d+): `)

// NearLine returns " near line N" with the line a YAML error starts with, or nothing. The rest of the error can quote the file.
func NearLine(err error) string {
	if match := parserLine.FindStringSubmatch(err.Error()); match != nil {
		return " near line " + match[1]
	}
	return ""
}

var fieldPattern = regexp.MustCompile("^[A-Za-z0-9._-]{1,128}$")

func field(s string) string {
	if fieldPattern.MatchString(s) {
		return s
	}
	return "<key>"
}

func diagnostics(e *jsonschema.ValidationError, lines *[]string) {
	path := ""
	for _, part := range e.InstanceLocation {
		path += "/" + field(part)
	}
	add := func(msg string) { *lines = append(*lines, fmt.Sprintf("  - at '%s': %s", path, msg)) }
	switch k := e.ErrorKind.(type) {
	case *kind.PropertyNames:
		add("invalid propertyName '" + field(k.Property) + "'")
	case *kind.AdditionalProperties:
		for _, name := range k.Properties {
			add("additional properties '" + field(name) + "' not allowed")
		}
	case *kind.Required:
		for _, name := range k.Missing {
			add("missing property '" + name + "'")
		}
	case *kind.Format:
		add("invalid " + k.Want + " format")
	case *kind.InvalidJsonValue:
		add("invalid JSON value")
	case *kind.Type:
		add("expected " + strings.Join(k.Want, " or "))
	case *kind.Enum:
		add(fmt.Sprintf("value must be one of %v", k.Want))
	case *kind.Minimum:
		add("minimum: got " + k.Got.RatString() + ", want " + k.Want.RatString())
	case *kind.Maximum:
		add("maximum: got " + k.Got.RatString() + ", want " + k.Want.RatString())
	default:
		if len(e.Causes) == 0 {
			add("failed " + strings.Join(k.KeywordPath(), "/") + " validation")
		}
		for _, cause := range e.Causes {
			diagnostics(cause, lines)
		}
	}
}
