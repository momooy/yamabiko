// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package condition

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	lua "github.com/yuin/gopher-lua"
)

// Lua's patterns are done here by Go's regular expressions, in a time that grows as the text does and no faster. By
// the interpreter's own a text is shared out among several * in every way that there is: a name of 190 letters, and a page can
// ask for any, took half a minute, and everything that was to be decided waited for it. What cannot be said so is not there: %b,
// %f, () and, in a pattern, %1.

// classes are Lua's, by the letter behind %; in capitals they are all but those.
var classes = map[byte]string{
	'a': "A-Za-z", 'c': `\x00-\x1f\x7f`, 'd': "0-9", 'l': "a-z", 'p': "!-/:-@\\[-`{-~", 's': `\t-\r `, 'u': "A-Z", 'w': "A-Za-z0-9", 'x': "A-Fa-f0-9", 'z': `\x00`,
}

// expression is pattern p as Go has it.
func expression(p string) (string, error) {
	var out strings.Builder
	out.WriteString("(?s)")
	if strings.HasPrefix(p, "^") {
		out.WriteString(`\A`)
		p = p[1:]
	}
	for p != "" {
		var as string // the next flit of p, what stands for one character, which is taken off it
		var err error
		switch c := p[0]; {
		case p == "$":
			out.WriteString(`\z`)
			return out.String(), nil
		case strings.HasPrefix(p, "()"):
			return "", fmt.Errorf("() in a pattern is not there")
		case c == '(' || c == ')':
			out.WriteByte(c)
			p = p[1:]
			continue
		case c == '[':
			as, p, err = set(p)
		case c == '%':
			as, p, err = class(p)
		case c == '.':
			as, p = ".", p[1:]
		default:
			r, n := utf8.DecodeRuneInString(p)
			as, p = regexp.QuoteMeta(string(r)), p[n:]
		}
		if err != nil {
			return "", err
		}
		out.WriteString(as)
		if p != "" {
			if how, ok := map[byte]string{'*': "*", '+': "+", '-': "*?", '?': "?"}[p[0]]; ok {
				out.WriteString(how)
				p = p[1:]
			}
		}
	}
	return out.String(), nil
}

// class takes a % and what it is about off p.
func class(p string) (as, rest string, err error) {
	if len(p) < 2 {
		return "", "", fmt.Errorf("a pattern ends in %%")
	}
	r, n := utf8.DecodeRuneInString(p[1:])
	c, rest := p[1], p[1+n:]
	switch of, is := classes[c|0x20]; {
	case is && c >= 'a':
		return "[" + of + "]", rest, nil
	case is:
		return "[^" + of + "]", rest, nil
	case c >= '0' && c <= '9' || c == 'b' || c == 'f':
		return "", "", fmt.Errorf("%%%c in a pattern is not there", c)
	}
	return regexp.QuoteMeta(string(r)), rest, nil
}

// set takes a set, [a-z%d_], off p.
func set(p string) (as, rest string, err error) {
	var out strings.Builder
	p = p[1:]
	out.WriteByte('[')
	if strings.HasPrefix(p, "^") {
		out.WriteByte('^')
		p = p[1:]
	}
	for first := true; ; first = false {
		switch {
		case p == "":
			return "", "", fmt.Errorf("a [ in a pattern has no ]")
		case p[0] == ']' && !first:
			return out.String() + "]", p[1:], nil
		case p[0] == '%' && len(p) > 1:
			r, n := utf8.DecodeRuneInString(p[1:])
			if of, is := classes[p[1]]; is {
				out.WriteString(of)
			} else if _, is := classes[p[1]|0x20]; is {
				return "", "", fmt.Errorf("%%%c within [ ] is not there", p[1])
			} else {
				fmt.Fprintf(&out, `\x{%x}`, r)
			}
			p = p[1+n:]
		default:
			r, n := utf8.DecodeRuneInString(p)
			fmt.Fprintf(&out, `\x{%x}`, r)
			if p = p[n:]; len(p) > 1 && p[0] == '-' && p[1] != ']' {
				r, n := utf8.DecodeRuneInString(p[1:])
				fmt.Fprintf(&out, `-\x{%x}`, r)
				p = p[1+n:]
			}
		}
	}
}

const maxPatterns = 1000 // that are kept, for a script may make them up

// compiled is a pattern that was read before, or is now.
func (m *Machine) compiled(p string) (*regexp.Regexp, error) {
	if of := m.patterns[p]; of != nil {
		return of, nil
	}
	as, err := expression(p)
	if err != nil {
		return nil, err
	}
	of, err := regexp.Compile(as)
	if err != nil {
		return nil, fmt.Errorf("the pattern '%s' cannot be read", p)
	}
	if m.patterns == nil || len(m.patterns) >= maxPatterns {
		m.patterns = map[string]*regexp.Regexp{}
	}
	m.patterns[p] = of
	return of, nil
}

// taken is the i-th text that at has of s, where a pattern fits: 0 is all of it, and so is 1 where it takes none apart; "" one
// that it did not come to.
func taken(s string, at []int, i int) string {
	if i == 1 && len(at) == 2 {
		i = 0
	}
	if 2*i+1 >= len(at) || at[2*i] < 0 {
		return ""
	}
	return s[at[2*i]:at[2*i+1]]
}

// push gives l those texts, from the first on, or nil where at is of nothing that fits.
func push(l *lua.LState, s string, at []int) int {
	if at == nil {
		l.Push(lua.LNil)
		return 1
	}
	n := max(len(at)/2-1, 1)
	for i := range n {
		l.Push(lua.LString(taken(s, at, i+1)))
	}
	return n
}

// patterned puts find, match, gmatch and gsub into lib in the place of those that are there.
func (m *Machine) patterned(lib *lua.LTable) {
	of := func(l *lua.LState) *regexp.Regexp {
		is, err := m.compiled(l.CheckString(2))
		if err != nil {
			l.RaiseError("%s", err)
		}
		return is
	}
	// from is where to begin in a text, of the third that was given.
	from := func(l *lua.LState, s string) int {
		at := l.OptInt(3, 1)
		if at < 0 {
			at += len(s) + 1
		}
		return min(max(at-1, 0), len(s))
	}
	for name, does := range map[string]lua.LGFunction{
		"find": func(l *lua.LState) int {
			s := l.CheckString(1)
			start := from(l, s)
			s = s[start:]
			var at []int
			if !l.OptBool(4, false) {
				at = of(l).FindStringSubmatchIndex(s)
			} else if i := strings.Index(s, l.CheckString(2)); i >= 0 {
				at = []int{i, i + len(l.CheckString(2))}
			}
			if at == nil {
				return push(l, s, nil)
			}
			l.Push(lua.LNumber(start + at[0] + 1))
			l.Push(lua.LNumber(start + at[1]))
			if len(at) == 2 {
				return 2
			}
			return 2 + push(l, s, at)
		},
		"match": func(l *lua.LState) int {
			s := l.CheckString(1)
			s = s[from(l, s):]
			return push(l, s, of(l).FindStringSubmatchIndex(s))
		},
		"gmatch": func(l *lua.LState) int {
			s := l.CheckString(1)
			all := append(of(l).FindAllStringSubmatchIndex(s, -1), nil) // the eop, given for as long as it is asked for
			l.Push(l.NewFunction(func(l *lua.LState) int {
				at := all[0]
				if at != nil {
					all = all[1:]
				}
				return push(l, s, at)
			}))
			return 1
		},
		"gsub": func(l *lua.LState) int {
			s, by, most := l.CheckString(1), l.CheckAny(3), l.OptInt(4, -1)
			var out strings.Builder
			last, n := 0, 0
			for _, at := range of(l).FindAllStringSubmatchIndex(s, most) {
				out.WriteString(s[last:at[0]])
				last, n = at[1], n+1
				var is lua.LValue
				switch by := by.(type) {
				case *lua.LTable:
					is = l.GetTable(by, lua.LString(taken(s, at, 1)))
				case *lua.LFunction:
					l.Push(by)
					l.Call(push(l, s, at), 1)
					is = l.Get(-1)
					l.Pop(1)
				default:
					text := l.CheckString(3)
					for i := 0; i < len(text); i++ {
						if text[i] == '%' && i+1 < len(text) {
							if i++; text[i] >= '0' && text[i] <= '9' {
								out.WriteString(taken(s, at, int(text[i]-'0')))
								continue
							}
						}
						out.WriteByte(text[i])
					}
					continue
				}
				if lua.LVAsBool(is) {
					out.WriteString(is.String())
				} else {
					out.WriteString(taken(s, at, 0))
				}
			}
			out.WriteString(s[last:])
			l.Push(lua.LString(out.String()))
			l.Push(lua.LNumber(n))
			return 2
		},
	} {
		lib.RawSetString(name, m.lua.NewFunction(does))
	}
}
