// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package output describes what a command tells a person.
package output

// Part is one item of human-readable output.
type Part interface{ Accept(Visitor) }

// Visitor receives parts in display order.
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

// Action describes what happens to an object.
type Action string

const (
	Add     Action = "add"
	Update  Action = "update"
	Replace Action = "replace"
	Remove  Action = "remove"
	Restart Action = "restart"
)

const (
	File    = "file"
	Folder  = "folder"
	Setting = "setting"
	// Each unnamed field of a List is a member, with only Is when it joins and only Was when it goes.
	List = "list"
)

// Change describes one affected object and its changed fields.
type Change struct {
	Action     Action
	Kind, Name string
	Fields     []Field
	// Loses marks data that nothing in the project can bring back.
	Loses bool
}

// Field records both sides of a change.
type Field struct {
	Name    string
	Was, Is Value
}

// Value holds text only when known. Its zero value means the field is absent.
type Value struct {
	text string
	kind ValueKind
}

// ValueKind distinguishes known, secret, unknown and absent values.
type ValueKind uint8

const (
	Absent ValueKind = iota
	KnownValue
	SecretValue
	UnknownValue
)

func Known(text string) Value   { return Value{text: text, kind: KnownValue} }
func Secret() Value             { return Value{kind: SecretValue} }
func Unknown() Value            { return Value{kind: UnknownValue} }
func (v Value) Kind() ValueKind { return v.kind }
func (v Value) Text() string    { return v.text }

// Message is a sentence. Its severity and destination are independent.
type Message struct {
	Text            string
	Warning, Stderr bool
}

// Question asks for confirmation.
type Question struct{ Text string }

// Result names an action completed on one object.
type Result struct {
	Action     Action
	Kind, Name string
}

// Table lists rows under one header.
type Table struct {
	Header []string
	Rows   [][]string
}

// Next lists instructions in the order to follow.
type Next []Instruction

// Instruction is an action, the command that does it, or both, optionally conditional.
type Instruction struct {
	Command, Action, Condition string
	// Copy is a value to copy. People send their output to others, so it is public, never a secret.
	Copy string
}

func (p Plan) Accept(v Visitor)     { v.Plan(p) }
func (m Message) Accept(v Visitor)  { v.Message(m) }
func (q Question) Accept(v Visitor) { v.Question(q) }
func (r Result) Accept(v Visitor)   { v.Result(r) }
func (t Table) Accept(v Visitor)    { v.Table(t) }
func (n Next) Accept(v Visitor)     { v.Next(n) }

// Show visits the parts in order.
func Show(v Visitor, parts []Part) {
	for _, part := range parts {
		part.Accept(v)
	}
}
