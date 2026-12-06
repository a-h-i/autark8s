package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	layersLeft, layersWidth = 20.0, 840.0
	layersTop, layersGap    = 42.0, 10.0
	labelWidth, toolWidth   = 106.0, 108.0
	chipHeight, chipGap     = 34.0, 8.0
	chipsPerRow             = 5
)

// renderLayers draws the layers top to bottom, each with its components and the tool that applies it.
func renderLayers(cfg LayersConfig, logos logoSource) ([]byte, error) {
	if len(cfg.Layers) == 0 {
		return nil, fmt.Errorf("diagrams.yaml has no layers")
	}
	chipWidth := (layersWidth - labelWidth - toolWidth - 24 - float64(chipsPerRow-1)*chipGap) / chipsPerRow
	chipsLeft := layersLeft + labelWidth

	heights := make([]float64, len(cfg.Layers))
	total := layersTop
	for i, l := range cfg.Layers {
		rows := (len(l.Components) + chipsPerRow - 1) / chipsPerRow
		heights[i] = float64(rows)*chipHeight + float64(rows-1)*chipGap + 28
		total += heights[i] + layersGap
	}
	total += 20 - layersGap

	c := newCanvas(total, cfg.Title, cfg.Description)
	c.text(layersLeft+layersWidth-14-toolWidth/2, 28, cfg.AppliedBy, textOpts{size: 13, anchor: "middle", fill: v("text-3")})

	y := layersTop
	for i, l := range cfg.Layers {
		h := heights[i]
		c.rect(layersLeft, y, layersWidth, h, 8, 1, "", style(v("surface"), v("border-subtle")))
		lines := strings.Split(l.Title, "\n")
		for n, line := range lines {
			ty := y + h/2 + 5.5 + (float64(n)-float64(len(lines)-1)/2)*19
			c.text(layersLeft+16, ty, line, textOpts{size: 15.5, weight: 600, fill: v("text")})
		}
		for k, comp := range l.Components {
			px := chipsLeft + float64(k%chipsPerRow)*(chipWidth+chipGap)
			py := y + 14 + float64(k/chipsPerRow)*(chipHeight+chipGap)
			st, dash := style(v("elevated"), v("border-strong")), ""
			if comp.Slot {
				st, dash = style("none", v("border-control")), "4 3"
			}
			c.rect(px, py, chipWidth, chipHeight, 6, 1, dash, st)
			if err := label(c, logos, px, py, chipWidth, chipHeight, comp, 12.5, 0); err != nil {
				return nil, err
			}
		}
		tx, ty := layersLeft+layersWidth-14-toolWidth, y+h/2-chipHeight/2
		c.rect(tx, ty, toolWidth, chipHeight, 6, 1.5, "", style(v("accent-surface"), v("accent")))
		if err := label(c, logos, tx, ty, toolWidth, chipHeight, l.Tool, 13.5, 600); err != nil {
			return nil, err
		}
		y += h + layersGap
	}
	return c.bytes(), nil
}

// label centres a component's name in its box, or puts it after the logo when it has one, shrinking it to fit.
func label(c *canvas, logos logoSource, x, y, w, h float64, comp Component, size float64, weight int) error {
	if comp.Logo == "" {
		c.text(x+w/2, y+h/2+size*0.35, comp.Name, textOpts{size: size, weight: weight, anchor: "middle", fill: v("text")})
		return nil
	}
	left, top := x+9, y+(h-iconSize)/2
	size = min(size, (w-9-iconSize-6-8)/(float64(utf8.RuneCountInString(comp.Name))*0.55))
	icon, err := logos.draw(comp.Logo, left, top)
	if err != nil {
		return fmt.Errorf("%s: %w", comp.Name, err)
	}
	c.raw(icon)
	c.text(left+iconSize+6, y+h/2+size*0.35, comp.Name, textOpts{size: size, weight: weight, fill: v("text")})
	return nil
}
