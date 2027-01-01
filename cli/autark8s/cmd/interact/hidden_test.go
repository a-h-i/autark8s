// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package interact

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

// onTerminal is a session on a real terminal: what is written to keys is typed there, and screen gives what it shows.
func onTerminal(t *testing.T, ctx context.Context) (s *Session, tty, keys *os.File, screen *bufio.Reader) {
	t.Helper()
	keys, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { keys.Close(); tty.Close() })
	if err := keys.SetReadDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Logf("a read of this terminal has no deadline: %v", err)
	}
	cmd := &cobra.Command{Use: "x"}
	cmd.SetContext(ctx)
	cmd.SetIn(tty)
	cmd.SetErr(tty)
	return New(cmd), tty, keys, bufio.NewReader(keys)
}

func echoes(t *testing.T, tty *os.File) bool {
	t.Helper()
	state, err := unix.IoctlGetTermios(int(tty.Fd()), getTermios)
	if err != nil {
		t.Fatal(err)
	}
	return state.Lflag&unix.ECHO != 0
}

// waitFor reads the screen up to the text.
func waitFor(t *testing.T, screen *bufio.Reader, text string) string {
	t.Helper()
	var seen strings.Builder
	for !strings.HasSuffix(seen.String(), text) {
		b, err := screen.ReadByte()
		if err != nil {
			t.Fatalf("no %q on the screen, only %q: %v", text, seen.String(), err)
		}
		seen.WriteByte(b)
	}
	return seen.String()
}

func TestATerminalDoesNotShowAHiddenAnswerAndShowsTheNextOne(t *testing.T) {
	s, tty, keys, screen := onTerminal(t, t.Context())
	var secret, name string
	done := make(chan error, 1)
	go func() {
		done <- s.Fill([]Value{Hidden("token", "token", &secret), Arg("name", "name", &name)}, nil)
	}()
	waitFor(t, screen, "token (hidden): ")
	if echoes(t, tty) {
		t.Fatal("the terminal shows what is typed at a hidden prompt")
	}
	io.WriteString(keys, "made-up-token\n")
	if seen := waitFor(t, screen, "name: "); strings.Contains(seen, "made-up") {
		t.Errorf("the screen shows %q", seen)
	}
	if !echoes(t, tty) {
		t.Fatal("the terminal does not show what is typed at the next prompt")
	}
	io.WriteString(keys, "ada\n")
	waitFor(t, screen, "ada")
	if err := <-done; err != nil || secret != "made-up-token" || name != "ada" {
		t.Errorf("got %d characters and %q, %v", len(secret), name, err)
	}
}

func TestAHiddenPromptThatIsInterruptedLeavesTheTerminalAsItWas(t *testing.T) {
	ctx, interrupt := context.WithCancel(t.Context())
	s, tty, _, screen := onTerminal(t, ctx)
	var secret string
	done := make(chan error, 1)
	go func() { done <- s.Fill([]Value{Hidden("token", "token", &secret)}, nil) }()
	waitFor(t, screen, "token (hidden): ")
	interrupt()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if !echoes(t, tty) {
		t.Error("the terminal no longer shows what is typed")
	}
}

func TestChooseTakesANumberAndTheFirstForABlank(t *testing.T) {
	for input, want := range map[string]int{"\n": 0, "2\n": 1, "0\n3\nb\n2\n": 1} {
		_, s, prompts := session(t, input, true)
		if got, err := s.Choose("kind", []string{"a", "b"}); err != nil || got != want {
			t.Errorf("%q gives %d, %v", input, got, err)
		}
		if !slices.Contains(strings.Split(prompts.String(), "\n"), "  2) b") {
			t.Errorf("%q: it lists %q", input, prompts)
		}
	}
}

func TestOfferTakesABlankForNoneAndAsksNothingOutsideATerminal(t *testing.T) {
	var value string
	_, s, _ := session(t, "\n", true)
	if err := s.Offer(Arg("x", "x", &value)); err != nil || value != "" {
		t.Errorf("a blank gives %q, %v", value, err)
	}
	_, s, prompts := session(t, "a\n", false)
	if err := s.Offer(Arg("x", "x", &value)); err != nil || value != "" || prompts.Len() > 0 {
		t.Errorf("outside a terminal: %q, %v, asked %q", value, err, prompts)
	}
}
