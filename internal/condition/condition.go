// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package condition has what a line of route.rules says in Lua: whether a connection is one that the
// line is about (Is), or where it goes (Where). It is an expression, or a file that returns one, over words
// for what is known of the connection. One that comes to a word whose value is not known yet says which,
// and is asked again once it is. It keeps nothing from one time to the next, and reaches nothing beside its
// words, the questions that it may ask, and what Lua has for text and numbers.
package condition

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// most is how many steps a condition may take: one that goes round and round is ended, and has failed. mostOfATable is
// how much may be written out in one table of it.
const (
	most         = 100_000
	mostOfATable = 1000
)

// steps is over once it has been asked for so often: the interpreter asks before each of its steps.
type steps struct {
	context.Context
	left int
}

// over is a doorbell that has been rung: the interpreter looks at what Err says then.
var over = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

func (s *steps) Done() <-chan struct{} {
	if s.left--; s.left < 0 {
		return over
	}
	return nil
}

func (s *steps) Err() error { return context.DeadlineExceeded }

// Machine runs conditions, one at a time.
type Machine struct {
	words []string
	asks  []string // the questions (Asks)
	// Fits says what is wrong with a word being set against what is written out, with an operator, in a pattern, or as
	// the key of a table: nil where that may be so.
	Fits func(word string, against any, how How) error
	// Meant is what somebody may have meant who wrote a name that is none, of all there are; "": nobody can say.
	Meant func(name string, there []string) string

	mu    sync.Mutex
	lua   *lua.LState
	env   *lua.LTable // what a condition sees: the words, and lib
	lib   *lua.LTable
	ask   func(word string) (v any, known bool)
	lacks string
	taken int64 // steps, of all that were run

	patterns map[string]*regexp.Regexp // that were read (pattern.go)
}

// How is the way in which a word is set against something.
type How int

const (
	Equal   How = iota // ==, ~=, or by a key of a table
	Compare            // <, <=, >, >=
	Pattern            // find or match
	Within             // find, with the text as it is
)

// Question is the word that ask is asked for what a function says of a text; AsQuestion takes it apart.
func Question(name, of string) string { return name + "\x00" + of }

func AsQuestion(word string) (name, of string, is bool) { return strings.Cut(word, "\x00") }

// Taken is how many steps have been taken by all that were run.
func (m *Machine) Taken() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.taken
}

// Print is the question by which a condition prints a line, for a monitor: it has no answer.
const Print = "print"

// New is a machine for conditions over words.
func New(words ...string) *Machine {
	m := &Machine{words: words, lua: lua.NewState(lua.Options{
		SkipOpenLibs: true, CallStackSize: 64, MinimizeStackMemory: true, RegistrySize: 512, RegistryMaxSize: 64 << 10,
	})}
	for _, open := range []lua.LGFunction{lua.OpenBase, lua.OpenString, lua.OpenTable, lua.OpenMath} {
		m.lua.Push(m.lua.NewFunction(open))
		m.lua.Call(0, 0)
	}
	m.patterned(m.lua.GetGlobal("string").(*lua.LTable)) // which is where a text's own methods are, too
	m.lib, m.env = m.lua.NewTable(), m.lua.NewTable()
	for _, name := range []string{"string", "table", "math", "tostring", "tonumber", "type", "ipairs", "pairs", "next", "select", "unpack"} {
		has := m.lua.GetGlobal(name)
		if t, ok := has.(*lua.LTable); ok { // which one condition could change for the others
			has = m.fixed(t)
		}
		m.lib.RawSetString(name, has)
	}
	sees := m.lua.NewTable()
	sees.RawSetString("__index", m.lua.NewFunction(m.word))
	m.env.Metatable = sees
	m.lib.RawSetString(Print, m.lua.NewFunction(func(l *lua.LState) int {
		of := make([]string, l.GetTop())
		for i := range of {
			of[i] = l.ToStringMeta(l.Get(i + 1)).String()
		}
		m.ask(Question(Print, strings.Join(of, " ")))
		return 0
	}))
	return m
}

// Asks has conditions know functions besides, each of which asks something about a text that is written out in it (Question).
func (m *Machine) Asks(names ...string) {
	for _, name := range names {
		m.asks = append(m.asks, name)
		m.lib.RawSetString(name, m.lua.NewFunction(func(l *lua.LState) int { return m.has(l, Question(name, l.CheckString(1))) }))
	}
}

// fixed is a library as it can be read, less what makes a gigabyte out of a word.
func (m *Machine) fixed(t *lua.LTable) *lua.LTable {
	t.RawSetString("rep", lua.LNil)
	out, sees := m.lua.NewTable(), m.lua.NewTable()
	sees.RawSetString("__index", t)
	sees.RawSetString("__newindex", m.lua.NewFunction(func(l *lua.LState) int { l.RaiseError("%s is as it is", l.CheckString(2)); return 0 }))
	out.Metatable = sees
	return out
}

// word gives a condition what it reads.
func (m *Machine) word(l *lua.LState) int {
	name := l.CheckString(2)
	if v := m.lib.RawGetString(name); v != lua.LNil {
		l.Push(v)
		return 1
	}
	return m.has(l, name)
}

func (m *Machine) has(l *lua.LState, word string) int {
	v, known := m.ask(word)
	if !known {
		m.lacks = word
		l.Error(lua.LTrue, 0)
	}
	switch v := v.(type) {
	case string:
		l.Push(lua.LString(v))
	case int:
		l.Push(lua.LNumber(v))
	case float64:
		l.Push(lua.LNumber(v))
	case bool:
		l.Push(lua.LBool(v))
	default:
		l.Push(lua.LNil)
	}
	return 1
}

// Condition is one that was read.
type Condition struct {
	of *Machine
	fn *lua.LFunction
	// Reads are the words that are in it, and the functions that ask.
	Reads []string
	// Says are the texts that it may come to, as far as they are written out in it, and Texts all there are.
	Says, Texts []string
	// Questions are those that it may ask.
	Questions []string
	// YesNo is whether it may come to a yes or a number, of which Where can make nothing.
	YesNo bool

	tables map[string]*ast.TableExpr // of its own
	wrong  []wrong
}

// wrong is something that never is as it is meant to be.
type wrong struct {
	word string // it is of this one, unless that is a name of the condition's own; "": of none
	line int
	err  error
}

// typed are the quotes that a keyboard may give for Lua's.
var typed = strings.NewReplacer("“", "'", "”", "'", "‘", "'", "’", "'")

// Read reads one: an expression, or statements that return.
func (m *Machine) Read(text string) (*Condition, error) {
	text = typed.Replace(strings.TrimPrefix(text, "\ufeff")) // which editors on Windows begin a file with
	chunk, err := parse.Parse(strings.NewReader("return "+text+"\n"), "")
	if err != nil {
		as, other := parse.Parse(strings.NewReader(text), "")
		if other != nil {
			if strings.Contains(text, "return") {
				err = other
			}
			return nil, amiss(text, err)
		}
		chunk = as
	} else if r := chunk[0].(*ast.ReturnStmt); len(r.Exprs) == 0 {
		return nil, errors.New("there is nothing in it")
	} else if len(r.Exprs) > 1 {
		return nil, errors.New("it is one condition: for two that must both hold say and, not a comma")
	}
	c := &Condition{of: m, tables: map[string]*ast.TableExpr{}}
	read, own, set := c.look(chunk)
	at := func(w wrong) error {
		if strings.Contains(strings.TrimSpace(text), "\n") {
			return fmt.Errorf("line %d: %w", w.line, w.err)
		}
		return w.err
	}
	if i := slices.IndexFunc(c.wrong, func(w wrong) bool { return w.word == "" }); i >= 0 {
		return nil, at(c.wrong[i])
	}
	for _, name := range set {
		if slices.Contains(m.words, name) {
			return nil, fmt.Errorf("%s is given, not set: to compare is ==", name)
		} else if !slices.Contains(own, name) {
			return nil, fmt.Errorf("%s would be kept from one connection to the next: say local %s", name, name)
		}
	}
	for _, name := range read {
		switch {
		case slices.Contains(m.words, name) || slices.Contains(m.asks, name): // its own may be of that: local app = app:gsub(…)
			c.Reads = append(c.Reads, name)
		case slices.Contains(own, name):
		case m.lib.RawGetString(name) != lua.LNil:
		default:
			if m.Meant != nil {
				if meant := m.Meant(name, slices.Concat(m.words, m.asks)); meant != "" {
					return nil, fmt.Errorf("there is no %q here: %s", name, meant)
				}
			}
			are := strings.Join(m.words, ", ")
			if len(m.asks) > 0 {
				are += ", and " + strings.Join(m.asks, "('…'), ") + "('…')"
			}
			return nil, fmt.Errorf("there is no %q here; there are %s", name, are)
		}
	}
	for _, w := range c.wrong {
		if !slices.Contains(own, w.word) {
			return nil, at(w)
		}
	}
	code, err := lua.Compile(chunk, "")
	if err != nil {
		return nil, plain(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c.fn = m.lua.NewFunctionFromProto(code)
	c.fn.Env = m.env
	return c, nil
}

// Is says whether it holds of what ask knows, and the line of it that says so (0: that is not known), or the word that it
// lacks for that.
func (c *Condition) Is(ask func(word string) (v any, known bool)) (is bool, line int, lacks string, err error) {
	line, lacks, err = c.run(ask, func(l *lua.LState, from int) error {
		is = lua.LVAsBool(l.Get(from))
		return nil
	})
	return is, line, lacks, err
}

// Where is what it says of what ask knows: texts, one or several, or none where it has nothing to say. line is as
// that of Is.
func (c *Condition) Where(ask func(word string) (v any, known bool)) (texts []string, line int, lacks string, err error) {
	line, lacks, err = c.run(ask, func(l *lua.LState, from int) error {
		for ; from <= l.GetTop(); from++ {
			v := l.Get(from)
			if t, ok := v.(*lua.LTable); ok {
				for i := 1; i <= t.Len(); i++ {
					text, ok := t.RawGetInt(i).(lua.LString)
					if !ok {
						return fmt.Errorf("the %d. of what it says is %v, which is no name", i, t.RawGetInt(i))
					}
					texts = append(texts, string(text))
				}
			} else if text, ok := v.(lua.LString); ok {
				texts = append(texts, string(text))
			} else if v == lua.LTrue {
				return fmt.Errorf("it says yes, and not where to")
			} else if lua.LVAsBool(v) {
				return fmt.Errorf("it says %v, which is no name", v)
			}
		}
		return nil
	})
	return texts, line, lacks, err
}

// run has use have what it comes to: what is on l from there on.
func (c *Condition) run(ask func(word string) (v any, known bool), use func(l *lua.LState, from int) error) (line int, lacks string, err error) {
	m := c.of
	m.mu.Lock()
	defer m.mu.Unlock()
	left := &steps{context.Background(), most}
	m.ask, m.lacks = ask, ""
	m.lua.SetContext(left)
	base := m.lua.GetTop()
	defer func() {
		m.lua.SetTop(base)
		m.taken += int64(most - left.left)
	}()
	m.lua.Push(c.fn)
	if err := m.lua.PCall(0, lua.MultRet, nil); m.lacks != "" {
		return 0, m.lacks, nil
	} else if left.left < 0 {
		return 0, "", fmt.Errorf("it goes round and round: %d steps, and no end", most)
	} else if err != nil {
		return 0, "", plain(err)
	}
	if top := m.lua.GetTop(); top > base {
		if at, ok := m.lua.Get(top).(lua.LString); ok && strings.HasPrefix(string(at), mark) {
			line, _ = strconv.Atoi(string(at[len(mark):]))
			m.lua.SetTop(top - 1)
		}
	}
	return line, "", use(m.lua, base+1)
}

// mark begins the eop of what a return gives: its line.
const mark = "\x00line "

// amiss says what is wrong with a text that is not Lua.
func amiss(text string, err error) error {
	for _, other := range [][2]string{{"&&", "and"}, {"||", "or"}, {"!=", "~="}} {
		if strings.Contains(text, other[0]) {
			return fmt.Errorf("%s is %s in Lua", other[0], other[1])
		}
	}
	e, ok := err.(*parse.Error)
	switch {
	case !ok:
		return plain(err)
	case elseIf.MatchString(text):
		return errors.New("else if is one word, elseif: with two an end of its own is missing")
	case strings.HasPrefix(e.Message, "unterminated"):
		return fmt.Errorf("a quote is not closed: %s", e.Token)
	case e.Pos.Line == parse.EOF:
		return fmt.Errorf("something is missing at its end")
	}
	return fmt.Errorf("line %d: what is meant by %s?", e.Pos.Line, e.Token)
}

var elseIf = regexp.MustCompile(`\belse\s+if\b`)

// plain is what Lua says of a failure, without where in Go.
func plain(err error) error {
	said := err.Error()
	if e, ok := err.(*lua.ApiError); ok && e.Object != lua.LNil {
		said = e.Object.String()
	}
	said, _, _ = strings.Cut(said, "\n")
	said = strings.TrimSpace(strings.TrimPrefix(said, ":"))
	if at, what, ok := strings.Cut(said, ": "); ok {
		if _, err := strconv.Atoi(at); err == nil {
			said = "line " + at + ": " + what
		}
	}
	if of, key, ok := strings.Cut(said, "attempt to index a non-table object(nil) with key "); ok {
		said = of + "there is nothing (nil) of which " + key + " could be taken"
	}
	return errors.New(said)
}

// look finds the names that chunk reads, those that are its own, and those that it sets, the texts that are in it and what
// it may come to; and has each of its returns say where it stands.
func (c *Condition) look(chunk []ast.Stmt) (read, own, set []string) {
	var ends []*ast.ReturnStmt
	inside := 0 // of functions of its own, whose returns do not end it
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			switch n := v.Interface().(type) {
			case ast.IdentExpr:
				read = append(read, n.Value)
			case ast.StringExpr:
				c.Texts = append(c.Texts, n.Value)
			case ast.FuncCallExpr:
				c.calls(&n)
			case ast.RelationalOpExpr:
				if not, ok := n.Lhs.(*ast.UnaryNotOpExpr); ok {
					if _, is := n.Rhs.(*ast.StringExpr); is {
						c.wrong = append(c.wrong, wrong{"", not.Line(), fmt.Errorf("not is of what is right behind it, and never like a text: say ~=, or not (… %s …)", n.Operator)})
					}
				}
				how := Compare
				if n.Operator == "==" || n.Operator == "~=" {
					how = Equal
				}
				c.against(n.Lhs, n.Rhs, how)
				c.against(n.Rhs, n.Lhs, how)
			case ast.AttrGetExpr:
				of, _ := n.Object.(*ast.TableExpr)
				if named, ok := n.Object.(*ast.IdentExpr); ok {
					of = c.tables[named.Value]
				}
				if of != nil {
					for _, f := range of.Fields {
						c.against(n.Key, f.Key, Equal)
					}
				}
			case ast.TableExpr:
				if len(n.Fields) > mostOfATable {
					c.wrong = append(c.wrong, wrong{"", n.Line(), fmt.Errorf("a table of %d is made anew for each connection: put them in a file, one to a line, and ask list('names.txt')", len(n.Fields))})
				}
			case ast.FuncDefStmt:
				if of, ok := n.Name.Func.(*ast.IdentExpr); ok {
					c.wrong = append(c.wrong, wrong{"", n.Line(), fmt.Errorf("%s would be kept from one connection to the next: say local function %s", of.Value, of.Value)})
				}
			case ast.AssignStmt:
				for _, to := range n.Lhs {
					if to, ok := to.(*ast.IdentExpr); ok {
						set = append(set, to.Value)
					}
				}
			case ast.LocalAssignStmt:
				own = append(own, n.Names...)
				for i, name := range n.Names[:min(len(n.Names), len(n.Exprs))] {
					if t, ok := n.Exprs[i].(*ast.TableExpr); ok {
						c.tables[name] = t
					}
				}
			case ast.ParList:
				own = append(own, n.Names...)
			case ast.NumberForStmt:
				own = append(own, n.Name)
			case ast.GenericForStmt:
				own = append(own, n.Names...)
			case ast.FunctionExpr:
				inside++
				defer func() { inside-- }()
			case ast.ReturnStmt:
				if inside == 0 {
					ends = append(ends, v.Addr().Interface().(*ast.ReturnStmt))
				}
			}
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(chunk))
	for _, s := range ends {
		for _, e := range s.Exprs {
			c.comes(e)
		}
		if n := len(s.Exprs); n > 0 {
			switch s.Exprs[n-1].(type) {
			case *ast.FuncCallExpr, *ast.Comma3Expr:
				continue // it hands on what a function gives, however much that is
			}
		}
		s.Exprs = append(s.Exprs, &ast.StringExpr{Value: mark + strconv.Itoa(s.Line())})
	}
	slices.Sort(read)
	return slices.Compact(read), own, set
}

// calls looks at a call: a question has to have its text written out, and a word may be looked through for one.
func (c *Condition) calls(n *ast.FuncCallExpr) {
	if f, ok := n.Func.(*ast.IdentExpr); ok && slices.Contains(c.of.asks, f.Value) {
		if of, ok := first(n.Args).(*ast.StringExpr); ok && len(n.Args) == 1 {
			c.Questions = append(c.Questions, Question(f.Value, of.Value))
		} else {
			c.wrong = append(c.wrong, wrong{f.Value, n.Line(), fmt.Errorf("%s has to have what it asks about written out: %s('…')", f.Value, f.Value)})
		}
		return
	}
	in, args, name := n.Receiver, n.Args, n.Method
	if f, ok := n.Func.(*ast.AttrGetExpr); ok && len(args) > 0 { // string.find(host, 'x') is host:find('x')
		of, _ := f.Object.(*ast.IdentExpr)
		if key, ok := f.Key.(*ast.StringExpr); ok && of != nil && of.Value == "string" {
			in, args, name = args[0], args[1:], key.Value
		}
	}
	if in == nil || !slices.Contains([]string{"find", "match", "gmatch", "gsub"}, name) {
		return
	}
	how := Pattern
	if name == "find" && len(args) == 3 {
		if _, ok := args[2].(*ast.TrueExpr); ok {
			how = Within
		}
	}
	if p, ok := first(args).(*ast.StringExpr); ok && how == Pattern {
		if _, err := expression(p.Value); err != nil {
			c.wrong = append(c.wrong, wrong{"", n.Line(), err})
		}
	}
	if name == "find" || name == "match" {
		c.against(in, first(args), how)
	}
}

func first(of []ast.Expr) ast.Expr {
	if len(of) == 0 {
		return nil
	}
	return of[0]
}

// against notes what is wrong with word, if it is one, being set against what is written out.
func (c *Condition) against(word, against ast.Expr, how How) {
	w, ok := word.(*ast.IdentExpr)
	if !ok || c.of.Fits == nil || !slices.Contains(c.of.words, w.Value) {
		return
	}
	var is any
	switch a := against.(type) {
	case *ast.StringExpr:
		is = a.Value
	case *ast.NumberExpr:
		n, err := strconv.ParseFloat(a.Value, 64)
		if err != nil {
			return
		}
		is = n
	case *ast.TrueExpr:
		is = true
	case *ast.FalseExpr:
		is = false
	default:
		return
	}
	if err := c.of.Fits(w.Value, is, how); err != nil {
		c.wrong = append(c.wrong, wrong{w.Value, w.Line(), err})
	}
}

// comes notes what e may come to.
func (c *Condition) comes(e ast.Expr) {
	switch e := e.(type) {
	case *ast.StringExpr:
		c.Says = append(c.Says, e.Value)
	case *ast.LogicalOpExpr:
		if e.Operator == "or" { // of an "and" the left is come to where it is no
			c.comes(e.Lhs)
		}
		c.comes(e.Rhs)
	case *ast.TableExpr:
		for _, f := range e.Fields {
			c.comes(f.Value)
		}
	case *ast.TrueExpr, *ast.NumberExpr, *ast.RelationalOpExpr, *ast.UnaryNotOpExpr:
		c.YesNo = true
	}
}
