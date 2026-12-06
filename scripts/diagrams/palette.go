package main

import "fmt"

// palette holds the brand tokens the diagrams use; autark8s.org's brand/tokens.css is their source.
type palette struct {
	canvas, surface, elevated                 string
	borderSubtle, borderStrong, borderControl string
	text, text2, text3                        string
	accent, accentSurface                     string
	clusterA, clusterB, clusterC              string
	tile                                      string
}

var lightPalette = palette{
	canvas: "#faf9f6", surface: "#ffffff", elevated: "#f4f2ec",
	borderSubtle: "#e4e2da", borderStrong: "#cfcbc0", borderControl: "#857f72",
	text: "#18181b", text2: "#52525b", text3: "#6b6b74",
	accent: "#c2410c", accentSurface: "rgba(194, 65, 12, 0.1)",
	clusterA: "#0e7490", clusterB: "#7c3aed", clusterC: "#a21caf",
	tile: "none",
}

var darkPalette = palette{
	canvas: "#090b0e", surface: "#11141a", elevated: "#161b24",
	borderSubtle: "#22262e", borderStrong: "#303642", borderControl: "#636a78",
	text: "#f4f4f5", text2: "#a1a1aa", text3: "#82828c",
	accent: "#e07a38", accentSurface: "rgba(224, 122, 56, 0.14)",
	clusterA: "#38bdf8", clusterB: "#8b5cf6", clusterC: "#f472b6",
	tile: "#f4f4f5",
}

// clusterVars are the custom properties a cluster takes by its position in id order, cycling.
var clusterVars = []string{"--c-a", "--c-b", "--c-c"}

func (p palette) vars(indent string) string {
	return fmt.Sprintf("--canvas: %s; --surface: %s; --elevated: %s; --border-subtle: %s; --border-strong: %s; --border-control: %s;\n"+
		"%s--text: %s; --text-2: %s; --text-3: %s; --accent: %s; --accent-surface: %s;\n"+
		"%s--c-a: %s; --c-b: %s; --c-c: %s; --tile: %s;",
		p.canvas, p.surface, p.elevated, p.borderSubtle, p.borderStrong, p.borderControl,
		indent, p.text, p.text2, p.text3, p.accent, p.accentSurface,
		indent, p.clusterA, p.clusterB, p.clusterC, p.tile)
}

// styleBlock is the <style> element: the light palette, and the dark one under prefers-color-scheme.
func styleBlock() string {
	return "  <style>\n" +
		"    svg { " + lightPalette.vars("      ") + " }\n" +
		"    @media (prefers-color-scheme: dark) {\n" +
		"      svg { " + darkPalette.vars("        ") + " }\n" +
		"    }\n" +
		"  </style>\n"
}
