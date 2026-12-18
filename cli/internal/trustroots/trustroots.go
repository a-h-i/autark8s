// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package trustroots reads the private CA roots that trust.roots of autark8s.yaml lists. It refuses a file by the
// trust-roots check's rules, with its messages, and also parses each certificate as X.509.
package trustroots

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

var (
	wholeBegin = regexp.MustCompile(`^-----BEGIN ([^-]+)-----$`)
	wholeEnd   = regexp.MustCompile(`^-----END ([^-]+)-----$`)
	base64Body = regexp.MustCompile(`^[A-Za-z0-9+/]+(=|==)?$`)
)

// Read gives the certificates of every file the project at root lists, in order, as PEM; nil when it lists none.
func Read(root string) ([]byte, error) {
	paths, err := listed(root)
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	var out []byte
	var problems []string
	for _, p := range paths {
		certs, fileProblems := readFile(root, resolvedRoot, p)
		problems = append(problems, fileProblems...)
		for _, c := range certs {
			out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c})...)
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	return out, nil
}

// listed are the paths trust.roots names, without repeats.
func listed(root string) ([]string, error) {
	s, err := project.ReadSettings(root)
	if err != nil || s.Trust.Roots == nil {
		return nil, err
	}
	list, ok := s.Trust.Roots.([]any)
	var paths []string
	for _, v := range list {
		p, isString := v.(string)
		if !isString || p == "" {
			ok = false
		}
		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	if !ok || len(paths) == 0 {
		return nil, fmt.Errorf("%s: trust.roots must be a list of paths", project.File)
	}
	return paths, nil
}

// readFile gives the DER of each certificate in the file at p, or the file's problems.
func readFile(root, resolvedRoot, p string) ([][]byte, []string) {
	if filepath.IsAbs(p) || slices.Contains(strings.Split(p, "/"), "..") {
		return nil, []string{p + " leaves the project: name it from the project's root, with no .. part"}
	}
	file := filepath.Join(root, p)
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return nil, []string{p + ": trust.roots names it, but there is no such file"}
	}
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return nil, []string{p + ": " + err.Error()}
	}
	if !strings.HasPrefix(resolved, resolvedRoot+string(filepath.Separator)) {
		return nil, []string{fmt.Sprintf("%s: resolves to %s, outside the project", p, resolved)}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, []string{p + ": " + err.Error()}
	}
	if !utf8.Valid(raw) {
		return nil, []string{p + " is not a text file"}
	}
	bodies, problems := certificateBodies(string(raw))
	var certs [][]byte
	for i, body := range bodies {
		der, err := base64.StdEncoding.DecodeString(body)
		if err == nil {
			_, err = x509.ParseCertificate(der)
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("block %d is not an X.509 certificate", i+1))
			continue
		}
		certs = append(certs, der)
	}
	for i := range problems {
		problems[i] = p + ": " + problems[i]
	}
	return certs, problems
}

// certificateBodies gives the base64 body of each block in text, or the text's problems in the trust-roots check's words.
func certificateBodies(text string) ([]string, []string) {
	var bodies, problems []string
	var body strings.Builder
	blocks, open, kind := 0, false, ""
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for n, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		begin, end := wholeBegin.FindStringSubmatch(line), wholeEnd.FindStringSubmatch(line)
		switch {
		case strings.Contains(line, "-----BEGIN") && begin == nil:
			problems = append(problems, fmt.Sprintf("line %d is a BEGIN line that is not whole", n+1))
		case !open && begin != nil:
			open, kind = true, begin[1]
			blocks++
			body.Reset()
			if kind != "CERTIFICATE" {
				problems = append(problems, fmt.Sprintf("block %d is %s, not a CERTIFICATE", blocks, kind))
			}
		case open && end != nil:
			open = false
			b := body.String()
			switch {
			case end[1] != kind:
				problems = append(problems, fmt.Sprintf("block %d begins as %s but ends otherwise", blocks, kind))
			case kind != "CERTIFICATE":
			case len(b)%4 != 0 || !base64Body.MatchString(b):
				problems = append(problems, fmt.Sprintf("block %d is not base64", blocks))
			default:
				bodies = append(bodies, b)
			}
		case open:
			body.WriteString(strings.NewReplacer(" ", "", "\t", "").Replace(line))
		}
	}
	if open {
		problems = append(problems, fmt.Sprintf("block %d has no END line", blocks))
	}
	if blocks == 0 {
		problems = append(problems, "holds no PEM block")
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return bodies, nil
}
