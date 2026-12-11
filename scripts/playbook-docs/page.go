package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// shapes draws each kind in a shape of its own, so the kinds differ where the website's colours are missing.
var shapes = map[kind][2]string{
	step:     {`["`, `"]`},
	operator: {`[["`, `"]]`},
	inform:   {`[/"`, `"/]`},
	refuse:   {`{{"`, `"}}`},
	halt:     {`>"`, `"]`},
	stop:     {`(["`, `"])`},
}

const legend = "```mermaid\n" +
	"flowchart LR\n" +
	"  k1[\"A step\"]:::step\n" +
	"  k2[[\"Runs on your machine\"]]:::operator\n" +
	"  k3[/\"Only shows something\"/]:::inform\n" +
	"  k4>\"Halts unless the run has --yes\"]:::halt\n" +
	"  k5{{\"Refuses: the host's run stops with an error\"}}:::refuse\n" +
	"  k6([\"Stops: ends the host's run, or the role, without an error\"]):::stop\n" +
	"```\n"

// flow draws a list of items as a flowchart: one main path down, and a dotted branch to each node that can end the run.
type flow struct {
	b       strings.Builder
	edges   []string
	n       int
	pending string // the label of the next edge on the main path
	// dryNode is the node a dry run alone takes, and dryFrom the node before it: the real run goes on from there.
	dryNode, dryFrom string
}

func renderFlow(items []item) string {
	f := &flow{}
	f.b.WriteString("flowchart TB\n")
	f.walk(items, "", 1)
	for _, e := range f.edges {
		f.b.WriteString("  " + e + "\n")
	}
	return f.b.String()
}

func (f *flow) id(prefix string) string {
	f.n++
	return fmt.Sprintf("%s%d", prefix, f.n)
}

func (f *flow) line(depth int, s string) {
	f.b.WriteString(strings.Repeat("  ", depth) + s + "\n")
}

func (f *flow) edge(from, arrow, label, to string) {
	if from == f.dryNode && label == "not a dry run" {
		from = f.dryFrom
	}
	if label != "" {
		arrow += `|"` + escape(label) + `"|`
	}
	f.edges = append(f.edges, from+" "+arrow+" "+to)
}

// walk draws the items after the node last, and returns the last node of the main path.
func (f *flow) walk(items []item, last string, depth int) string {
	for _, it := range items {
		if it.phase != nil {
			last = f.phase(it, last, depth)
			continue
		}
		id := f.id("n")
		shape := shapes[it.kind]
		f.line(depth, id+shape[0]+escape(it.label)+shape[1]+":::"+string(it.kind))
		label := it.when
		if f.pending != "" {
			label = f.pending
		}
		if it.kind.side() {
			if last != "" {
				f.edge(last, "-.->", label, id)
			}
			continue
		}
		f.pending = ""
		if last != "" {
			f.edge(last, "-->", label, id)
		}
		if label == "dry run" {
			f.dryNode, f.dryFrom = id, last
		}
		last = id
	}
	return last
}

func (f *flow) phase(it item, last string, depth int) string {
	p := it.phase
	if it.when != "" {
		f.pending = it.when
	}
	id := f.id("p")
	if p.title == "" && p.rescue == nil {
		last = f.walk(p.items, last, depth)
	} else {
		f.line(depth, "subgraph "+id+` ["`+escape(p.title)+`"]`)
		last = f.walk(p.items, last, depth+1)
		f.line(depth, "end")
	}
	f.pending = ""
	if p.rescue != nil {
		rescue := f.id("p")
		f.line(depth, "subgraph "+rescue+` ["If a task fails"]`)
		f.walk(p.rescue, "", depth+1)
		f.line(depth, "end")
		f.edge(id, "-.->", "", rescue)
	}
	if p.always != nil {
		f.line(depth, "subgraph "+f.id("p")+` ["Always, at the end"]`)
		last = f.walk(p.always, last, depth+1)
		f.line(depth, "end")
	}
	return last
}

var jinja = regexp.MustCompile(`\{\{.*?\}\}`)

// escape writes a label's text as Mermaid shows it, not as its syntax.
func escape(s string) string {
	s = jinja.ReplaceAllString(s, "…")
	return strings.NewReplacer(`"`, "#quot;", "<", "#lt;", ">", "#gt;").Replace(s)
}

// prose writes a header comment as Markdown: outside code spans, < and > are text, not HTML.
func prose(s string) string {
	parts := strings.Split(s, "`")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(parts[i])
	}
	return strings.Join(parts, "`")
}

func mermaid(body string) string {
	return "```mermaid\n" + body + "```\n"
}

// playbookPage is the reference page of the playbook at path, in the collection at dir.
func playbookPage(dir, path string) (string, error) {
	header, units, err := playbookUnits(dir, path)
	if err != nil {
		return "", err
	}
	name := strings.TrimSuffix(filepath.Base(path), ".yml")
	var b strings.Builder
	fmt.Fprintf(&b, "# The %s playbook\n\n", name)
	if header != "" {
		b.WriteString(prose(header) + "\n\n")
	}
	fmt.Fprintf(&b, "This page is generated from `playbooks/%s.yml` in the host collection and the task files it runs: their header comments, task names and modules.\n\n", name)
	b.WriteString("## Reading the diagrams\n\n")
	b.WriteString("Each diagram runs top to bottom. A dotted arrow branches to where a host's run can end. A box is a block or an included task file. An arrow's label is when the next step runs.\n\n")
	b.WriteString(legend)
	if len(units) > 1 {
		b.WriteString("\n## The roles in order\n\n")
		var lines []string
		for i, u := range units {
			lines = append(lines, fmt.Sprintf(`  r%d["%s"]:::step`, i+1, escape(u.name)))
		}
		var chain []string
		for i := range units {
			chain = append(chain, fmt.Sprintf("r%d", i+1))
		}
		body := "flowchart TB\n" + strings.Join(lines, "\n") + "\n"
		if len(chain) > 1 {
			body += "  " + strings.Join(chain, " --> ") + "\n"
		}
		b.WriteString(mermaid(body))
	}
	for _, u := range units {
		fmt.Fprintf(&b, "\n## %s\n\n", u.name)
		if u.source != "" {
			fmt.Fprintf(&b, "From `%s`.\n\n", u.source)
		}
		if u.header != "" {
			b.WriteString(prose(u.header) + "\n\n")
		}
		b.WriteString(mermaid(renderFlow(u.items)))
	}
	return b.String(), nil
}
