package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Catalogue is web-docs/components.yaml: what the reference clusters run and where the diagram places it.
type Catalogue struct {
	Layers     []CatLayer            `yaml:"layers"`
	Fixed      map[string][]Part     `yaml:"fixed"`
	Logos      map[string]LogoStyle  `yaml:"logos"`
	Components ordered[CatComponent] `yaml:"components"`
}

type CatLayer struct {
	ID    string `yaml:"id"`
	Title string `yaml:"title"`
	Tool  Part   `yaml:"tool"`
}

// Part is a named box with an optional logo file under design/assets/.
type Part struct {
	Label string `yaml:"label"`
	Name  string `yaml:"name"`
	Logo  string `yaml:"logo"`
}

// CatComponent is one id: shown in a layer, listed as supporting work, or hidden.
type CatComponent struct {
	Label    string `yaml:"label"`
	Layer    string `yaml:"layer"`
	Logo     string `yaml:"logo"`
	Plumbing bool   `yaml:"plumbing"`
	Hidden   bool   `yaml:"hidden"`
}

func loadCatalogue(path string) (Catalogue, error) {
	var c Catalogue
	data, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := decodeStrict(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if err := strictComponents(&doc); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for file, s := range c.Logos {
		if s.Backing != "" && s.Backing != "light" {
			return c, fmt.Errorf("%s: logo %s: backing %q is not light", filepath.Base(path), file, s.Backing)
		}
	}
	return c, nil
}

func decodeStrict(data []byte, into any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	return dec.Decode(into)
}

// strictComponents decodes each entry of the document's components mapping with unknown keys rejected, which the ordered mapping does not do itself.
func strictComponents(doc *yaml.Node) error {
	if len(doc.Content) == 0 {
		return nil
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "components" {
			continue
		}
		list := top.Content[i+1]
		for j := 0; j+1 < len(list.Content); j += 2 {
			data, err := yaml.Marshal(list.Content[j+1])
			if err != nil {
				return err
			}
			var cc CatComponent
			if err := decodeStrict(data, &cc); err != nil {
				return fmt.Errorf("component %s: %w", list.Content[j].Value, err)
			}
		}
	}
	return nil
}

var platformPath = regexp.MustCompile(`(?:^|/)autark8s/(?:controllers|configs|apps)/([^/]+)`)

// checkID rejects an id that is empty, a dot segment, or holds a character no component name has.
func checkID(id, entry string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, ":?") {
		return "", fmt.Errorf("cannot derive a component id from %s", entry)
	}
	return id, nil
}

// idOf is the component id of a kustomization entry, or "" for a file.
func idOf(entry string) (string, error) {
	if strings.HasSuffix(entry, ".yaml") || strings.HasSuffix(entry, ".yml") {
		return "", nil
	}
	if m := platformPath.FindStringSubmatch(entry); m != nil {
		return checkID(m[1], entry)
	}
	return checkID(strings.SplitN(strings.TrimPrefix(entry, "./"), "/", 2)[0], entry)
}

type kustomizationFile struct {
	Resources  []string `yaml:"resources"`
	Components []string `yaml:"components"`
}

// clusterIDs is the set of component ids a cluster directory deploys, sorted.
func clusterIDs(dir, name string) ([]string, error) {
	set := map[string]bool{}
	for _, kind := range []string{"controllers", "configs", "apps"} {
		var k kustomizationFile
		if err := readYAML(filepath.Join(dir, kind, "kustomization.yaml"), &k); err != nil {
			return nil, err
		}
		for _, e := range append(k.Resources, k.Components...) {
			id, err := idOf(e)
			if err != nil {
				return nil, fmt.Errorf("%s/%s/kustomization.yaml: %w", dir, kind, err)
			}
			if id != "" {
				set[id] = true
			}
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, name+".autark8s.yaml"))
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var doc struct {
			Kind string `yaml:"kind"`
			Spec struct {
				Components []string `yaml:"components"`
			} `yaml:"spec"`
		}
		if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%s.autark8s.yaml: %w", name, err)
		}
		if doc.Kind != "Kustomization" {
			continue
		}
		for _, c := range doc.Spec.Components {
			id, err := checkID(c[strings.LastIndex(c, "/")+1:], c)
			if err != nil {
				return nil, fmt.Errorf("%s.autark8s.yaml: %w", name, err)
			}
			set[id] = true
		}
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

// deployedIDs is each cluster's ids, by cluster name, for the clusters under kubernetes/.
func deployedIDs(kubernetes string) (map[string][]string, error) {
	files, err := filepath.Glob(filepath.Join(kubernetes, "*", "*.autark8s.yaml"))
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, f := range files {
		dir := filepath.Dir(f)
		name := filepath.Base(dir)
		if out[name], err = clusterIDs(dir, name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// layersView places the deployed components: shown ones by layer, in catalogue order and once per label, and the supporting work under the services.
func layersView(cat Catalogue, cfg LayersConfig, deployed map[string][]string) (LayersView, error) {
	known := map[string]CatComponent{}
	for _, e := range cat.Components {
		known[e.Key] = e.Val
	}
	used := map[string]bool{}
	for cluster, ids := range deployed {
		for _, id := range ids {
			if _, ok := known[id]; !ok {
				return LayersView{}, fmt.Errorf("component %s (cluster %s) has no entry in web-docs/components.yaml", id, cluster)
			}
			used[id] = true
		}
	}
	shown := map[string][]Component{}
	also := []string{}
	seen := map[string]bool{}
	for _, e := range cat.Components {
		c := e.Val
		if !used[e.Key] || c.Hidden || seen[c.Layer+"/"+c.Label] {
			continue
		}
		seen[c.Layer+"/"+c.Label] = true
		if c.Plumbing {
			also = append(also, c.Label)
		} else {
			shown[c.Layer] = append(shown[c.Layer], Component{Name: c.Label, Logo: c.Logo})
		}
	}
	if cfg.AppsSlot != "" {
		shown["apps"] = append([]Component{{Name: cfg.AppsSlot, Slot: true}}, shown["apps"]...)
	}
	view := LayersView{Title: cfg.Title, Description: cfg.Description, AppliedBy: cfg.AppliedBy, AlsoPrefix: cfg.AlsoPrefix}
	for _, l := range cat.Layers {
		layer := Layer{Title: l.Title, Tool: Component{Name: l.Tool.Name, Logo: l.Tool.Logo}}
		switch l.ID {
		case "apps", "services":
			layer.Components = shown[l.ID]
		default:
			for _, p := range cat.Fixed[l.ID] {
				layer.Components = append(layer.Components, Component{Name: p.Label, Logo: p.Logo})
			}
		}
		if l.ID == "services" {
			layer.Also = also
		}
		view.Layers = append(view.Layers, layer)
	}
	return view, nil
}

// missingLogos names the logo files the catalogue uses that are not under assets.
func missingLogos(cat Catalogue, assets string) []string {
	files := map[string]bool{}
	add := func(f string) {
		if f != "" {
			files[f] = true
		}
	}
	for _, l := range cat.Layers {
		add(l.Tool.Logo)
	}
	for _, ps := range cat.Fixed {
		for _, p := range ps {
			add(p.Logo)
		}
	}
	for _, e := range cat.Components {
		add(e.Val.Logo)
	}
	var missing []string
	for f := range files {
		if _, err := os.Stat(filepath.Join(assets, f)); err != nil {
			missing = append(missing, f)
		}
	}
	sort.Strings(missing)
	return missing
}
