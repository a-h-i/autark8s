// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/check"
)

// checkFolder writes a folder of checks: each name maps to its script body.
func checkFolder(t *testing.T, checks map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range checks {
		script := "check_" + name + "() {\n" + body + "\n}\n"
		if err := os.WriteFile(filepath.Join(dir, name+".sh"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckEndsWithTheFailedChecksOutputAndTheSummary(t *testing.T) {
	folder := checkFolder(t, map[string]string{
		"alpha": "return 0",
		"beta":  "echo 'bad/file: trailing whitespace'; echo 'other/file: no final newline'; return 1",
		"gamma": "echo 'noise from a passing check'; return 0",
	})
	root := t.TempDir()
	out, err := run(t, "check", "--root", root, "--checks", folder, "--only", "alpha", "--only", "beta", "--only", "gamma")
	if err == nil {
		t.Fatal("a failing check must fail the command")
	}
	want := "beta:\n  bad/file: trailing whitespace\n  other/file: no final newline\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("the output must end with the failed check's name and output, got:\n%s", out)
	}
	if got := err.Error(); got != "1 of 3 checks failed: beta" {
		t.Errorf("summary = %q", got)
	}
}

func TestCheckPassingRunPrintsOnlyPass(t *testing.T) {
	folder := checkFolder(t, map[string]string{"alpha": "echo noise; return 0"})
	out, err := run(t, "check", "--root", t.TempDir(), "--checks", folder, "--only", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if out != "PASS alpha\n" {
		t.Errorf("output = %q", out)
	}
}

// verdictsInOrder is the output of a check run with its first lines, the verdicts, sorted: they come as the checks end.
func verdictsInOrder(out string) string {
	lines := strings.SplitAfter(out, "\n")
	n := slices.IndexFunc(lines, func(l string) bool {
		return !strings.HasPrefix(l, "PASS ") && !strings.HasPrefix(l, "FAIL ") && !strings.HasPrefix(l, "NOT RUN ")
	})
	slices.Sort(lines[:n])
	return strings.Join(lines, "")
}

// clocked writes each line with the time since began.
type clocked struct {
	bytes.Buffer
	began time.Time
}

func (c *clocked) Write(p []byte) (int, error) {
	fmt.Fprintf(&c.Buffer, "%s %s", time.Since(c.began), p)
	return len(p), nil
}

func TestCheckNamesTheChecksStillRunningAfterTenQuietSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		results := make(chan check.Result)
		go func() {
			time.Sleep(9 * time.Second)
			results <- check.Result{Name: "quick", Verdict: check.Pass}
			time.Sleep(21 * time.Second)
			results <- check.Result{Name: "slow", Verdict: check.Pass}
			results <- check.Result{Name: "late", Verdict: check.Pass}
			close(results)
		}()
		out, errOut := clocked{began: time.Now()}, clocked{began: time.Now()}
		collect(&check.Run{Names: []string{"late", "quick", "slow"}, Results: results}, &out, &errOut)
		if want := "9s PASS quick\n30s PASS slow\n30s PASS late\n"; out.String() != want {
			t.Errorf("stdout %q, want %q", out.String(), want)
		}
		if want := "19s autark8s: still running: late, slow\n29s autark8s: still running: late, slow\n"; errOut.String() != want {
			t.Errorf("stderr %q, want %q", errOut.String(), want)
		}
	})
}

func TestCheckPrintsAReasonOnceForAllTheChecksItHeldUp(t *testing.T) {
	results := []check.Result{
		{Name: "a", Verdict: check.NotRun, Missing: []string{"ci is away", "prod is away"}},
		{Name: "b", Verdict: check.Fail, Output: "bad"},
		{Name: "c", Verdict: check.Pass},
		{Name: "d", Verdict: check.NotRun, Missing: []string{"ci is away"}},
	}
	var out bytes.Buffer
	printFindings(&out, results)
	if want := "a, d:\n  not run: ci is away\na:\n  not run: prod is away\nb:\n  bad\n"; out.String() != want {
		t.Errorf("findings %q, want %q", out.String(), want)
	}
	if got, want := summary(results).Error(), "1 of 4 checks failed: b; 2 not run: a, d"; got != want {
		t.Errorf("summary %q, want %q", got, want)
	}
	if got, want := summary(slices.Delete(results, 1, 2)).Error(), "2 of 3 checks not run: a, d"; got != want {
		t.Errorf("summary %q, want %q", got, want)
	}
}

// cancelsOn cancels once what is written to it holds text.
type cancelsOn struct {
	bytes.Buffer
	text   string
	cancel func()
}

func (c *cancelsOn) Write(p []byte) (int, error) {
	n, err := c.Buffer.Write(p)
	if strings.Contains(c.String(), c.text) {
		c.cancel()
	}
	return n, err
}

func TestAnInterruptedCheckPrintsTheFindingsOfTheChecksThatEnded(t *testing.T) {
	folder := checkFolder(t, map[string]string{"alpha": "echo bad/file; return 1", "beta": "sleep 60"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := &cancelsOn{text: "FAIL alpha\n", cancel: cancel}
	cmd := New("test")
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs([]string{"check", "--root", t.TempDir(), "--checks", folder, "--only", "alpha", "--only", "beta"})
	if err := cmd.ExecuteContext(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want the interruption", err)
	}
	if want := "FAIL alpha\nalpha:\n  bad/file\n"; out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
}
