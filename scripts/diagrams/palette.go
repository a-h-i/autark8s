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
	name       string
	fill, line bool
	// token is the brand token that gives the values; ownLight, when set, is the generator's own light value instead.
	token, ownLight string
}

var roles = [...]role{
	roleNone:          {"none", false, false, "", "none"}, // no brand token: it paints nothing
	roleCanvas:        {"canvas", true, false, "bg-canvas", ""},
	roleSurface:       {"surface", true, false, "bg-surface", ""},
	roleElevated:      {"elevated", true, false, "bg-elevated", ""},
	roleText:          {"text", true, false, "text-primary", ""},
	roleText2:         {"text-2", true, false, "text-secondary", ""},
	roleText3:         {"text-3", true, false, "text-muted", ""},
	roleAccentSurface: {"accent-surface", true, false, "accent-surface", ""},
	roleTile:          {"tile", true, false, "text-primary", "none"}, // a logo's tile shows in dark mode only
	roleBorderSubtle:  {"border-subtle", false, true, "border-subtle", ""},
	roleBorderStrong:  {"border-strong", false, true, "border-strong", ""},
	roleBorderControl: {"border-control", false, true, "border-control", ""},
	roleAccent:        {"accent", false, true, "accent-primary", ""},
	roleClusterA:      {"c-a", true, true, "cluster-a", ""},
	roleClusterB:      {"c-b", true, true, "cluster-b", ""},
	roleClusterC:      {"c-c", true, true, "cluster-c", ""},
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
		return p, fmt.Errorf("%s: the brand package is not installed; run `mise run diagrams-deps`", path)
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

// clusterVars are the roles a cluster takes by its position in id order, cycling.
var clusterVars = []colour{roleClusterA, roleClusterB, roleClusterC}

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
		if r.fill {
			fmt.Fprintf(&b, "      .f-%s { fill: %s }\n", r.name, pal[i].dark)
		}
		if r.line {
			fmt.Fprintf(&b, "      .s-%s { stroke: %s }\n", r.name, pal[i].dark)
		}
	}
	b.WriteString("    }\n  </style>\n")
	return b.String()
}
