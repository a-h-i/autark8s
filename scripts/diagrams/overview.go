package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	hostGap         = 18.0
	hostsTop        = 102.0
	hostHead        = 38.0
	bandHeight      = 78.0
	bandGap         = 8.0
	nodeHeight      = 36.0
	bandGapText     = 16.0
	bandInset       = 8.0
	bandTextPad     = 12.0
	nodeLabelPad    = 8.0
	legendLead      = 36.0
	legendStep      = 20.0
	legendGap       = 30.0
	nodeInset       = 20.0
	nodeGap         = 8.0
	hostInset       = 14.0
	repositoryInset = 40.0
	nodeTop         = 32.0
)

// The texts of the overview, each measured and drawn with the same value.
var (
	repositoryTitleText = textOpts{size: 17, weight: 600, fill: roleText}
	repositoryTextText  = textOpts{size: 13.5, fill: roleText2}
	hostNameText        = textOpts{size: 15, weight: 600, fill: roleText}
	clusterNameText     = textOpts{size: 14.5, weight: 600, fill: roleText}
	clusterCaptionText  = textOpts{size: 13, anchor: "end", fill: roleText2}
	nodeLabelText       = textOpts{size: 13, anchor: "middle", fill: roleText}
	legendText          = textOpts{size: 12, fill: roleText}
	footerText          = textOpts{size: 14, anchor: "middle", fill: roleText3}
)

// fits reports whether a node label fits a node box of the given width.
func fits(label string, box float64) bool {
	return nodeLabelText.width(label)+nodeLabelPad <= box
}

var numberWords = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}

func numberWord(n int) string {
	if n < len(numberWords) {
		return numberWords[n]
	}
	return strconv.Itoa(n)
}

// counted is "three hosts" or "one host".
func counted(n int, noun string) string {
	if n == 1 {
		return numberWord(n) + " " + noun
	}
	return numberWord(n) + " " + noun + "s"
}

// describe fills {hosts} and {clusters} in the description with the counts, as words.
func describe(desc string, hosts, clusters int) string {
	return strings.NewReplacer("{hosts}", counted(hosts, "host"), "{clusters}", counted(clusters, "cluster")).Replace(desc)
}

// band is a cluster's run of adjacent hosts: the first and last column, and its nodes per column.
type band struct {
	first, last int
	nodes       map[int][]string
}

// bandsOf splits a cluster into one band per run of adjacent hosts it has nodes on.
func bandsOf(c Cluster, hosts []string) []band {
	column := map[string]int{}
	for i, h := range hosts {
		column[h] = i
	}
	nodes := map[int][]string{}
	for _, n := range c.Nodes {
		nodes[column[n.Host]] = append(nodes[column[n.Host]], c.label(n))
	}
	var cols []int
	for col := range nodes {
		cols = append(cols, col)
	}
	sort.Ints(cols)
	var bands []band
	for _, col := range cols {
		if last := len(bands) - 1; last >= 0 && bands[last].last == col-1 {
			bands[last].last = col
			bands[last].nodes[col] = nodes[col]
			continue
		}
		bands = append(bands, band{first: col, last: col, nodes: map[int][]string{col: nodes[col]}})
	}
	return bands
}

// nodeBoxWidth is the width of one node box on a host that holds n nodes of a cluster.
func nodeBoxWidth(hostWidth float64, n int) float64 {
	slots := max(2, n)
	return (hostWidth - 2*nodeInset - nodeGap*float64(slots-1)) / float64(slots)
}

// needsShortLabels reports whether a label in the band is wider than its node box.
func (b band) needsShortLabels(hostWidth float64) bool {
	for _, labels := range b.nodes {
		for _, nodeLabel := range labels {
			if !fits(nodeLabel, nodeBoxWidth(hostWidth, len(labels))) {
				return true
			}
		}
	}
	return false
}

// shortLabelClash returns two labels of the band that shorten to the same label.
func (b band) shortLabelClash() ([2]string, bool) {
	seen := map[string]string{}
	for col := b.first; col <= b.last; col++ {
		for _, nodeLabel := range b.nodes[col] {
			short := shortLabel(nodeLabel)
			if other, ok := seen[short]; ok {
				return [2]string{other, nodeLabel}, true
			}
			seen[short] = nodeLabel
		}
	}
	return [2]string{}, false
}

// shortLabel is a numbered label's first letter and its number, "worker-2" as "w2"; any other label stays.
func shortLabel(label string) string {
	i := strings.LastIndex(label, "-")
	if i < 1 {
		return label
	}
	if _, err := strconv.Atoi(label[i+1:]); err != nil {
		return label
	}
	return label[:1] + label[i+1:]
}

// hostGrid is the host columns of the overview.
type hostGrid struct{ width float64 }

func (g hostGrid) x(i int) float64 { return margin + float64(i)*(g.width+hostGap) }

// renderOverview draws the hosts, and each cluster as bands across the hosts it runs on.
func renderOverview(cfg OverviewConfig, t Topology, pal palette) ([]byte, error) {
	if len(t.Hosts) == 0 || len(t.Clusters) == 0 {
		return nil, fmt.Errorf("the topology has no hosts or no clusters")
	}
	for _, c := range t.Clusters {
		if cfg.Captions[c.Name] == "" {
			return nil, fmt.Errorf("cluster %s has no caption", c.Name)
		}
		if len(c.Nodes) == 0 {
			return nil, fmt.Errorf("cluster %s has no nodes", c.Name)
		}
	}
	nHosts := float64(len(t.Hosts))
	grid := hostGrid{width: (contentWidth - hostGap*(nHosts-1)) / nHosts}

	bottom := hostsTop + hostHead + float64(len(t.Clusters))*(bandHeight+bandGap) + 2
	c := newCanvas(pal, bottom+100, cfg.Title, describe(cfg.Description, len(t.Hosts), len(t.Clusters)))

	repositoryAvail := contentWidth - 2*(repositoryInset-margin)
	if err := checkFit("overview.repository.title", cfg.Repository.Title, repositoryTitleText, repositoryAvail); err != nil {
		return nil, err
	}
	if err := checkFit("overview.repository.text", cfg.Repository.Text, repositoryTextText, repositoryAvail); err != nil {
		return nil, err
	}
	c.rect(margin, margin, contentWidth, 66, 8, 1, "", paint{fill: roleElevated, stroke: roleAccent})
	c.text(repositoryInset, 48, cfg.Repository.Title, repositoryTitleText)
	c.text(repositoryInset, 70, cfg.Repository.Text, repositoryTextText)

	for i, h := range t.Hosts {
		if err := checkFit("a host name from hosts/*.yaml", h, hostNameText, grid.width-2*hostInset); err != nil {
			return nil, err
		}
		x := grid.x(i)
		c.rect(x, hostsTop, grid.width, bottom-hostsTop, 8, 1, "", paint{fill: roleSurface, stroke: roleBorderStrong})
		c.text(x+hostInset, hostsTop+25, h, hostNameText)
	}

	y := hostsTop + hostHead
	for i, cl := range t.Clusters {
		hue := clusterRoles[i%len(clusterRoles)]
		for n, b := range bandsOf(cl, t.Hosts) {
			caption := ""
			if n == 0 {
				caption = cfg.Captions[cl.Name]
			}
			if err := drawBand(c, caption, cl, b, hue, grid, y); err != nil {
				return nil, err
			}
		}
		y += bandHeight + bandGap
	}

	if err := legend(c, cfg.Legend, min(len(t.Clusters), len(clusterRoles)), bottom+22); err != nil {
		return nil, err
	}
	if err := checkFit("overview.footer", cfg.Footer, footerText, contentWidth); err != nil {
		return nil, err
	}
	c.text(canvasWidth/2, bottom+22+56, cfg.Footer, footerText)
	return c.bytes(), nil
}

// drawBand draws one band of a cluster at y with its name, its caption when it has one, and its nodes; it fails when a text does not fit.
func drawBand(c *canvas, caption string, cl Cluster, b band, hue colour, grid hostGrid, y float64) error {
	bx := grid.x(b.first) + bandInset
	bw := grid.x(b.last) + grid.width - grid.x(b.first) - 2*bandInset
	nameWidth := clusterNameText.width(cl.Name)
	if need := 2*bandTextPad + nameWidth; need > bw {
		return fmt.Errorf("cluster %s: its name needs %.0fpx, its band is %.0fpx; the name does not fit its host span, shorten the cluster name", cl.Name, need, bw)
	}
	if need := 2*bandTextPad + bandGapText + nameWidth + clusterCaptionText.width(caption); caption != "" && need > bw {
		return fmt.Errorf("cluster %s: name and caption need %.0fpx, its band is %.0fpx; shorten its caption", cl.Name, need, bw)
	}
	c.rect(bx, y, bw, bandHeight, 8, 1.5, "", tint(hue))
	c.text(bx+bandTextPad, y+21, cl.Name, clusterNameText)
	if caption != "" {
		c.text(bx+bw-bandTextPad, y+21, caption, clusterCaptionText)
	}
	short := b.needsShortLabels(grid.width)
	if short {
		if full, ok := b.shortLabelClash(); ok {
			return fmt.Errorf("cluster %s: the labels %q and %q both shorten to %q; rename a node", cl.Name, full[0], full[1], shortLabel(full[0]))
		}
	}
	for col := b.first; col <= b.last; col++ {
		nodeWidth := nodeBoxWidth(grid.width, len(b.nodes[col]))
		for k, nodeLabel := range b.nodes[col] {
			if short {
				nodeLabel = shortLabel(nodeLabel)
			}
			if !fits(nodeLabel, nodeWidth) {
				return fmt.Errorf("cluster %s: node label %q needs %.0fpx, a node box is %.0fpx", cl.Name, nodeLabel, nodeLabelText.width(nodeLabel)+nodeLabelPad, nodeWidth)
			}
			nx := grid.x(col) + nodeInset + float64(k)*(nodeWidth+nodeGap)
			c.rect(nx, y+nodeTop, nodeWidth, nodeHeight, 5, 1, "", paint{fill: roleSurface, stroke: hue})
			c.text(nx+nodeWidth/2, y+nodeTop+nodeHeight/2+4.5, nodeLabel, nodeLabelText)
		}
	}
	return nil
}

// legend draws the three swatches and their labels, centred, with the top of the swatches at y.
func legend(c *canvas, l Legend, clusters int, y float64) error {
	clusterLead := legendStep*float64(clusters-1) + 26
	widths := []float64{legendLead + legendText.width(l.Host), legendLead + legendText.width(l.Node), clusterLead + legendText.width(l.Cluster)}
	total := widths[0] + widths[1] + widths[2] + 2*legendGap
	if total > contentWidth {
		return fmt.Errorf("the legend needs %.0fpx, the diagram is %.0fpx wide; shorten its texts", total, float64(contentWidth))
	}
	x := (canvasWidth - total) / 2

	c.rect(x, y, 26, 18, 4, 1, "", paint{fill: roleSurface, stroke: roleBorderStrong})
	c.text(x+legendLead, y+14, l.Host, legendText)
	x += widths[0] + legendGap
	c.rect(x, y, 26, 18, 4, 1, "", paint{fill: roleSurface, stroke: roleBorderControl})
	c.text(x+legendLead, y+14, l.Node, legendText)
	x += widths[1] + legendGap
	for i := 0; i < clusters; i++ {
		c.rect(x+float64(i)*legendStep, y, 16, 18, 4, 1.5, "", tint(clusterRoles[i]))
	}
	c.text(x+clusterLead, y+14, l.Cluster, legendText)
	return nil
}
