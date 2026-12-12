package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const iconSize = 18

// logoSource draws logos from the files under assets, embedded so the SVG needs no other file.
type logoSource struct {
	assets string
	styles map[string]LogoStyle
}

// draw returns the SVG elements for the logo file with its top-left corner at (x, y).
func (s logoSource) draw(file string, x, y float64) (string, error) {
	data, err := os.ReadFile(filepath.Join(s.assets, file))
	if err != nil {
		return "", fmt.Errorf("logo %s: %w", file, err)
	}
	mime := "image/svg+xml"
	if strings.HasSuffix(file, ".png") {
		mime = "image/png"
	}
	uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	style := s.styles[file]
	var b strings.Builder
	if style.Backing == "light" {
		fmt.Fprintf(&b, `  <rect x="%s" y="%s" width="%d" height="%d" rx="4"%s/>`+"\n",
			num(x-2), num(y-2), iconSize+4, iconSize+4, paint{fill: roleTile}.attrs())
	}
	if c := style.Crop; c != nil {
		fmt.Fprintf(&b, `  <svg x="%s" y="%s" width="%d" height="%d" viewBox="%s %s %s %s"><image width="%s" height="%s" href="%s"/></svg>`,
			num(x), num(y), iconSize, iconSize, num(c.X), num(c.Y), num(c.W), num(c.H), num(c.ImageWidth), num(c.ImageHeight), uri)
	} else {
		fmt.Fprintf(&b, `  <image x="%s" y="%s" width="%d" height="%d" href="%s"/>`, num(x), num(y), iconSize, iconSize, uri)
	}
	return b.String(), nil
}
