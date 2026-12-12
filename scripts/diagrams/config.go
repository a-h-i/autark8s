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

// Layer is one row of the layers diagram: its boxes, the tool that applies it, and the plumbing listed under them.
type Layer struct {
	Title      string
	Tool       Component
	Components []Component
	Plumbing   []string
}

// LayersView is what the layers diagram draws.
type LayersView struct {
	Title, Description, AppliedBy, PlumbingPrefix string
	Layers                                        []Layer
}

// Component is a box: a label, the logo file under design/assets/ it shows, and whether it marks a place for the reader's own.
type Component struct {
	Label string
	Logo  string
	Slot  bool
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
	err := readYAML(path, &c)
	return c, err
}
