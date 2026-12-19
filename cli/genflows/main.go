// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command genflows runs the landing-page scenarios in web-docs/flows/ against an offline copy of
// examples/reference/ and writes deterministic JSON to web-docs/flows.json.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	root := flag.String("root", "..", "repository root containing web-docs/flows and examples/reference")
	outPath := flag.String("out", "", "output file path (defaults to stdout)")
	flag.Parse()

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "genflows:", err)
		os.Exit(1)
	}
	doc, err := Generate(absRoot)
	if err != nil {
		fmt.Fprintln(os.Stderr, "genflows:", err)
		os.Exit(1)
	}
	raw, err := encodeJSON(doc)
	if err != nil {
		fmt.Fprintln(os.Stderr, "genflows:", err)
		os.Exit(1)
	}
	if *outPath == "" {
		_, err = os.Stdout.Write(raw)
	} else {
		if err = os.MkdirAll(filepath.Dir(*outPath), 0o755); err == nil {
			err = os.WriteFile(*outPath, raw, 0o644)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "genflows:", err)
		os.Exit(1)
	}
}

// encodeJSON serializes doc with HTML escaping disabled, two-space indentation, and a trailing LF.
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil && err != io.EOF {
		return nil, err
	}
	return buf.Bytes(), nil
}
