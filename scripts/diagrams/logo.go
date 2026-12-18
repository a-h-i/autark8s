package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const iconSize = 18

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

// logoSource draws logos from data URIs of the files read up front, so the SVG needs no other file.
type logoSource struct {
	uris   map[string]string
	styles map[string]LogoStyle
}

// loadLogos reads each logo file under assets, and reports every missing one together.
func loadLogos(assets string, files []string, styles map[string]LogoStyle) (logoSource, error) {
	src := logoSource{uris: map[string]string{}, styles: styles}
	var missing []string
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(assets, file))
		if err != nil {
			missing = append(missing, file)
			continue
		}
		mime := "image/svg+xml"
		if strings.HasSuffix(file, ".png") {
			mime = "image/png"
		}
		src.uris[file] = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	if len(missing) > 0 {
		return logoSource{}, fmt.Errorf("logo file missing under %s: %s", assets, strings.Join(missing, ", "))
	}
	return src, nil
}

// draw returns the SVG elements for the logo file with its top-left corner at (x, y).
func (s logoSource) draw(pal palette, file string, x, y float64) string {
	uri := s.uris[file]
	style := s.styles[file]
	var b strings.Builder
	if style.Backing == "light" {
		fmt.Fprintf(&b, `  <rect x="%s" y="%s" width="%d" height="%d" rx="4"%s/>`+"\n",
			num(x-2), num(y-2), iconSize+4, iconSize+4, paint{fill: roleTile}.attrs(pal))
	}
	if c := style.Crop; c != nil {
		fmt.Fprintf(&b, `  <svg x="%s" y="%s" width="%d" height="%d" viewBox="%s %s %s %s"><image width="%s" height="%s" href="%s"/></svg>`,
			num(x), num(y), iconSize, iconSize, num(c.X), num(c.Y), num(c.W), num(c.H), num(c.ImageWidth), num(c.ImageHeight), uri)
	} else {
		fmt.Fprintf(&b, `  <image x="%s" y="%s" width="%d" height="%d" href="%s"/>`, num(x), num(y), iconSize, iconSize, uri)
	}
	return b.String()
}
