package main

import (
	"fmt"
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
// The values are the brand tokens; autark8s.org's brand/tokens.css is their source.
type role struct {
	name        string
	fill, line  bool
	light, dark string
}

var roles = [...]role{
	roleNone:          {"none", false, false, "none", ""},
	roleCanvas:        {"canvas", true, false, "#faf9f6", "#090b0e"},
	roleSurface:       {"surface", true, false, "#ffffff", "#11141a"},
	roleElevated:      {"elevated", true, false, "#f4f2ec", "#161b24"},
	roleText:          {"text", true, false, "#18181b", "#f4f4f5"},
	roleText2:         {"text-2", true, false, "#52525b", "#a1a1aa"},
	roleText3:         {"text-3", true, false, "#6b6b74", "#82828c"},
	roleAccentSurface: {"accent-surface", true, false, "rgba(194, 65, 12, 0.1)", "rgba(224, 122, 56, 0.14)"},
	roleTile:          {"tile", true, false, "none", "#f4f4f5"},
	roleBorderSubtle:  {"border-subtle", false, true, "#e4e2da", "#22262e"},
	roleBorderStrong:  {"border-strong", false, true, "#cfcbc0", "#303642"},
	roleBorderControl: {"border-control", false, true, "#857f72", "#636a78"},
	roleAccent:        {"accent", false, true, "#c2410c", "#e07a38"},
	roleClusterA:      {"c-a", true, true, "#0e7490", "#38bdf8"},
	roleClusterB:      {"c-b", true, true, "#7c3aed", "#8b5cf6"},
	roleClusterC:      {"c-c", true, true, "#a21caf", "#f472b6"},
}

// name is the role's name in the output: the light value's attribute class and the dark rule's selector.
func (c colour) name() string { return roles[c].name }

// lightOf is the colour's light value.
func lightOf(c colour) string { return roles[c].light }

// clusterVars are the roles a cluster takes by its position in id order, cycling.
var clusterVars = []colour{roleClusterA, roleClusterB, roleClusterC}

// paint is the fill and stroke roles of a shape, roleNone for neither, and the fill's opacity.
type paint struct {
	fill, stroke colour
	opacity      string
}

// attrs renders a paint as presentation attributes in the light palette, with a class per role for the dark rules.
func (p paint) attrs() string {
	var b, classes strings.Builder
	if p.fill != noColour {
		fmt.Fprintf(&b, ` fill="%s"`, lightOf(p.fill))
		if p.fill != roleNone {
			classes.WriteString(" f-" + p.fill.name())
		}
		if p.opacity != "" {
			fmt.Fprintf(&b, ` fill-opacity="%s"`, p.opacity)
		}
	}
	if p.stroke != noColour {
		fmt.Fprintf(&b, ` stroke="%s"`, lightOf(p.stroke))
		classes.WriteString(" s-" + p.stroke.name())
	}
	if classes.Len() > 0 {
		fmt.Fprintf(&b, ` class="%s"`, strings.TrimSpace(classes.String()))
	}
	return b.String()
}

// styleBlock is the <style> element: the dark palette only, as rules under prefers-color-scheme.
func styleBlock() string {
	var b strings.Builder
	b.WriteString("  <style>\n    @media (prefers-color-scheme: dark) {\n")
	for _, r := range roles {
		if r.fill {
			fmt.Fprintf(&b, "      .f-%s { fill: %s }\n", r.name, r.dark)
		}
		if r.line {
			fmt.Fprintf(&b, "      .s-%s { stroke: %s }\n", r.name, r.dark)
		}
	}
	b.WriteString("    }\n  </style>\n")
	return b.String()
}
