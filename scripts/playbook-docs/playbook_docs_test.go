package main

import (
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

// page writes the files under a fresh collection and returns the page of playbooks/demo.yml.
func page(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		write(t, filepath.Join(dir, name), content)
	}
	out, err := playbookPage(dir, filepath.Join(dir, "playbooks", "demo.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

const demoPlay = "---\n# Sets up a demo host.\n# Two lines of header.\n- name: Demo\n  hosts: hosts\n  roles:\n    - demo\n"

// node is the id and class of the node labelled label; it fails unless exactly one node has the label.
func node(t *testing.T, out, label string) (string, string) {
	t.Helper()
	re := regexp.MustCompile(`(?m)^\s*(n\d+)\W+` + regexp.QuoteMeta(label) + `\W+:::(\w+)$`)
	m := re.FindAllStringSubmatch(out, -1)
	if len(m) != 1 {
		t.Fatalf("want one node %q, found %d in:\n%s", label, len(m), out)
	}
	return m[0][1], m[0][2]
}

func hasEdge(out, from, arrow, label, to string) bool {
	if label != "" {
		arrow += `|"` + label + `"|`
	}
	return strings.Contains(out, "\n  "+from+" "+arrow+" "+to+"\n")
}

func TestEachKindIsDetected(t *testing.T) {
	out := page(t, map[string]string{
		"playbooks/demo.yml": demoPlay,
		"roles/demo/tasks/main.yml": `---
- name: Copy a file
  ansible.builtin.copy: {src: a, dest: b}
- name: Refuse a bad host
  ansible.builtin.fail: {msg: bad}
- name: Refuse a bad value
  ansible.builtin.assert: {that: x > 1}
- name: Halt unless told yes
  ansible.builtin.assert:
    that: warnings | length == 0 or autark8s_yes | default(false) | bool
- name: Show the plan
  ansible.builtin.debug: {msg: plan}
- name: End this host
  ansible.builtin.meta: end_host
- name: Read a file here
  ansible.builtin.command: cat x
  delegate_to: localhost
- name: Flush
  ansible.builtin.meta: flush_handlers
`,
	})
	for label, want := range map[string]string{
		"Copy a file": "step", "Refuse a bad host": "refuse", "Refuse a bad value": "refuse",
		"Halt unless told yes": "halt", "Show the plan": "inform", "End this host": "stop",
		"Read a file here": "operator", "Flush": "step",
	} {
		if _, got := node(t, out, label); got != want {
			t.Errorf("%s: kind %s, want %s", label, got, want)
		}
	}
	if strings.Contains(out, "classDef") {
		t.Error("a page defines a class; the website's CSS colours the kinds")
	}
}

func TestEndsBranchOffTheMainPath(t *testing.T) {
	out := page(t, map[string]string{
		"playbooks/demo.yml": demoPlay,
		"roles/demo/tasks/main.yml": `---
- name: First
  ansible.builtin.command: a
- name: Refuse
  ansible.builtin.fail: {msg: no}
- name: Stop the dry run here
  ansible.builtin.debug: {msg: dry}
  when: ansible_check_mode
- name: Halt
  ansible.builtin.assert: {that: autark8s_yes}
  when: not ansible_check_mode
- name: Second
  ansible.builtin.command: b
  when: not ansible_check_mode
- name: Third
  ansible.builtin.command: c
  when: some_var | bool
- name: Wait for {{ what }}
  ansible.builtin.command: d
`,
	})
	first, _ := node(t, out, "First")
	ref, _ := node(t, out, "Refuse")
	dry, _ := node(t, out, "Stop the dry run here")
	hlt, _ := node(t, out, "Halt")
	second, _ := node(t, out, "Second")
	third, _ := node(t, out, "Third")
	wait, _ := node(t, out, "Wait for …")
	for _, e := range [][4]string{
		{first, "-.->", "", ref}, {first, "-->", "dry run", dry}, {first, "-.->", "not a dry run", hlt},
		{first, "-->", "not a dry run", second}, {second, "-->", "", third}, {third, "-->", "", wait},
	} {
		if !hasEdge(out, e[0], e[1], e[2], e[3]) {
			t.Errorf("no edge %v in:\n%s", e, out)
		}
	}
	for _, from := range []string{ref, dry, hlt} {
		if strings.Contains(out, "\n  "+from+" -") {
			t.Errorf("%s leads on:\n%s", from, out)
		}
	}
	if strings.Contains(out, "some_var") {
		t.Errorf("a raw condition is printed:\n%s", out)
	}
}

func TestBlocksAndIncludesArePhases(t *testing.T) {
	out := page(t, map[string]string{
		"playbooks/demo.yml": demoPlay,
		"roles/demo/tasks/main.yml": `---
# The demo role.
- name: Prepare the host
  block:
    - name: Inside the block
      ansible.builtin.command: a
  rescue:
    - name: Say it failed
      ansible.builtin.fail: {msg: failed}
- name: Check the network
  ansible.builtin.include_tasks: sub/check.yml
- name: Run each action
  ansible.builtin.include_tasks: "ops/{{ action }}.yml"
- name: Ping every address
  ansible.builtin.command: "ping {{ item }}"
  loop: [a, b, c]
- name: Probe again
  ansible.builtin.include_tasks: probe.yml
`,
		"roles/demo/tasks/sub/check.yml": "---\n- name: Probe\n  ansible.builtin.import_tasks: probe.yml\n",
		"roles/demo/tasks/probe.yml":     "---\n- name: Send a probe\n  ansible.builtin.command: probe\n",
	})
	for _, want := range []string{
		`subgraph p\d+ \["Prepare the host"\]\n\s+n\d+\["Inside the block"\]:::step\n\s+end`,
		`subgraph p\d+ \["If a task fails"\]\n\s+n\d+\{\{"Say it failed"\}\}:::refuse\n\s+end`,
		`subgraph p\d+ \["Check the network"\]\n\s+subgraph p\d+ \["Probe"\]\n\s+n\d+\["Send a probe"\]:::step\n\s+end\n\s+end`,
		`n\d+\["Run each action"\]:::step`,
	} {
		if !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("no match for %s in:\n%s", want, out)
		}
	}
	node(t, out, "Ping every address")
	node(t, out, "Send a probe")
	if _, k := node(t, out, "Probe again"); k != "step" {
		t.Errorf("a file included again is not one step: %s", k)
	}
	if !strings.Contains(out, "From `roles/demo/tasks/main.yml`.\n\nThe demo role.\n") {
		t.Errorf("the role's section lacks its source and header:\n%s", out)
	}
}

func TestPageOpensWithHeaderAndOverview(t *testing.T) {
	out := page(t, map[string]string{
		"playbooks/demo.yml":       "---\n# Sets up a demo host: --limit <host>, `<host>`.\n- name: Demo\n  hosts: hosts\n  roles:\n    - one\n    - role: two\n      vars: {x: 1}\n",
		"roles/one/tasks/main.yml": "---\n- name: A\n  ansible.builtin.command: a\n",
		"roles/two/tasks/main.yml": "---\n- name: B\n  ansible.builtin.command: b\n",
	})
	if !strings.HasPrefix(out, "# The demo playbook\n\nSets up a demo host: --limit &lt;host&gt;, `<host>`.\n") {
		t.Errorf("the page doesn't open with its header:\n%s", out)
	}
	overview := "## The roles in order\n\n```mermaid\nflowchart TB\n  r1[\"one\"]:::step\n  r2[\"two\"]:::step\n  r1 --> r2\n```\n"
	if !strings.Contains(out, overview) || strings.Index(out, "\n## one\n") > strings.Index(out, "\n## two\n") {
		t.Errorf("no overview of the roles in order, or the sections are out of order:\n%s", out)
	}
}

func TestIncludeRoleIsTheRoleSection(t *testing.T) {
	out := page(t, map[string]string{
		"playbooks/demo.yml":       "---\n- name: Demo\n  hosts: all\n  tasks:\n    - name: Run it\n      ansible.builtin.include_role:\n        name: one\n        tasks_from: run\n",
		"roles/one/tasks/run.yml":  "---\n- name: Run step\n  ansible.builtin.command: a\n",
		"roles/one/tasks/main.yml": "---\n- name: Main step\n  ansible.builtin.command: a\n",
	})
	node(t, out, "Run step")
	if strings.Contains(out, "Main step") || strings.Contains(out, "The roles in order") {
		t.Errorf("the page doesn't show only the role's tasks_from file:\n%s", out)
	}
}

func TestMissingIncludeFails(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "playbooks", "demo.yml"), demoPlay)
	write(t, filepath.Join(dir, "roles", "demo", "tasks", "main.yml"), "---\n- name: Gone\n  ansible.builtin.include_tasks: gone.yml\n")
	_, err := playbookPage(dir, filepath.Join(dir, "playbooks", "demo.yml"))
	if err == nil || !strings.Contains(err.Error(), "gone.yml") {
		t.Fatalf("want an error naming gone.yml, got %v", err)
	}
}

func TestWritePagesRemovesStalePages(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "playbooks", "demo.yml"), demoPlay)
	write(t, filepath.Join(dir, "roles", "demo", "tasks", "main.yml"), "---\n- name: A\n  ansible.builtin.command: a\n")
	write(t, filepath.Join(out, "old.md"), "old")
	if err := writePages(dir, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "old.md")); !os.IsNotExist(err) {
		t.Error("a page whose playbook is gone was kept")
	}
	if _, err := os.Stat(filepath.Join(out, "demo.md")); err != nil {
		t.Error(err)
	}
}
