package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// colour is a role of the palette; its zero value is no colour.
type colour int

const (
	noColour colour = iota
	roleNone colour = iota
	roleCanvas
	roleSurface
	roleElevated
	roleText
	roleText2
	roleText3
	roleAccentSurface
	roleTile
	roleBorderSubtle
	roleBorderStrong
	roleBorderControl
	roleAccent
	roleClusterA
	roleClusterB
	roleClusterC
)

// role is a colour of the diagrams: its light value is a presentation attribute, its dark value a rule under prefers-color-scheme.
type role struct {
	name string
	// token is the brand token that gives the values, empty for a role with no dark value; ownLight, when set, is the generator's own light value instead.
	token, ownLight string
}

var roles = [...]role{
	roleNone:          {name: "none", ownLight: "none"}, // no brand token: it paints nothing
	roleCanvas:        {name: "canvas", token: "bg-canvas"},
	roleSurface:       {name: "surface", token: "bg-surface"},
	roleElevated:      {name: "elevated", token: "bg-elevated"},
	roleText:          {name: "text", token: "text-primary"},
	roleText2:         {name: "text-2", token: "text-secondary"},
	roleText3:         {name: "text-3", token: "text-muted"},
	roleAccentSurface: {name: "accent-surface", token: "accent-surface"},
	roleTile:          {name: "tile", token: "text-primary", ownLight: "none"}, // a logo's tile shows in dark mode only
	roleBorderSubtle:  {name: "border-subtle", token: "border-subtle"},
	roleBorderStrong:  {name: "border-strong", token: "border-strong"},
	roleBorderControl: {name: "border-control", token: "border-control"},
	roleAccent:        {name: "accent", token: "accent-primary"},
	roleClusterA:      {name: "c-a", token: "cluster-a"},
	roleClusterB:      {name: "c-b", token: "cluster-b"},
	roleClusterC:      {name: "c-c", token: "cluster-c"},
}

// name is the role's name in the output: the light value's attribute class and the dark rule's selector.
func (c colour) name() string { return roles[c].name }

// scheme is a role's value in each colour scheme.
type scheme struct{ light, dark string }

// palette is every role's values.
type palette [len(roles)]scheme

// loadPalette takes each role's values from the brand's tokens.json.
func loadPalette(path string) (palette, error) {
	var p palette
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, fmt.Errorf("%s: the brand package is not installed; run `mise run setup`", path)
	}
	if err != nil {
		return p, err
	}
	var tokens struct{ Light, Dark map[string]string }
	if err := json.Unmarshal(data, &tokens); err != nil {
		return p, fmt.Errorf("%s: %w", path, err)
	}
	for i, r := range roles {
		if r.token != "" {
			p[i] = scheme{tokens.Light[r.token], tokens.Dark[r.token]}
			if p[i].light == "" || p[i].dark == "" {
				return p, fmt.Errorf("%s: no token %s in both light and dark", path, r.token)
			}
		}
		if r.ownLight != "" {
			p[i].light = r.ownLight
		}
	}
	return p, nil
}

// clusterRoles are the roles a cluster takes by its position in id order, cycling.
var clusterRoles = []colour{roleClusterA, roleClusterB, roleClusterC}

// paint is the fill and stroke roles of a shape, roleNone for neither, and the fill's opacity.
type paint struct {
	fill, stroke colour
	opacity      string
}

// attrs renders a paint as presentation attributes in the light palette, with a class per role for the dark rules.
func (p paint) attrs(pal palette) string {
	var b, classes strings.Builder
	if p.fill != noColour {
		fmt.Fprintf(&b, ` fill="%s"`, pal[p.fill].light)
		if p.fill != roleNone {
			classes.WriteString(" f-" + p.fill.name())
		}
		if p.opacity != "" {
			fmt.Fprintf(&b, ` fill-opacity="%s"`, p.opacity)
		}
	}
	if p.stroke != noColour {
		fmt.Fprintf(&b, ` stroke="%s"`, pal[p.stroke].light)
		classes.WriteString(" s-" + p.stroke.name())
	}
	if classes.Len() > 0 {
		fmt.Fprintf(&b, ` class="%s"`, strings.TrimSpace(classes.String()))
	}
	return b.String()
}

// styleBlock is the <style> element: the dark palette only, as rules under prefers-color-scheme.
func styleBlock(pal palette) string {
	var b strings.Builder
	b.WriteString("  <style>\n    @media (prefers-color-scheme: dark) {\n")
	for i, r := range roles {
		if r.token != "" {
			fmt.Fprintf(&b, "      .f-%s { fill: %s }\n      .s-%s { stroke: %s }\n", r.name, pal[i].dark, r.name, pal[i].dark)
		}
	}
	b.WriteString("    }\n  </style>\n")
	return b.String()
}
