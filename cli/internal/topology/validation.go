// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	urlpath "path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/a-h-i/autark8s/cli/internal/check/home"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

var schemas = map[string]func() (*jsonschema.Schema, error){
	"topology/hosts":     schema("host"),
	"topology/clusters":  schema("cluster"),
	"topology/vswitches": schema("vswitch"),
	".":                  schema("project"),
}

// schema gives the shipped schema, or only its rules for the named fields.
func schema(name string, fields ...string) func() (*jsonschema.Schema, error) {
	if len(fields) == 0 {
		return compile(name, nil)
	}
	return compile(name, func(doc map[string]any) { narrow(doc, fields) })
}

// compile gives the shipped schema, as change leaves it when there is one.
func compile(name string, change func(map[string]any)) func() (*jsonschema.Schema, error) {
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
		if change != nil {
			change(doc.(map[string]any))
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

// narrow leaves only the rules for the fields in a schema of an object.
func narrow(schema map[string]any, fields []string) {
	other := func(name string) bool { return !slices.Contains(fields, name) }
	maps.DeleteFunc(schema["properties"].(map[string]any), func(name string, _ any) bool { return other(name) })
	if required, ok := schema["required"].([]any); ok {
		schema["required"] = slices.DeleteFunc(required, func(name any) bool { return other(name.(string)) })
	}
	delete(schema, "additionalProperties")
}

// spare leaves out the rules for the fields in a schema of an object, and still knows them.
func spare(schema map[string]any, fields []string) {
	properties := schema["properties"].(map[string]any)
	for _, name := range fields {
		properties[name] = true
	}
	if required, ok := schema["required"].([]any); ok {
		schema["required"] = slices.DeleteFunc(required, func(name any) bool { return slices.Contains(fields, name.(string)) })
	}
}

// SchemaFile reports whether a project-relative path has a topology or project schema.
func SchemaFile(path string) bool {
	dir := filepath.Dir(path)
	return path == "autark8s.yaml" || dir != "." && schemas[dir] != nil && strings.HasSuffix(path, ".yaml")
}

// Validate returns the one checked document of a project-relative path.
func Validate(path string, raw []byte) (map[string]any, error) {
	if !SchemaFile(path) {
		return nil, fmt.Errorf("%s: no schema", path)
	}
	return validateWhole(path, raw, schemas[filepath.Dir(path)])
}

// validateWhole is validate with the rules on the whole file that no schema can hold.
func validateWhole(path string, raw []byte, schema func() (*jsonschema.Schema, error)) (map[string]any, error) {
	doc, err := validate(path, raw, schema)
	var refused *NameError
	if err != nil && (doc == nil || !errors.As(err, &refused)) {
		return nil, err
	}
	if filepath.Dir(path) == "topology/clusters" {
		if twice := checkNodesOnce(path, doc); twice != nil {
			return nil, errors.Join(err, twice)
		}
	}
	if err != nil {
		return nil, err
	}
	if err := checkRetention(path, doc); err != nil {
		return nil, err
	}
	if err := checkEtcdBackups(path, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// checkNodesOnce refuses a node that two node pools of a cluster have; doc passed the schema.
func checkNodesOnce(path string, doc map[string]any) error {
	pools, _ := doc["node_pools"].(map[string]any)
	owners := map[string]string{}
	for _, pool := range slices.Sorted(maps.Keys(pools)) {
		nodes := pools[pool].(map[string]any)["nodes"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(nodes)) {
			if first, ok := owners[name]; ok {
				return fmt.Errorf("%s: duplicate node %s in node_pools %s and %s", path, name, first, pool)
			}
			owners[name] = pool
		}
	}
	return nil
}

// kinds are the topology folders whose files carry a name.
var kinds = map[string]Kind{"topology/hosts": HostKind, "topology/clusters": ClusterKind, "topology/vswitches": VSwitchKind}

// validate checks the one document of a path against its name and schema; a *NameError joins the schema's other faults.
func validate(path string, raw []byte, schema func() (*jsonschema.Schema, error)) (map[string]any, error) {
	s, err := schema()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var value any
	file, err := yamledit.Parse(raw)
	if err == nil {
		err = file.Docs()[0].Decode(&value)
	}
	wrongName := checkWritten(path, value, raw)
	if err != nil {
		return nil, errors.Join(wrongName, fmt.Errorf("%s: invalid YAML%s", path, NearLine(err)))
	}
	if len(file.Docs()) > 1 {
		return nil, errors.Join(wrongName, fmt.Errorf("%s: expected one YAML document", path))
	}
	if err := s.Validate(value); err != nil {
		var lines []string
		diagnostics(err.(*jsonschema.ValidationError), &lines)
		if wrongName != nil {
			lines = withoutName(lines)
		}
		if len(lines) == 0 {
			return nil, wrongName
		}
		slices.Sort(lines)
		lines = slices.Compact(lines)
		if path == "autark8s.yaml" {
			// Two hidden names give the same line, so these are added after the compaction.
			lines = sayBadNames(value, lines)
			slices.Sort(lines)
		}
		return nil, errors.Join(wrongName, errors.New(path+":\n"+strings.Join(lines, "\n")))
	}
	doc, _ := value.(map[string]any)
	return doc, wrongName
}

// checkWritten is CheckFile for a topology file that holds a mapping; one that doesn't is judged by its file name alone.
func checkWritten(path string, value any, raw []byte) error {
	kind, ok := kinds[filepath.ToSlash(filepath.Dir(path))]
	if !ok {
		return nil
	}
	name := strings.TrimSuffix(filepath.Base(path), ".yaml")
	if _, mapping := value.(map[string]any); !mapping {
		return CheckName(kind, name)
	}
	return CheckFile(kind, name, raw)
}

// withoutName leaves out what the schema says of the name itself.
func withoutName(lines []string) []string {
	return slices.DeleteFunc(lines, func(line string) bool {
		return strings.HasPrefix(line, "  - at '/name': ") || line == "  - at '': missing property 'name'"
	})
}

// NameAlone returns the refused name in err when it holds one, else err.
func NameAlone(err error) error {
	var refused *NameError
	if errors.As(err, &refused) {
		return refused
	}
	return err
}

var parserLine = regexp.MustCompile(`^yaml: (?:unmarshal errors:\n  |cannot read )?line (\d+)(?:: |$)`)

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

// patternHints are what to write for a value whose pattern says little, by its path.
var patternHints = map[string]string{
	"/kubernetes_version":        "must be a version that starts with v, for example kubernetes_version: v1.37.4",
	"/talos_version":             "must be a version that starts with v, for example talos_version: v1.15.0",
	"/etcd/backups/schedule":     "must be five cron fields, in UTC, for example schedule: \"17 2 * * *\" for each night at 02:17",
	"/etcd/backups/s3/endpoint":  "must be an https URL, for example endpoint: https://s3.example.com",
	"/etcd/backups/s3/bucket":    "must be 3 to 63 lower-case letters, digits, dots and hyphens, starting and ending with a letter or digit",
	"/etcd/backups/s3/region":    "must be lower-case letters, digits, dashes and dots, starting with a letter",
	"/clusters/*/addresses/*/ip": "must be an IPv4 address, for example ip: 192.0.2.2",
}

// hostPath is where a cluster's topology file names a host.
var hostPath = regexp.MustCompile(`^/hosts/[0-9]+$|^/node_pools/[^/]+/nodes/[^/]+/host$`)

var blockPath = regexp.MustCompile(`^/clusters/[^/]+/addresses/[0-9]+/`)

// nameless is path with the cluster and the block of a vSwitch's address left out.
func nameless(path string) string {
	return blockPath.ReplaceAllString(path, "/clusters/*/addresses/*/")
}

func diagnostics(e *jsonschema.ValidationError, lines *[]string) {
	path := ""
	for _, part := range e.InstanceLocation {
		path += "/" + field(part)
	}
	add := func(msg string) { *lines = append(*lines, fmt.Sprintf("  - at '%s': %s", path, msg)) }
	switch k := e.ErrorKind.(type) {
	// jsonschema aliases this error's location: santhosh-tekuri/jsonschema#276.
	case *kind.PropertyNames:
		section := urlpath.Base(strings.TrimSuffix(e.SchemaURL, "/propertyNames"))
		msg := "invalid propertyName '" + field(k.Property) + "' in " + section
		if section == "clusters" && slices.Contains(reservedNames, k.Property) {
			msg = "'" + k.Property + "' is a reserved name, which no cluster can have"
		}
		*lines = append(*lines, "  - "+msg)
	case *kind.AdditionalProperties:
		for _, name := range k.Properties {
			add("additional properties '" + field(name) + "' not allowed")
		}
	case *kind.Required:
		for _, name := range k.Missing {
			add("missing property '" + name + "'")
		}
	case *kind.Not:
		if hostPath.MatchString(path) {
			add("is a reserved name, which no host can have")
		} else {
			add("not allowed")
		}
	case *kind.FalseSchema:
		add("not allowed")
	case *kind.Format:
		add("invalid " + k.Want + " format")
	case *kind.InvalidJsonValue:
		add("invalid JSON value")
	case *kind.Pattern:
		if hint, ok := patternHints[nameless(path)]; ok {
			add(hint)
		} else {
			add("failed pattern validation")
		}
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
