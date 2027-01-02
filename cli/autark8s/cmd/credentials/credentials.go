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

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/output/terminal"
	"github.com/a-h-i/autark8s/cli/internal/printable"
)

// Usage is the help of the flag whose value is Read's from.
const Usage = "the file with the credentials as one JSON or YAML mapping, or - to read it from stdin; left out, a terminal asks for them"

// Read takes one whole credential of a type the driver accepts, from the file from, from stdin for "-", or from the person for "". In a
// terminal it asks for what is missing. files are the paths of the readable files it took a value from. Check comes first.
func Read(s *interact.Session, accepted dns.Accepted, from string) (given map[string]string, files []string, err error) {
	source := "the credentials"
	switch from {
	case "":
	case "-":
		source = "the credentials on stdin"
		given, err = fromStdin(s)
	default:
		source = "the file of --credentials"
		files = readable(from)
		given, err = fromFile(from)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", source, err)
	}
	given, types, err := accepted.Take(given)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", source, err)
	}
	if whole, err := accepted.Whole(given); err == nil {
		return whole, files, nil
	}
	if s.Terminal() {
		asked, err := ask(s, types, given)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, asked...)
	}
	whole, err := accepted.Whole(given)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", source, err)
	}
	return whole, files, nil
}

// Check refuses stdin as the source when it is a terminal, and a file that is not there. A command calls it before its first question.
func Check(s *interact.Session, from string) error {
	if from == "-" && s.Terminal() {
		return errors.New("the credentials on stdin: a terminal would show them: pipe them in, or leave the flag out to be asked")
	}
	if from == "" || from == "-" {
		return nil
	}
	if _, err := os.Stat(homepath.Expand(from)); err != nil {
		return fmt.Errorf("the file of --credentials: %w", unnamed(err))
	}
	return nil
}

// WarnReadable says to delete the files that still hold the credentials readable.
func WarnReadable(w io.Writer, files []string) {
	view := terminal.New(w, w)
	output.Show(view, ReadableWarnings(files))
}

// ReadableWarnings names the credential sources that can be deleted after saving.
func ReadableWarnings(files []string) []output.Part {
	var parts []output.Part
	for _, file := range files {
		parts = append(parts, output.Message{Warning: true, Stderr: true, Text: "delete " + file + " once you no longer need it: it holds the credentials readable"})
	}
	return parts
}

func fromStdin(s *interact.Session) (map[string]string, error) {
	raw, err := s.Rest()
	if err != nil {
		return nil, err
	}
	return dns.ParseCredentials(raw)
}

func fromFile(path string) (map[string]string, error) {
	raw, err := read(path)
	if err != nil {
		return nil, err
	}
	return dns.ParseCredentials(raw)
}

// read is the file's content.
func read(path string) ([]byte, error) {
	raw, err := os.ReadFile(homepath.Expand(path))
	return raw, unnamed(err)
}

// unnamed is the error without the file's path, where a person can have put the credential itself.
func unnamed(err error) error {
	var failed *os.PathError
	if errors.As(err, &failed) {
		return fmt.Errorf("it can't be read: %w", failed.Err)
	}
	return err
}

// readable is the path of a file that stays on the disk, and nothing for a pipe.
func readable(path string) []string {
	if info, err := os.Stat(homepath.Expand(path)); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return []string{path}
}

// ask adds to given the fields it lacks of one of the types, and returns the files it read one from. What is optional is asked for only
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
		value, file, err := askField(s, f)
		if err != nil {
			return nil, err
		}
		given[f.GetName()] = value
		files = append(files, readable(file)...)
	}
	return files, nil
}

// askField asks for a field's value, or for the path of a file that holds it when it can have several lines.
func askField(s *interact.Session, f *adiv1.CredentialField) (value, file string, err error) {
	name := printable.Text(f.GetName())
	prompt := name + ", " + printable.Text(f.GetHelp())
	v := interact.Hidden(name, prompt, &value)
	if f.GetMultiline() {
		v = interact.Arg(name, prompt+" (path of a file that holds it)", &file)
		v.Check = func(path string) error {
			raw, err := read(path)
			value = string(raw)
			return err
		}
	}
	if f.GetRequired() {
		err = s.Fill([]interact.Value{v}, nil)
	} else {
		err = s.Offer(v)
	}
	return value, file, err
}
