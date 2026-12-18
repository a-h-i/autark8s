package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	layersTop, layersGap       = 42.0, 10.0
	labelWidth, toolWidth      = 106.0, 108.0
	chipHeight, chipGap        = 34.0, 8.0
	chipsPerRow                = 5
	plumbingSize, plumbingLine = 11.5, 15.0
	plumbingGap                = 10.0
	layerPadTop                = 14.0
	layerPadBottom             = 14.0
	toolInset                  = 14.0
	logoPad, logoGap           = 9.0, 6.0
	boxLabelPad                = 8.0
	minLabelSize               = 8.0
	titleInset                 = 16.0
	toolGap                    = 24.0
)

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

var (
	plumbingText   = textOpts{size: plumbingSize, fill: roleText2}
	layerTitleText = textOpts{size: 15.5, weight: 600, fill: roleText}
	appliedByText  = textOpts{size: 13, anchor: "middle", fill: roleText3}
)

// titleLines splits a layer's title in two at its first space when it is too long for the label column, and fails when a line is still too wide.
func titleLines(title string) ([]string, error) {
	lines := []string{title}
	if utf8.RuneCountInString(title) > 10 {
		if a, b, ok := strings.Cut(title, " "); ok {
			lines = []string{a, b}
		}
	}
	for _, line := range lines {
		if err := checkFit("layers[].title", line, layerTitleText, labelWidth-titleInset-boxLabelPad); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// wrapPlumbing lays "prefix a, b, c" out in lines no wider than width.
func wrapPlumbing(prefix string, items []string, width float64) ([]string, error) {
	var lines []string
	line := prefix
	for i, item := range items {
		piece := item
		if i < len(items)-1 {
			piece += ","
		}
		if plumbingText.width(piece) > width {
			return nil, fmt.Errorf("%q is too wide to fit a line", item)
		}
		switch {
		case line == "":
			line = piece
		case plumbingText.width(line+" "+piece) > width:
			lines = append(lines, line)
			line = piece
		default:
			line += " " + piece
		}
	}
	return append(lines, line), nil
}

// layerLayout is where the parts of one layer sit: its height, its chip rows and the lines of its plumbing line.
type layerLayout struct {
	height        float64
	rows          int
	plumbingTop   float64
	plumbingLines []string
}

// layoutLayer measures a layer for chips of the given width spanning chipsWidth.
func layoutLayer(l Layer, plumbingPrefix string, chipsWidth float64) (layerLayout, error) {
	rows := max(1, (len(l.Components)+chipsPerRow-1)/chipsPerRow)
	chipsBottom := layerPadTop + float64(rows)*(chipHeight+chipGap) - chipGap
	lay := layerLayout{rows: rows, height: chipsBottom + layerPadBottom, plumbingTop: chipsBottom + plumbingGap}
	if len(l.Plumbing) > 0 {
		lines, err := wrapPlumbing(plumbingPrefix, l.Plumbing, chipsWidth)
		if err != nil {
			return layerLayout{}, fmt.Errorf("layer %s: %w", l.Title, err)
		}
		lay.plumbingLines = lines
		lay.height += plumbingGap + float64(len(lines))*plumbingLine
	}
	return lay, nil
}

// renderLayers draws the layers top to bottom, each with its components and the tool that applies it.
func renderLayers(view LayersView, logos logoSource, pal palette) ([]byte, error) {
	if len(view.Layers) == 0 {
		return nil, fmt.Errorf("the catalogue has no layers")
	}
	chipWidth := (contentWidth - labelWidth - toolWidth - toolGap - float64(chipsPerRow-1)*chipGap) / chipsPerRow
	chipsLeft := margin + labelWidth
	chipsRight := chipsLeft + float64(chipsPerRow)*chipWidth + float64(chipsPerRow-1)*chipGap

	if err := checkFit("layers.applied_by", view.AppliedBy, appliedByText, 2*(toolInset+toolWidth/2)); err != nil {
		return nil, err
	}
	layouts := make([]layerLayout, len(view.Layers))
	titles := make([][]string, len(view.Layers))
	total := layersTop
	for i, l := range view.Layers {
		lay, err := layoutLayer(l, view.PlumbingPrefix, chipsRight-chipsLeft)
		if err != nil {
			return nil, err
		}
		if titles[i], err = titleLines(l.Title); err != nil {
			return nil, err
		}
		layouts[i] = lay
		total += lay.height + layersGap
	}
	total += margin - layersGap

	c := newCanvas(pal, total, view.Title, view.Description)
	c.text(margin+contentWidth-toolInset-toolWidth/2, 28, view.AppliedBy, appliedByText)

	y := layersTop
	for i, layer := range view.Layers {
		lay := layouts[i]
		c.rect(margin, y, contentWidth, lay.height, 8, 1, "", paint{fill: roleSurface, stroke: roleBorderSubtle})
		lines := titles[i]
		for n, line := range lines {
			ty := y + lay.height/2 + 5.5 + (float64(n)-float64(len(lines)-1)/2)*19
			c.text(margin+titleInset, ty, line, layerTitleText)
		}
		for k, comp := range layer.Components {
			px := chipsLeft + float64(k%chipsPerRow)*(chipWidth+chipGap)
			py := y + layerPadTop + float64(k/chipsPerRow)*(chipHeight+chipGap)
			st, dash := paint{fill: roleElevated, stroke: roleBorderStrong}, ""
			if comp.Slot {
				st, dash = paint{fill: roleNone, stroke: roleBorderControl}, "4 3"
			}
			c.rect(px, py, chipWidth, chipHeight, 6, 1, dash, st)
			if err := drawBoxLabel(c, logos, px, py, chipWidth, chipHeight, comp, 12.5, 0); err != nil {
				return nil, err
			}
		}
		for n, line := range lay.plumbingLines {
			c.text(chipsLeft, y+lay.plumbingTop+plumbingSize+float64(n)*plumbingLine-2, line, plumbingText)
		}
		tx, ty := margin+contentWidth-toolInset-toolWidth, y+lay.height/2-chipHeight/2
		c.rect(tx, ty, toolWidth, chipHeight, 6, 1.5, "", paint{fill: roleAccentSurface, stroke: roleAccent})
		if err := drawBoxLabel(c, logos, tx, ty, toolWidth, chipHeight, layer.Tool, 13.5, 600); err != nil {
			return nil, err
		}
		y += lay.height + layersGap
	}
	return c.bytes(), nil
}

// drawBoxLabel centres a component's name in its box, or puts it after the logo when it has one, shrinking it to fit down to minLabelSize.
func drawBoxLabel(c *canvas, logos logoSource, x, y, w, h float64, comp Component, size float64, weight int) error {
	avail := w - 2*boxLabelPad
	if comp.Logo != "" {
		avail = w - logoPad - iconSize - logoGap - boxLabelPad
	}
	size = min(size, avail/textWidth(comp.Label, 1))
	if size < minLabelSize {
		return fmt.Errorf("component %q: its label needs %.0fpx at the smallest readable size, %.0fpx is free; shorten the label", comp.Label, textWidth(comp.Label, minLabelSize), avail)
	}
	if comp.Logo == "" {
		c.text(x+w/2, y+h/2+size*0.35, comp.Label, textOpts{size: size, weight: weight, anchor: "middle", fill: roleText})
		return nil
	}
	left, top := x+logoPad, y+(h-iconSize)/2
	c.raw(logos.draw(c.pal, comp.Logo, left, top))
	c.text(left+iconSize+logoGap, y+h/2+size*0.35, comp.Label, textOpts{size: size, weight: weight, fill: roleText})
	return nil
}
