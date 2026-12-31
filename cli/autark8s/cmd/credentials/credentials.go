// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package credentials takes a DNS driver's credentials from a person or a script: typed at a hidden prompt, from a file or on stdin.
package credentials

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// Usage is the help of the flag whose value is Read's from.
const Usage = "the file with the credentials as one JSON or YAML mapping, or - to read it from stdin; left out, a terminal asks for them"

// Read takes one whole credential of a type the driver accepts, from the file from, from stdin for "-", or from the person for "". In a
// terminal it asks for what is missing. files are the paths of the regular files it read, also with an error.
func Read(s *interact.Session, accepted dns.Accepted, from string) (given map[string]string, files []string, err error) {
	source := "the credentials"
	switch from {
	case "":
	case "-":
		source = "the credentials on stdin"
		given, err = fromStdin(s)
	default:
		source = "the file of --credentials"
		var raw []byte
		if raw, files, err = read(from); err == nil {
			given, err = dns.ParseCredentials(raw)
		}
	}
	if err != nil {
		return nil, files, fmt.Errorf("%s: %w", source, err)
	}
	given, types, err := accepted.Take(given)
	if err != nil {
		return nil, files, fmt.Errorf("%s: %w", source, err)
	}
	if whole, err := accepted.Whole(given); err == nil {
		return whole, files, nil
	}
	if s.Terminal() {
		asked, err := ask(s, types, given)
		files = append(files, asked...)
		if err != nil {
			return nil, files, err
		}
	}
	whole, err := accepted.Whole(given)
	if err != nil {
		return nil, files, fmt.Errorf("%s: %w", source, err)
	}
	return whole, files, nil
}

// errShown refuses a terminal that is read as a file.
var errShown = errors.New("a terminal would show them: pipe them in, or leave the flag out to be asked")

// Check refuses stdin as the source when it is a terminal. A command calls it before its first question.
func Check(s *interact.Session, from string) error {
	if from == "-" && s.Terminal() {
		return fmt.Errorf("the credentials on stdin: %w", errShown)
	}
	return nil
}

func fromStdin(s *interact.Session) (map[string]string, error) {
	if s.Terminal() {
		return nil, errShown
	}
	raw, err := s.Rest()
	if err != nil {
		return nil, err
	}
	return dns.ParseCredentials(raw)
}

// read is the content of the file at path, and the path in regular when the file is a regular one, which stays readable. It refuses
// a terminal. Its error leaves out the path, where a person can have put the credential itself.
func read(path string) (raw []byte, regular []string, err error) {
	raw, regular, err = readOpened(path)
	var failed *os.PathError
	if errors.As(err, &failed) {
		err = fmt.Errorf("it can't be read: %w", failed.Err)
	}
	return raw, regular, err
}

func readOpened(path string) (raw []byte, regular []string, err error) {
	file, err := os.Open(homepath.Expand(path))
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	if term.IsTerminal(int(file.Fd())) {
		return nil, nil, errShown
	}
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if info.Mode().IsRegular() {
		regular = []string{path}
	}
	raw, err = io.ReadAll(file)
	return raw, regular, err
}

// ask adds to given the fields it lacks of one of the types, and returns the regular files it read. What is optional is asked for only
// when nothing was given.
func ask(s *interact.Session, types []*adiv1.CredentialType, given map[string]string) (files []string, err error) {
	chosen, offer := 0, len(given) == 0
	if len(types) > 1 {
		var lines []string
		for _, t := range types {
			lines = append(lines, dns.TypeLine(t))
		}
		if chosen, err = s.Choose("credential type", lines); err != nil {
			return nil, err
		}
	}
	for _, f := range types[chosen].GetFields() {
		if given[f.GetName()] != "" || !f.GetRequired() && !offer {
			continue
		}
		value, read, err := askField(s, f)
		files = append(files, read...)
		if err != nil {
			return files, err
		}
		given[f.GetName()] = value
	}
	return files, nil
}

// askField asks for a field's value, or for the path of a file that holds it when it can have several lines.
func askField(s *interact.Session, f *adiv1.CredentialField) (value string, files []string, err error) {
	name := printable.Text(f.GetName())
	prompt := name + ", " + printable.Text(f.GetHelp())
	v := interact.Hidden(name, prompt, &value)
	if f.GetMultiline() {
		var file string
		v = interact.Arg(name, prompt+" (path of a file that holds it)", &file)
		v.Check = func(path string) error {
			raw, from, err := read(path)
			value, files = string(raw), append(files, from...)
			return err
		}
	}
	if f.GetRequired() {
		err = s.Fill([]interact.Value{v}, nil)
	} else {
		err = s.Offer(v)
	}
	return value, files, err
}
