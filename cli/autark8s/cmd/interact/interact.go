// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package interact holds the rules every command follows for prompts, flags and --apply.
package interact

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// asTerminal is a reader that says it is a terminal.
type asTerminal struct{ io.Reader }

func (asTerminal) IsTerminal() bool { return true }

// AsTerminal returns r as a terminal, for a test that answers prompts.
func AsTerminal(r io.Reader) io.Reader { return asTerminal{r} }

func isTerminal(r io.Reader) bool {
	switch r := r.(type) {
	case interface{ IsTerminal() bool }:
		return r.IsTerminal()
	case *os.File:
		return term.IsTerminal(int(r.Fd()))
	}
	return false
}

// AddApply adds --apply to cmd.
func AddApply(cmd *cobra.Command) {
	cmd.Flags().Bool("apply", false, "make the change without asking; outside a terminal the change is made only with it")
}

// Session is one command's conversation with the person: its flags, input, prompts and whether input is a terminal.
type Session struct {
	cmd      *cobra.Command
	in       *bufio.Reader
	terminal bool
}

// New returns the session of cmd, on its input and its error output.
func New(cmd *cobra.Command) *Session {
	in := cmd.InOrStdin()
	return &Session{cmd: cmd, in: bufio.NewReader(in), terminal: isTerminal(in)}
}

// Value is one value a command needs: a flag or an argument.
type Value struct {
	// Name is how a message names the value: --region or <name>.
	Name string
	// Prompt is what a prompt asks for.
	Prompt string
	// Check refuses an answer, saying why; nil accepts any.
	Check func(answer string) error

	// hidden says the answer is a secret: a terminal does not show what is typed.
	hidden bool
	given  bool
	set    func(answer string) error
	// fallback is the answer of a value that is not given; nil has none.
	fallback func() string
}

// WithDefault returns v with the answer it takes when a terminal's answer is blank, and outside a terminal.
func (v Value) WithDefault(answer func() string) Value {
	v.fallback = answer
	return v
}

// Flag is the value of flag name of cmd.
func Flag(cmd *cobra.Command, name, prompt string) Value {
	return Value{Name: "--" + name, Prompt: prompt, given: cmd.Flags().Changed(name), set: func(a string) error { return cmd.Flags().Set(name, a) }}
}

// Arg is an argument that is given when *dst is not empty.
func Arg(name, prompt string, dst *string) Value {
	return Value{Name: "<" + name + ">", Prompt: prompt, given: *dst != "", set: func(a string) error { *dst = a; return nil }}
}

// Hidden is a secret that is given when *dst is not empty.
func Hidden(name, prompt string, dst *string) Value {
	v := Arg(name, prompt, dst)
	v.Name, v.hidden = name, true
	return v
}

// Terminal says whether the person can be asked.
func (s *Session) Terminal() bool { return s.terminal }

// Rest is all of the input that is not read yet.
func (s *Session) Rest() ([]byte, error) { return io.ReadAll(s.in) }

// Offer asks for v in a terminal, unless it is given; a blank answer leaves it out.
func (s *Session) Offer(v Value) error {
	if v.given || !s.terminal {
		return nil
	}
	_, err := s.ask(v, true)
	return err
}

// Choose asks in a terminal for one of the options, and gives its index; a blank answer is the first.
func (s *Session) Choose(what string, options []string) (int, error) {
	out := s.cmd.ErrOrStderr()
	fmt.Fprintln(out, what+":")
	for i, option := range options {
		fmt.Fprintf(out, "  %d) %s\n", i+1, option)
	}
	for {
		fmt.Fprint(out, "choose [1]: ")
		answer, err := s.line()
		if err != nil {
			return 0, fmt.Errorf("no answer for %s: %w", what, err)
		}
		if answer == "" {
			return 0, nil
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
		fmt.Fprintf(out, "type a number from 1 to %d\n", len(options))
	}
}

// Fill makes sure every required value and at least one of the alternatives is given. Without a terminal it
// returns one error naming all that are missing; with one it asks for them.
func (s *Session) Fill(required, oneOf []Value) error {
	missing := slices.DeleteFunc(slices.Clone(required), func(v Value) bool { return v.given })
	needOne := len(oneOf) > 0 && !slices.ContainsFunc(oneOf, func(v Value) bool { return v.given })
	if len(missing) == 0 && !needOne {
		return nil
	}
	if !s.terminal {
		defaulted := slices.DeleteFunc(slices.Clone(missing), func(v Value) bool { return v.fallback == nil })
		missing = slices.DeleteFunc(missing, func(v Value) bool { return v.fallback != nil })
		var parts []string
		if len(missing) > 0 {
			parts = append(parts, "missing "+names(missing))
		}
		if needOne {
			parts = append(parts, "give at least one of "+names(oneOf))
		}
		if len(parts) > 0 {
			return errors.New(strings.Join(parts, "; "))
		}
		for _, v := range defaulted {
			if err := v.set(v.fallback()); err != nil {
				return err
			}
		}
		return nil
	}
	for _, v := range missing {
		if _, err := s.ask(v, false); err != nil {
			return err
		}
	}
	for needOne {
		for _, v := range oneOf {
			answered, err := s.ask(v, true)
			if err != nil {
				return err
			}
			needOne = needOne && !answered
		}
		if needOne {
			fmt.Fprintln(s.cmd.ErrOrStderr(), "give at least one of "+names(oneOf))
		}
	}
	return nil
}

func names(values []Value) string {
	var all []string
	for _, v := range values {
		all = append(all, v.Name)
	}
	return strings.Join(all, ", ")
}

// ask asks for v until it is answered and accepted; a blank answer is taken as none when blank is allowed.
func (s *Session) ask(v Value, blank bool) (bool, error) {
	out := s.cmd.ErrOrStderr()
	for {
		suffix := ""
		if v.hidden {
			suffix = " (hidden)"
		}
		if blank {
			suffix += " (blank to skip)"
		}
		fallback := ""
		if v.fallback != nil {
			fallback = v.fallback()
			suffix += " [" + fallback + "]"
		}
		answer, err := s.answer(v.Prompt+suffix+": ", v.hidden)
		if err != nil {
			return false, fmt.Errorf("no answer for %s: %w", v.Name, err)
		}
		if answer == "" {
			answer = fallback
		}
		if answer == "" {
			if blank {
				return false, nil
			}
			continue
		}
		if v.Check != nil {
			if err := v.Check(answer); err != nil {
				fmt.Fprintln(out, err)
				continue
			}
		}
		if err := v.set(answer); err != nil {
			fmt.Fprintln(out, err)
			continue
		}
		return true, nil
	}
}

// answer prompts and reads one line. For a hidden one the terminal's echo is off from before the prompt until the answer or Ctrl-C.
func (s *Session) answer(prompt string, hidden bool) (string, error) {
	out := s.cmd.ErrOrStderr()
	if file, ok := s.cmd.InOrStdin().(*os.File); ok && hidden {
		restore, err := hideEcho(int(file.Fd()))
		if err != nil {
			return "", fmt.Errorf("the terminal can't hide what is typed: %w", err)
		}
		defer func() {
			restore()
			fmt.Fprintln(out)
		}()
	}
	fmt.Fprint(out, prompt)
	return s.line()
}

// line reads one answer, without its newline.
func (s *Session) line() (string, error) {
	type read struct {
		line string
		err  error
	}
	answer := make(chan read, 1)
	go func() {
		line, err := s.in.ReadString('\n')
		answer <- read{line, err}
	}()
	ctx := s.cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-answer:
		if r.err != nil && !(errors.Is(r.err, io.EOF) && r.line != "") {
			return "", r.err
		}
		return strings.TrimSpace(r.line), nil
	}
}

// Accept asks a yes or no question in a terminal; a blank answer is yes.
func (s *Session) Accept(question string) (bool, error) {
	fmt.Fprintf(s.cmd.ErrOrStderr(), "%s [Y/n] ", question)
	answer, err := s.line()
	if err != nil {
		return false, fmt.Errorf("no answer for %s: %w", question, err)
	}
	a := strings.ToLower(answer)
	return a == "" || a == "y" || a == "yes", nil
}

// ApplyGiven says whether --apply was given.
func (s *Session) ApplyGiven() bool {
	apply, _ := s.cmd.Flags().GetBool("apply")
	return apply
}

// CanConfirm says whether Ask can say yes: on --apply or in a terminal.
func (s *Session) CanConfirm() bool { return s.ApplyGiven() || s.terminal }

// Ask says whether to make the change: yes on --apply, else the answer in a terminal, else no.
func (s *Session) Ask(question string) (bool, error) {
	return s.askYesNo(s.prompt(question))
}

func (s *Session) prompt(question string) func() error {
	return func() error {
		fmt.Fprintf(s.cmd.ErrOrStderr(), "%s [y/N] ", question)
		return nil
	}
}

func (s *Session) askYesNo(prompt func() error) (bool, error) {
	if s.ApplyGiven() {
		return true, nil
	}
	if !s.terminal {
		return false, nil
	}
	if err := prompt(); err != nil {
		return false, err
	}
	answer, err := s.line()
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	a := strings.ToLower(answer)
	yes := a == "y" || a == "yes"
	if yes {
		// The flag then says for both ways that the change was confirmed.
		_ = s.cmd.Flags().Set("apply", "true")
	}
	return yes, nil
}

// Confirm is Ask that says on a no that the change was not made: unchanged, or without a terminal how to make it.
func (s *Session) Confirm(question, unchanged string) (bool, error) {
	return s.ConfirmWith(s.prompt(question), unchanged)
}

// ConfirmWith is Confirm with a prompt supplied by the view.
func (s *Session) ConfirmWith(prompt func() error, unchanged string) (bool, error) {
	yes, err := s.askYesNo(prompt)
	switch {
	case yes || err != nil:
	case s.terminal:
		fmt.Fprintln(s.cmd.ErrOrStderr(), unchanged)
	default:
		fmt.Fprintf(s.cmd.ErrOrStderr(), "dry run: %s; pass --apply to make the change\n", unchanged)
	}
	return yes, err
}
