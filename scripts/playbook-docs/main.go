// Command playbook-docs writes one reference page per host playbook, with a Mermaid flowchart per role.
//
// Usage: go run . [--root DIR] [--out DIR]
//
// --root is the repository root (default "../.."); --out the folder the pages go to
// (default docs/reference/playbooks under it). The folder holds only these pages: any other Markdown file in it is removed.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const collection = "ansible/ansible_collections/autark8s/host"

func main() {
	root := flag.String("root", "../..", "repository root")
	out := flag.String("out", "", "folder to write the pages to (default docs/reference/playbooks under the root)")
	flag.Parse()
	if *out == "" {
		*out = filepath.Join(*root, "docs", "reference", "playbooks")
	}
	if err := writePages(filepath.Join(*root, collection), *out); err != nil {
		fmt.Fprintln(os.Stderr, "playbook-docs:", err)
		os.Exit(1)
	}
}

// writePages writes <out>/<playbook>.md for each playbook of the collection at dir, and removes any other page in out.
func writePages(dir, out string) error {
	playbooks, err := filepath.Glob(filepath.Join(dir, "playbooks", "*.yml"))
	if err != nil {
		return err
	}
	sort.Strings(playbooks)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, path := range playbooks {
		page, err := playbookPage(dir, path)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		name := strings.TrimSuffix(filepath.Base(path), ".yml") + ".md"
		keep[name] = true
		if err := os.WriteFile(filepath.Join(out, name), []byte(page), 0o644); err != nil {
			return err
		}
	}
	stale, err := filepath.Glob(filepath.Join(out, "*.md"))
	if err != nil {
		return err
	}
	for _, path := range stale {
		if !keep[filepath.Base(path)] {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	return nil
}
