package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cluster is a topology cluster file with one worker node per host given.
func cluster(name string, id int, hosts ...string) string {
	var b strings.Builder
	b.WriteString("name: " + name + "\nid: " + string(rune('0'+id)) + "\nnode_pools:\n  workers:\n    nodes:\n")
	for i, h := range hosts {
		b.WriteString("      " + name + "-worker-" + string(rune('1'+i)) + ": { host: " + h + " }\n")
	}
	return b.String()
}

// topologyDir writes hosts host-1..host-3 and the clusters given, as file name to content.
func topologyDir(t *testing.T, clusters map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for _, h := range []string{"host-1", "host-2", "host-3"} {
		write(t, filepath.Join(dir, "hosts", h+".yaml"), "name: "+h+"\n")
	}
	for name, content := range clusters {
		write(t, filepath.Join(dir, "clusters", name+".yaml"), content)
	}
	return dir
}

func overviewConfig(captions ...string) OverviewConfig {
	cfg := OverviewConfig{Title: "T", Description: "D", HostCaption: "libvirt", Captions: map[string]string{}}
	for _, c := range captions {
		cfg.Captions[c] = "caption of " + c
	}
	return cfg
}

func mustOverview(t *testing.T, dir string, cfg OverviewConfig) string {
	t.Helper()
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	out, err := renderOverview(cfg, topo)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestNodeLabelDropsTheClusterPrefix(t *testing.T) {
	dir := topologyDir(t, map[string]string{"ci": cluster("ci", 1, "host-1")})
	out := mustOverview(t, dir, overviewConfig("ci"))
	if !strings.Contains(out, ">worker-1</text>") || strings.Contains(out, "ci-worker-1") {
		t.Fatalf("node label not shortened:\n%s", out)
	}
}

func TestClustersTakeColoursByIDInOrderAndCycle(t *testing.T) {
	dir := topologyDir(t, map[string]string{
		"a": cluster("a", 4, "host-1"), "b": cluster("b", 1, "host-1"),
		"c": cluster("c", 3, "host-1"), "d": cluster("d", 2, "host-1"),
	})
	out := mustOverview(t, dir, overviewConfig("a", "b", "c", "d"))
	order := []string{">b</text>", ">d</text>", ">c</text>", ">a</text>"}
	last := -1
	for _, o := range order {
		i := strings.Index(out, o)
		if i < last {
			t.Fatalf("clusters not in id order, %s came early", o)
		}
		last = i
	}
	// The fourth cluster, by id, takes the first colour again.
	band := strings.LastIndex(out[:strings.Index(out, ">a</text>")], "<rect")
	if !strings.Contains(out[band:], `class="f-c-a s-c-a"`) {
		t.Fatalf("fourth cluster does not cycle to c-a:\n%s", out[band:])
	}
}

func TestAClusterOnNonAdjacentHostsDrawsOneBandPerRun(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1", "host-3")})
	out := mustOverview(t, dir, overviewConfig("x"))
	if n := strings.Count(out, ">x</text>"); n != 2 {
		t.Fatalf("want two bands named x, got %d", n)
	}
}

func TestAClusterOnAdjacentHostsDrawsOneBandAcrossThem(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1", "host-2")})
	out := mustOverview(t, dir, overviewConfig("x"))
	if n := strings.Count(out, ">x</text>"); n != 1 {
		t.Fatalf("want one band named x, got %d", n)
	}
	if !strings.Contains(out, `x="28" y="140" width="538"`) {
		t.Fatalf("band does not span two hosts:\n%s", out)
	}
}

func TestTheRunsOfASplitClusterShareARow(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1", "host-3")})
	out := mustOverview(t, dir, overviewConfig("x"))
	if n := strings.Count(out, `y="140" width="252"`); n != 2 {
		t.Fatalf("want both bands at y=140, got %d:\n%s", n, out)
	}
}

func TestATooLongCaptionFailsAndNamesTheCluster(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1")})
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := overviewConfig("x")
	cfg.Captions["x"] = strings.Repeat("long ", 20)
	_, err = renderOverview(cfg, topo)
	if err == nil || !strings.Contains(err.Error(), "cluster x: name and caption need") {
		t.Fatalf("want a too-long error, got %v", err)
	}
}

func TestATooLongClusterNameFailsWithAHintAboutTheName(t *testing.T) {
	name := strings.Repeat("n", 40)
	dir := topologyDir(t, map[string]string{"x": cluster(name, 1, "host-1")})
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderOverview(overviewConfig(name), topo)
	if err == nil || !strings.Contains(err.Error(), "shorten the cluster name") || strings.Contains(err.Error(), "caption") {
		t.Fatalf("want a cluster-name error, got %v", err)
	}
}

func TestATooLongNodeLabelFails(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": "name: x\nid: 1\nnode_pools:\n  p:\n    nodes:\n      x-" + strings.Repeat("n", 30) + ": { host: host-1 }\n"})
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderOverview(overviewConfig("x"), topo)
	if err == nil || !strings.Contains(err.Error(), "node label") {
		t.Fatalf("want a node-label error, got %v", err)
	}
}

func TestTheDescriptionTakesItsCountsFromTheTopology(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1")})
	cfg := overviewConfig("x")
	cfg.Description = "{hosts} and {clusters}"
	if out := mustOverview(t, dir, cfg); !strings.Contains(out, "three hosts and one cluster") {
		t.Fatalf("counts not filled in:\n%s", out)
	}
}

func TestTheOutputFolderIsCreated(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "scripts", "diagrams", "diagrams.yaml"), "overview: {title: T, captions: {x: c}}\nlayers: {title: T, layers: [{title: L, tool: {name: Tool}, components: [{name: a}]}]}\n")
	topo := filepath.Join(root, "examples", "reference", "topology")
	write(t, filepath.Join(topo, "hosts", "host-1.yaml"), "name: host-1\n")
	write(t, filepath.Join(topo, "clusters", "x.yaml"), cluster("x", 1, "host-1"))
	out := filepath.Join(t.TempDir(), "new", "dir")
	if err := runDiagrams(root, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "architecture-overview.svg")); err != nil {
		t.Fatal(err)
	}
}

func TestEachClusterHasItsOwnRow(t *testing.T) {
	dir := topologyDir(t, map[string]string{
		"a": cluster("a", 1, "host-1"), "b": cluster("b", 2, "host-2"),
	})
	out := mustOverview(t, dir, overviewConfig("a", "b"))
	if !strings.Contains(out, `y="140" width="252"`) || !strings.Contains(out, `y="226" width="252"`) {
		t.Fatalf("clusters on different hosts share a row:\n%s", out)
	}
}

func TestAClusterWithoutACaptionFails(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1")})
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderOverview(overviewConfig(), topo)
	if err == nil || !strings.Contains(err.Error(), "cluster x has no caption") {
		t.Fatalf("want a missing-caption error, got %v", err)
	}
}

func TestANodeOnAnUnknownHostFails(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-9")})
	if _, err := loadTopology(dir); err == nil || !strings.Contains(err.Error(), "host-9") {
		t.Fatalf("want an unknown-host error, got %v", err)
	}
}

func layersConfig(logo string) LayersConfig {
	return LayersConfig{Title: "T", Description: "D", AppliedBy: "by", Layers: []Layer{{
		Title: "One\ntwo",
		Tool:  Component{Name: "Tool", Logo: logo},
		Components: []Component{
			{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "e"}, {Name: "f", Logo: logo},
			{Name: "yours", Slot: true},
		},
	}}}
}

func TestLayersWrapChipsToASecondRowAndGrowTheLayer(t *testing.T) {
	assets := t.TempDir()
	write(t, filepath.Join(assets, "l.svg"), "<svg/>")
	out, err := renderLayers(layersConfig("l.svg"), logoSource{assets: assets})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `height="104"`) {
		t.Fatalf("a two-row layer is not 104 high:\n%s", out)
	}
}

func TestAMissingLogoFileFailsAndNamesIt(t *testing.T) {
	_, err := renderLayers(layersConfig("gone.svg"), logoSource{assets: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "gone.svg") {
		t.Fatalf("want a missing-logo error naming the file, got %v", err)
	}
}

func TestLogoStylesCropAndBackALogo(t *testing.T) {
	assets := t.TempDir()
	write(t, filepath.Join(assets, "l.svg"), "<svg/>")
	styles := map[string]LogoStyle{"l.svg": {Backing: "light", Crop: &Crop{X: 1, Y: 2, W: 3, H: 4, ImageWidth: 5, ImageHeight: 6}}}
	out, err := renderLayers(layersConfig("l.svg"), logoSource{assets: assets, styles: styles})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`viewBox="1 2 3 4"`, `class="f-tile"`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestRunWritesTheSameBytesTwice(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "design", "assets", "l.svg"), "<svg/>")
	write(t, filepath.Join(root, "scripts", "diagrams", "diagrams.yaml"), "overview: {title: T, description: D, captions: {x: cap}}\nlayers: {title: T, layers: [{title: L, tool: {name: Tool, logo: l.svg}, components: [{name: a}]}]}\n")
	topo := filepath.Join(root, "examples", "reference", "topology")
	write(t, filepath.Join(topo, "hosts", "host-1.yaml"), "name: host-1\n")
	write(t, filepath.Join(topo, "clusters", "x.yaml"), cluster("x", 1, "host-1"))
	var first [2][]byte
	for run := 0; run < 2; run++ {
		out := t.TempDir()
		if err := runDiagrams(root, out); err != nil {
			t.Fatal(err)
		}
		for i, name := range []string{"architecture-overview.svg", "architecture-layers.svg"} {
			data, err := os.ReadFile(filepath.Join(out, name))
			if err != nil {
				t.Fatal(err)
			}
			if run == 0 {
				first[i] = data
			} else if !bytes.Equal(first[i], data) {
				t.Fatalf("%s differs between runs", name)
			}
		}
	}
}

// bothDiagrams renders the overview of a small topology and a layers diagram with a logo on a tile.
func bothDiagrams(t *testing.T) []string {
	t.Helper()
	dir := topologyDir(t, map[string]string{"a": cluster("a", 1, "host-1", "host-2"), "b": cluster("b", 2, "host-3")})
	assets := t.TempDir()
	write(t, filepath.Join(assets, "l.svg"), "<svg/>")
	styles := map[string]LogoStyle{"l.svg": {Backing: "light"}}
	layers, err := renderLayers(layersConfig("l.svg"), logoSource{assets: assets, styles: styles})
	if err != nil {
		t.Fatal(err)
	}
	return []string{mustOverview(t, dir, overviewConfig("a", "b")), string(layers)}
}

func TestOutputUsesNoCSSVariables(t *testing.T) {
	for _, out := range bothDiagrams(t) {
		if strings.Contains(out, "var(") {
			t.Fatal("output has a var(")
		}
	}
}

func TestEveryShapeAndTextHasAFillOrAStrokeAttribute(t *testing.T) {
	shape := regexp.MustCompile(`<(rect|text|path)[ >][^>]*>`)
	paintAttr := regexp.MustCompile(` (fill|stroke)="`)
	for _, out := range bothDiagrams(t) {
		for _, m := range shape.FindAllString(out, -1) {
			if !paintAttr.MatchString(m) {
				t.Fatalf("shape draws in the default black: %s", m)
			}
		}
	}
}

func TestEveryColourClassUsedHasADarkRule(t *testing.T) {
	class := regexp.MustCompile(`class="([^"]+)"`)
	for _, out := range bothDiagrams(t) {
		style := out[strings.Index(out, "<style>"):strings.Index(out, "</style>")]
		for _, m := range class.FindAllStringSubmatch(out, -1) {
			for _, c := range strings.Fields(m[1]) {
				if !strings.Contains(style, "."+c+" {") {
					t.Fatalf("class %s has no dark rule", c)
				}
			}
		}
	}
}

func TestASplitClusterCaptionsOnlyItsFirstBand(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1", "host-3")})
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	out, err := renderOverview(overviewConfig("x"), topo)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(out), ">x</text>"); got != 2 {
		t.Fatalf("want the name on both bands, got %d", got)
	}
	if got := strings.Count(string(out), ">caption of x</text>"); got != 1 {
		t.Fatalf("want one caption, got %d", got)
	}
}

func TestLabelsThatDoNotFitAreAllShortenedByOneRule(t *testing.T) {
	nodes := ""
	for _, n := range []string{"cp-1", "worker-1", "worker-2", "worker-3"} {
		nodes += "      x-" + n + ": { host: host-1 }\n"
	}
	nodes += "      x-worker-4: { host: host-2 }\n"
	dir := topologyDir(t, map[string]string{"x": "name: x\nid: 1\nnode_pools:\n  p:\n    nodes:\n" + nodes})
	out := mustOverview(t, dir, overviewConfig("x"))
	for _, want := range []string{">c1</text>", ">w1</text>", ">w2</text>", ">w3</text>", ">w4</text>"} {
		if !strings.Contains(out, want) {
			t.Fatalf("want %s in the band:\n%s", want, out)
		}
	}
	if strings.Contains(out, ">worker-") {
		t.Fatalf("a band mixes short and full labels:\n%s", out)
	}
}

func TestLabelsThatFitAreKept(t *testing.T) {
	dir := topologyDir(t, map[string]string{"x": cluster("x", 1, "host-1", "host-2")})
	out := mustOverview(t, dir, overviewConfig("x"))
	if !strings.Contains(out, ">worker-1</text>") || !strings.Contains(out, ">worker-2</text>") {
		t.Fatalf("labels that fit were shortened:\n%s", out)
	}
}

func TestLabelsThatShortenToTheSameLabelFail(t *testing.T) {
	nodes := ""
	for _, n := range []string{"cp-1", "compute-1", "worker-1", "worker-2"} {
		nodes += "      x-" + n + ": { host: host-1 }\n"
	}
	dir := topologyDir(t, map[string]string{"x": "name: x\nid: 1\nnode_pools:\n  p:\n    nodes:\n" + nodes})
	topo, err := loadTopology(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderOverview(overviewConfig("x"), topo)
	if err == nil || !strings.Contains(err.Error(), "cp-1") || !strings.Contains(err.Error(), "compute-1") {
		t.Fatalf("want an error naming the clashing labels, got %v", err)
	}
}
