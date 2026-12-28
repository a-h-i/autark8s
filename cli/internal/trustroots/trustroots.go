// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package trustroots reads PEM CA root files, refusing a file by the trust-roots check's rules and as X.509.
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

	"gopkg.in/yaml.v3"
)

const settingsFile = "autark8s.yaml"

var (
	wholeBegin = regexp.MustCompile(`^-----BEGIN ([^-]+)-----$`)
	wholeEnd   = regexp.MustCompile(`^-----END ([^-]+)-----$`)
	base64Body = regexp.MustCompile(`^[A-Za-z0-9+/]+(=|==)?$`)
)

// Read gives the certificates of every file trust.roots lists in the project at root, in order, as PEM; nil when omitted.
func Read(root string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(root, settingsFile))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Trust struct {
			Roots any `yaml:"roots"`
		} `yaml:"trust"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(root, settingsFile), err)
	}
	return Bundle(root, "trust.roots", doc.Trust.Roots)
}

// Bundle reads and X.509-validates the PEM files in list for field, relative to root; nil when list is nil.
func Bundle(root, field string, list any) ([]byte, error) {
	return bundle(root, field, list, true)
}

// Inventory preserves certificate body lines and checks PEM syntax only.
func Inventory(root string, roots any) (string, error) {
	raw, err := bundle(root, "trust.roots", roots, false)
	return string(raw), err
}

func bundle(root, field string, roots any, verifyX509 bool) ([]byte, error) {
	if roots == nil {
		return nil, nil
	}
	paths, err := listed(field, roots)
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
		bodies, fileProblems := readFile(root, resolvedRoot, field, p)
		problems = append(problems, fileProblems...)
		for i, body := range bodies {
			if !verifyX509 {
				out = append(out, "-----BEGIN CERTIFICATE-----\n"+body+"-----END CERTIFICATE-----\n"...)
				continue
			}
			c, err := base64.StdEncoding.DecodeString(body)
			if err == nil {
				_, err = x509.ParseCertificate(c)
			}
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: block %d is not an X.509 certificate", p, i+1))
				continue
			}
			out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c})...)
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	return out, nil
}

// listed are the paths field names, without repeats.
func listed(field string, roots any) ([]string, error) {
	list, isList := roots.([]any)
	allPaths := isList
	var paths []string
	for _, v := range list {
		p, isString := v.(string)
		if !isString || p == "" {
			allPaths = false
		}
		if !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	if !allPaths || len(paths) == 0 {
		return nil, fmt.Errorf("%s: %s must be a list of paths", settingsFile, field)
	}
	return paths, nil
}

// readFile gives the cleaned body of each certificate in the file at p, or the file's problems.
func readFile(root, resolvedRoot, field, p string) ([]string, []string) {
	if filepath.IsAbs(p) || slices.Contains(strings.Split(p, "/"), "..") {
		return nil, []string{p + " leaves the project: name it from the project's root, with no .. part"}
	}
	file := filepath.Join(root, p)
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return nil, []string{fmt.Sprintf("%s: %s names it, but there is no such file", p, field)}
	}
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		return nil, []string{p + ": " + err.Error()}
	}
	if !strings.HasPrefix(resolved, resolvedRoot+string(filepath.Separator)) {
		return nil, []string{fmt.Sprintf("%s: resolves to %s, outside the project", p, resolved)}
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, []string{p + ": " + err.Error()}
	}
	if !utf8.Valid(raw) {
		return nil, []string{p + " is not a text file"}
	}
	bodies, problems := certificateBodies(string(raw))
	for i := range problems {
		problems[i] = p + ": " + problems[i]
	}
	return bodies, problems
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
			b := strings.ReplaceAll(body.String(), "\n", "")
			switch {
			case end[1] != kind:
				problems = append(problems, fmt.Sprintf("block %d begins as %s but ends otherwise", blocks, kind))
			case kind == "CERTIFICATE" && (len(b)%4 != 0 || !base64Body.MatchString(b)):
				problems = append(problems, fmt.Sprintf("block %d is not base64", blocks))
			case kind == "CERTIFICATE":
				bodies = append(bodies, body.String())
			}
		case open:
			if cleaned := strings.NewReplacer(" ", "", "\t", "").Replace(line); cleaned != "" {
				body.WriteString(cleaned + "\n")
			}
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
