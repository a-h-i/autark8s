// Command diagrams writes the README's two architecture diagrams.
//
// Usage: go run . [--root DIR] [--out DIR]
//
// --root is the repository root (default "../.."); --out the folder the SVGs go to (default design/assets under it).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	root := flag.String("root", "../..", "repository root")
	out := flag.String("out", "", "folder to write the SVGs to (default design/assets under the root)")
	flag.Parse()
	if *out == "" {
		*out = filepath.Join(*root, "design", "assets")
	}
	if err := runDiagrams(*root, *out); err != nil {
		fmt.Fprintln(os.Stderr, "diagrams:", err)
		os.Exit(1)
	}
}

func runDiagrams(root, out string) error {
	cfg, err := loadConfig(filepath.Join(root, "scripts", "diagrams", "diagrams.yaml"))
	if err != nil {
		return err
	}
	topo, err := loadTopology(filepath.Join(root, "examples", "reference", "topology"))
	if err != nil {
		return err
	}
	overview, err := renderOverview(cfg.Overview, topo)
	if err != nil {
		return err
	}
	cat, err := loadCatalogue(filepath.Join(root, "web-docs", "components.yaml"))
	if err != nil {
		return err
	}
	assets := filepath.Join(root, "design", "assets")
	if missing := missingLogos(cat, assets); len(missing) > 0 {
		return fmt.Errorf("web-docs/components.yaml: logo file missing under design/assets/: %s", strings.Join(missing, ", "))
	}
	deployed, err := deployedIDs(filepath.Join(root, "examples", "reference", "kubernetes"))
	if err != nil {
		return err
	}
	view, err := layersView(cat, cfg.Layers, deployed)
	if err != nil {
		return err
	}
	layers, err := renderLayers(view, logoSource{assets: assets, styles: cat.Logos})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for name, data := range map[string][]byte{"architecture-overview.svg": overview, "architecture-layers.svg": layers} {
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
