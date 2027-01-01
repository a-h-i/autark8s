// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// conflicts.go resolves a merge's conflicts as an adopter would.

package main

import (
	"errors"
	"slices"
	"strings"
)

// resolve settles each conflict in text: the release's side, with what the adopter changed since the base made in it too.
func resolve(text string) (string, error) {
	var out, ours, base, theirs []string
	into := &out
	for _, l := range splitLines(text) {
		switch {
		case strings.HasPrefix(l, "<<<<<<< "):
			ours, base, theirs = nil, nil, nil
			into = &ours
		case strings.HasPrefix(l, "||||||| ") && into == &ours:
			into = &base
		case strings.HasPrefix(l, "=======") && into == &base:
			into = &theirs
		case strings.HasPrefix(l, ">>>>>>> ") && into == &theirs:
			out = append(out, replay(base, ours, theirs)...)
			into = &out
		default:
			*into = append(*into, l)
		}
	}
	if into != &out {
		return "", errors.New("a conflict's markers are not whole")
	}
	return strings.Join(out, ""), nil
}

// replay makes the changes from base to ours in theirs. A line ours adds goes after theirs that are indented deeper, so it never splits what they belong to.
func replay(base, ours, theirs []string) []string {
	out := slices.Clone(theirs)
	at := 0
	b, o := 0, 0
	for _, p := range append(commonLines(base, ours), [2]int{len(base), len(ours)}) {
		for _, gone := range base[b:p[0]] {
			if i := slices.Index(out[at:], gone); i >= 0 {
				out = slices.Delete(out, at+i, at+i+1)
				at += i
			}
		}
		for i, line := range ours[o:p[1]] {
			// As many lines as are gone take their place.
			if i >= p[0]-b {
				at += deeper(out[at:], line)
			}
			out = slices.Insert(out, at, line)
			at++
		}
		if p[0] < len(base) {
			at += slices.Index(out[at:], base[p[0]]) + 1
		}
		b, o = p[0]+1, p[1]+1
	}
	return out
}

// deeper counts the lines at the start of lines up to the last that is indented deeper than line. Blank lines decide nothing.
func deeper(lines []string, line string) int {
	n := 0
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if strings.TrimSpace(line) == "" || depth(l) <= depth(line) {
			break
		}
		n = i + 1
	}
	return n
}

// depth is a line's indentation; the start of a document is above every other line.
func depth(line string) int {
	if line == "---\n" {
		return -1
	}
	return indent(line)
}

// commonLines pairs the indexes of a longest common subsequence of a and b.
func commonLines(a, b []string) [][2]int {
	length := make([][]int, len(a)+1)
	for i := range length {
		length[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				length[i][j] = length[i+1][j+1] + 1
			} else {
				length[i][j] = max(length[i+1][j], length[i][j+1])
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			out = append(out, [2]int{i, j})
			i, j = i+1, j+1
		case length[i+1][j] >= length[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}
