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

// replay makes the changes from base to ours in theirs. What ours adds at the end, after a line theirs rewrote, goes at the end.
func replay(base, ours, theirs []string) []string {
	out := slices.Clone(theirs)
	at := 0
	b, o := 0, 0
	rewritten := false
	for _, p := range append(commonLines(base, ours), [2]int{len(base), len(ours)}) {
		for _, gone := range base[b:p[0]] {
			if i := slices.Index(out[at:], gone); i >= 0 {
				out = slices.Delete(out, at+i, at+i+1)
				at += i
				rewritten = false
			}
		}
		if rewritten && p[0] == len(base) {
			at = len(out)
		}
		out = slices.Insert(out, at, ours[o:p[1]]...)
		at += p[1] - o
		if p[0] < len(base) {
			i := slices.Index(out[at:], base[p[0]])
			at += i + 1
			rewritten = i < 0
		}
		b, o = p[0]+1, p[1]+1
	}
	return out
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
