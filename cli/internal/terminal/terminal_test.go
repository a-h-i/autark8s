// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package terminal

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func file(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func shown(t *testing.T, f *os.File) string {
	t.Helper()
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Each write is followed by what has to be on the terminal by then.
func TestAStreamShowsEachWriteAtOnceWithoutItsControlCharacters(t *testing.T) {
	t.Parallel()
	for name, steps := range map[string][][2]string{
		"clipboard, erase, C1, bidi": {{"a\x1b]52;c;aGk=\a\x1b[2K\u009b1A\u202eb\n", "a?]52;c;aGk=??[2K?1A?b\n"}},
		"line breaks and tabs":       {{"a\tb\n\n c\n", "a\tb\n\n c\n"}},
		"ordinary Unicode":           {{"é 漢 █ 🙂\n", "é 漢 █ 🙂\n"}},
		"a split character":          {{"a\xf0\x9f", "a"}, {"\x99", "a"}, {"\x82b", "a🙂b"}},
		"a split C1 control":         {{"a\xc2", "a"}, {"\x9b2J", "a?2J"}},
		"a byte of no character":     {{"a\x9b2J\n", "a\ufffd2J\n"}},
		"a cut character":            {{"a\xc3", "a"}, {"\n", "a\ufffd\n"}},
		"a prompt":                   {{"name: ", "name: "}},
		"a line of ssh":              {{"refused\r\n", "refused\n"}},
		"a split line of ssh":        {{"refused\r", "refused"}, {"\nb", "refused\nb"}},
		"a bare carriage return":     {{"real\rfake\n", "real?fake\n"}},
		"a split carriage return":    {{"real\r", "real"}, {"fake\n", "real?fake\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := file(t)
			out, _ := streams(f, file(t))
			for _, step := range steps {
				if n, err := out.Write([]byte(step[0])); n != len(step[0]) || err != nil {
					t.Fatalf("writing %q gave %d, %v", step[0], n, err)
				}
				if got := shown(t, f); got != step[1] {
					t.Fatalf("after %q the terminal has %q, want %q", step[0], got, step[1])
				}
			}
		})
	}
}

func TestAProgramGivenBothStreamsOfOneTerminalKeepsTheOrderOfItsLines(t *testing.T) {
	t.Parallel()
	f := file(t)
	again, err := os.OpenFile(f.Name(), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	cmd := exec.Command("sh", "-c", "for i in 1 2 3 4 5 6 7 8; do echo out$i; echo err$i >&2; done")
	cmd.Stdout, cmd.Stderr = streams(f, again)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	want := "out1\nerr1\nout2\nerr2\nout3\nerr3\nout4\nerr4\nout5\nerr5\nout6\nerr6\nout7\nerr7\nout8\nerr8\n"
	if got := shown(t, f); got != want {
		t.Errorf("got %q", got)
	}
}

func TestRawIsTheFileOfAStreamAndAnyOtherWriterItself(t *testing.T) {
	t.Parallel()
	f, e := file(t), file(t)
	out, errOut := streams(f, e)
	if Raw(out) != io.Writer(f) || Raw(errOut) != io.Writer(e) || Raw(io.Discard) != io.Discard {
		t.Error("Raw gave another writer")
	}
}
