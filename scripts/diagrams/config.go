package main

// Config is diagrams.yaml: the text the topology and the component catalogue do not hold.
type Config struct {
	Overview OverviewConfig `yaml:"overview"`
	Layers   LayersConfig   `yaml:"layers"`
}

type OverviewConfig struct {
	Title       string            `yaml:"title"`
	Description string            `yaml:"description"`
	Repository  Heading           `yaml:"repository"`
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
	Title          string `yaml:"title"`
	Description    string `yaml:"description"`
	AppliedBy      string `yaml:"applied_by"`
	PlumbingPrefix string `yaml:"plumbing_prefix"`
	Slot           Slot   `yaml:"slot"`
}

// Slot is a box that marks the place of the reader's own components, in the layer with this id.
type Slot struct {
	Layer string `yaml:"layer"`
	Label string `yaml:"label"`
}

func loadConfig(path string) (Config, error) {
	var c Config
	err := readYAML(path, &c)
	return c, err
}
