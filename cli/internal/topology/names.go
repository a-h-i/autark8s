// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Kind is what a topology file with a name describes.
type Kind string

// The kinds of topology file, each with the word a message calls it by.
const (
	ClusterKind Kind = "cluster"
	HostKind    Kind = "host"
	VSwitchKind Kind = "vSwitch"
)

func (k Kind) file(root, name string) string {
	switch k {
	case ClusterKind:
		return ClusterFile(root, name)
	case HostKind:
		return HostFile(root, name)
	}
	return VSwitchFile(root, name)
}

// namePattern is the grammar of the names of clusters, hosts and vSwitches; the schemas hold the same one.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// NameError refuses a name, or a file that says another one.
type NameError struct{ message string }

func (e *NameError) Error() string { return e.message }

// CheckName refuses a name that no file of the kind can have.
func CheckName(kind Kind, name string) error {
	if namePattern.MatchString(name) {
		return nil
	}
	return &NameError{fmt.Sprintf("%q is not a %s's name: lower-case letters, digits and dashes, starting with a letter", name, kind)}
}

// hostLabel is what one part of a host name can be.
var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// IngestWayOut follows the refusal of an ingest's cluster that is in autark8s.yaml already.
const IngestWayOut = "; name another with `autark8s observability set --cluster <name> [--url <url>]`, or, if no cluster needs Alloy or LGTM, drop the ingest with `autark8s observability unset`"

// EmptyIngestCluster refuses an empty observability.ingest.cluster, which no command gets past.
const EmptyIngestCluster = "must be a string that is not empty; correct it by hand"

// CheckIngestName refuses a name that observability.ingest.cluster can't hold.
func CheckIngestName(name string) error {
	if err := CheckName(ClusterKind, name); err != nil {
		return err
	}
	if hostLabel.MatchString(name) {
		return nil
	}
	return &NameError{fmt.Sprintf("%q can't be the ingest: its default address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit", name)}
}

// CheckFile refuses a bad file name, then a `name` in raw that is not the file's, and then a value with
// a tag such as !!binary. A file that is no YAML passes.
func CheckFile(kind Kind, name string, raw []byte) error {
	if err := CheckName(kind, name); err != nil {
		return err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil
	}
	root := file.Docs()[0]
	var document struct {
		Name any `yaml:"name"`
	}
	if root.Decode(&document) != nil {
		return nil
	}
	path := filepath.ToSlash(kind.file("", name))
	node := root.Get("name")
	said, isText := node.Text()
	switch {
	case document.Name == nil:
		return &NameError{fmt.Sprintf("%s: it has no name, and the file is %s.yaml: add name: %s", path, name, name)}
	case !node.Exists():
		return &NameError{fmt.Sprintf("%s: a key has an anchor, is not a string or is given twice, so its name can't be read: correct that key", path)}
	case !isText:
		return &NameError{fmt.Sprintf("%s: name is not a string, but the file is %s.yaml: correct the one that is wrong", path, name)}
	case said != name:
		return &NameError{fmt.Sprintf("%s: name is %s, but the file is %s.yaml: correct the one that is wrong", path, Printable(said), name)}
	}
	if line := file.OtherTag(); line > 0 {
		return fmt.Errorf("%s: line %d: a value has a tag such as !!binary: write it as plain text", path, line)
	}
	return nil
}

// Printable quotes a value that is empty or could act on a terminal.
func Printable(value string) string {
	if value == "" || strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(value)
	}
	return value
}

// ReadNamed reads the file of the kind that is looked up by name, and refuses a wrong name. A bad one is refused before the file is opened.
func ReadNamed(root string, kind Kind, name string) ([]byte, error) {
	return readNamed(os.ReadFile, root, kind, name)
}

// Reader gives the content of the file at path.
type Reader func(path string) ([]byte, error)

func readNamed(read Reader, root string, kind Kind, name string) ([]byte, error) {
	if err := CheckName(kind, name); err != nil {
		return nil, err
	}
	raw, err := read(kind.file(root, name))
	if err != nil {
		return nil, err
	}
	return raw, CheckFile(kind, name, raw)
}

// RefusedName is ReadNamed's refusal of the name alone: a file that is missing or can't be read passes.
func RefusedName(root string, kind Kind, name string) error {
	_, err := ReadNamed(root, kind, name)
	var refused *NameError
	if errors.As(err, &refused) {
		return refused
	}
	return nil
}

// CheckFiles refuses the project at root when a file of the kind has a wrong name; a file that can't be read passes.
func CheckFiles(root string, kind Kind) error {
	names, err := fileNames(root, kind.file("", "*"))
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := RefusedName(root, kind, name); err != nil {
			return err
		}
	}
	return nil
}
