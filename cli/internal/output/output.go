// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package output describes what a command tells a person.
package output

type Part interface{ Accept(Visitor) }

type Visitor interface {
	Plan(Plan)
	Message(Message)
	Question(Question)
	Result(Result)
	Table(Table)
	Next(Next)
}

// Plan lists the changes to one subject in execution order.
type Plan struct {
	Subject string
	Steps   []Step
}

// Step is one numbered operation and the numbers it waits for.
type Step struct {
	Name    string
	Number  int
	After   []int
	Changes []Change
}

type Action string

const (
	Add            Action = "add"
	ChangeExisting Action = "change"
	Replace        Action = "replace"
	Remove         Action = "remove"
	Restart        Action = "restart"
)

type Change struct {
	Action     Action
	Kind, Name string
	Fields     []Field
	Loses      bool
}

type Field struct {
	Name    string
	Was, Is Value
}

// The zero Value means the field is absent.
type Value struct {
	text string
	kind ValueKind
}

type ValueKind uint8

const (
	Absent ValueKind = iota
	Plain
	Hidden
	Pending
)

func Known(text string) Value   { return Value{text: text, kind: Plain} }
func Secret() Value             { return Value{kind: Hidden} }
func Unknown() Value            { return Value{kind: Pending} }
func (v Value) Kind() ValueKind { return v.kind }
func (v Value) Text() string    { return v.text }

type Message struct {
	Text            string
	Warning, Stderr bool
}

type Question struct{ Text string }

type Result struct {
	Action     Action
	Kind, Name string
}

type Table struct {
	Header []string
	Rows   [][]string
}

type Next []Instruction

type Instruction struct {
	Command, Action, Condition string
}

func (p Plan) Accept(v Visitor)     { v.Plan(p) }
func (m Message) Accept(v Visitor)  { v.Message(m) }
func (q Question) Accept(v Visitor) { v.Question(q) }
func (r Result) Accept(v Visitor)   { v.Result(r) }
func (t Table) Accept(v Visitor)    { v.Table(t) }
func (n Next) Accept(v Visitor)     { v.Next(n) }
