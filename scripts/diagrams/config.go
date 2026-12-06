package main

import (
	"fmt"
	"path/filepath"
)

// Config is diagrams.yaml: the text and the layers the topology does not hold.
type Config struct {
	Overview OverviewConfig       `yaml:"overview"`
	Layers   LayersConfig         `yaml:"layers"`
	Logos    map[string]LogoStyle `yaml:"logos"`
}

type OverviewConfig struct {
	Title       string            `yaml:"title"`
	Description string            `yaml:"description"`
	Repository  Heading           `yaml:"repository"`
	HostCaption string            `yaml:"host_caption"`
	Captions    map[string]string `yaml:"captions"`
	Legend      Legend            `yaml:"legend"`
	Footer      string            `yaml:"footer"`
}

type Heading struct {
	Title string `yaml:"title"`
	Text  string `yaml:"text"`
}

type Legend struct {
	Host    string `yaml:"host"`
	Node    string `yaml:"node"`
	Cluster string `yaml:"cluster"`
}

type LayersConfig struct {
	Title       string  `yaml:"title"`
	Description string  `yaml:"description"`
	AppliedBy   string  `yaml:"applied_by"`
	Layers      []Layer `yaml:"layers"`
}

type Layer struct {
	Title      string      `yaml:"title"`
	Tool       Component   `yaml:"tool"`
	Components []Component `yaml:"components"`
}

// Component is a box: a name, the logo file under design/assets/ it shows, and whether it marks a place for the reader's own.
type Component struct {
	Name string `yaml:"name"`
	Logo string `yaml:"logo"`
	Slot bool   `yaml:"slot"`
}

// LogoStyle is how one logo file is drawn: cropped to its symbol, and on a light tile in dark mode.
type LogoStyle struct {
	Crop    *Crop  `yaml:"crop"`
	Backing string `yaml:"backing"`
}

// Crop is the part of the file to show, and the size the file is drawn at to take it from.
type Crop struct {
	X           float64 `yaml:"x"`
	Y           float64 `yaml:"y"`
	W           float64 `yaml:"w"`
	H           float64 `yaml:"h"`
	ImageWidth  float64 `yaml:"image_width"`
	ImageHeight float64 `yaml:"image_height"`
}

func loadConfig(path string) (Config, error) {
	var c Config
	if err := readYAML(path, &c); err != nil {
		return c, err
	}
	for file, s := range c.Logos {
		if s.Backing != "" && s.Backing != "light" {
			return c, fmt.Errorf("%s: logo %s: backing %q is not light", filepath.Base(path), file, s.Backing)
		}
	}
	return c, nil
}
