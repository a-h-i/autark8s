package main

import (
	"fmt"
	"strings"
)

// colour names a role of the palette.
type colour string

const (
	roleNone          colour = "none"
	roleCanvas        colour = "canvas"
	roleSurface       colour = "surface"
	roleElevated      colour = "elevated"
	roleText          colour = "text"
	roleText2         colour = "text-2"
	roleText3         colour = "text-3"
	roleAccentSurface colour = "accent-surface"
	roleTile          colour = "tile"
	roleBorderSubtle  colour = "border-subtle"
	roleBorderStrong  colour = "border-strong"
	roleBorderControl colour = "border-control"
	roleAccent        colour = "accent"
	roleClusterA      colour = "c-a"
	roleClusterB      colour = "c-b"
	roleClusterC      colour = "c-c"
)

// role is a colour of the diagrams: its light value is a presentation attribute, its dark value a rule under prefers-color-scheme.
// The values are the brand tokens; autark8s.org's brand/tokens.css is their source.
type role struct {
	name        colour
	fill, line  bool
	light, dark string
}

var roles = []role{
	{roleNone, false, false, "none", ""},
	{roleCanvas, true, false, "#faf9f6", "#090b0e"},
	{roleSurface, true, false, "#ffffff", "#11141a"},
	{roleElevated, true, false, "#f4f2ec", "#161b24"},
	{roleText, true, false, "#18181b", "#f4f4f5"},
	{roleText2, true, false, "#52525b", "#a1a1aa"},
	{roleText3, true, false, "#6b6b74", "#82828c"},
	{roleAccentSurface, true, false, "rgba(194, 65, 12, 0.1)", "rgba(224, 122, 56, 0.14)"},
	{roleTile, true, false, "none", "#f4f4f5"},
	{roleBorderSubtle, false, true, "#e4e2da", "#22262e"},
	{roleBorderStrong, false, true, "#cfcbc0", "#303642"},
	{roleBorderControl, false, true, "#857f72", "#636a78"},
	{roleAccent, false, true, "#c2410c", "#e07a38"},
	{roleClusterA, true, true, "#0e7490", "#38bdf8"},
	{roleClusterB, true, true, "#7c3aed", "#8b5cf6"},
	{roleClusterC, true, true, "#a21caf", "#f472b6"},
}

// clusterVars are the roles a cluster takes by its position in id order, cycling.
var clusterVars = []colour{roleClusterA, roleClusterB, roleClusterC}

func lightOf(c colour) string {
	for _, r := range roles {
		if r.name == c {
			return r.light
		}
	}
	return ""
}

// paint is the fill and stroke roles of a shape, roleNone for neither, and the fill's opacity.
type paint struct {
	fill, stroke colour
	opacity      string
}

// attrs renders a paint as presentation attributes in the light palette, with a class per role for the dark rules.
func (p paint) attrs() string {
	var b, classes strings.Builder
	if p.fill != "" {
		fmt.Fprintf(&b, ` fill="%s"`, lightOf(p.fill))
		if p.fill != roleNone {
			classes.WriteString(" f-" + string(p.fill))
		}
		if p.opacity != "" {
			fmt.Fprintf(&b, ` fill-opacity="%s"`, p.opacity)
		}
	}
	if p.stroke != "" {
		fmt.Fprintf(&b, ` stroke="%s"`, lightOf(p.stroke))
		classes.WriteString(" s-" + string(p.stroke))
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
