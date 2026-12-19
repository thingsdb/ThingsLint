package types

import (
	"fmt"
	"strings"
)

type Kind int

const (
	KindNamed  Kind = iota // int, str, any, nil, User, ...
	KindUnion              // (str | nil)
	KindList               // list<T>
	KindSet                // set<T>
	KindDict               // dict<K:V>
	KindThing              // thing<T>
	KindWrap               // wrap<From:To>
	KindInline             // {k: T, ...}
	KindTuple              // [T1, T2, ...]
	KindString             // 'active'
	KindInt                // 1
)

type Type struct {
	Kind   Kind
	Name   string           // for KindNamed, KindString, KindInt
	Elem   *Type            // for KindList, KindSet, KindThing
	Key    *Type            // for KindDict
	Val    *Type            // for KindDict
	From   *Type            // for KindWrap
	To     *Type            // for KindWrap
	Union  []*Type          // for KindUnion
	Tuple  []*Type          // for KindTuple
	Fields map[string]*Type // for KindInline
}

func (t *Type) String() string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case KindNamed, KindString, KindInt:
		return t.Name
	case KindUnion:
		parts := make([]string, len(t.Union))
		for i, u := range t.Union {
			parts[i] = u.String()
		}
		return "(" + strings.Join(parts, " | ") + ")"
	case KindList:
		return "list<" + t.Elem.String() + ">"
	case KindSet:
		return "set<" + t.Elem.String() + ">"
	case KindThing:
		return "thing<" + t.Elem.String() + ">"
	case KindDict:
		return "dict<" + t.Key.String() + ":" + t.Val.String() + ">"
	case KindWrap:
		return "wrap<" + t.From.String() + ":" + t.To.String() + ">"
	case KindTuple:
		parts := make([]string, len(t.Tuple))
		for i, el := range t.Tuple {
			parts[i] = el.String()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case KindInline:
		parts := make([]string, 0, len(t.Fields))
		for k, v := range t.Fields {
			parts = append(parts, k+": "+v.String())
		}
		return "{" + strings.Join(parts, ", ") + "}"
	default:
		return ""
	}
}

// Parse parses a ThingsDB type hint string into a Type AST.
func Parse(src string) (*Type, error) {
	p := &parser{src: src}
	p.skipWS()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("empty type hint")
	}
	t, err := p.parseHint()
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.pos < len(p.src) {
		return nil, fmt.Errorf("unexpected trailing input at %d: %q", p.pos, p.src[p.pos:])
	}
	return t, nil
}

// IsAssignable checks whether a concrete type `got` satisfies `expected`.
func IsAssignable(got, expected *Type) bool {
	if got == nil || expected == nil {
		return true
	}
	if expected.Kind == KindNamed && (expected.Name == "" || expected.Name == "any") {
		return true
	}
	if got.Kind == KindNamed && got.Name == "any" {
		return true
	}

	// Expected is a union: got must match at least one member.
	if expected.Kind == KindUnion {
		for _, member := range expected.Union {
			if IsAssignable(got, member) {
				return true
			}
		}
		return false
	}

	// Got is a union: every member must satisfy expected.
	if got.Kind == KindUnion {
		for _, member := range got.Union {
			if !IsAssignable(member, expected) {
				return false
			}
		}
		return true
	}

	// Generic containers: allow unparameterized container (e.g. `list` -> `list<int>`)
	// because literals like `[]` currently infer as bare `list`.
	if got.Kind == KindNamed {
		switch expected.Kind {
		case KindList:
			return got.Name == "list"
		case KindSet:
			return got.Name == "set"
		case KindDict:
			return got.Name == "dict"
		case KindThing:
			return got.Name == "thing"
		case KindInline:
			return got.Name == "thing"
		case KindTuple:
			return got.Name == "list"
		case KindNamed:
			return got.Name == expected.Name
		}
		return false
	}

	if got.Kind != expected.Kind {
		return false
	}

	switch got.Kind {
	case KindList, KindSet, KindThing:
		return IsAssignable(got.Elem, expected.Elem)
	case KindDict:
		return IsAssignable(got.Key, expected.Key) && IsAssignable(got.Val, expected.Val)
	case KindWrap:
		return IsAssignable(got.From, expected.From) && IsAssignable(got.To, expected.To)
	case KindString, KindInt:
		return got.Name == expected.Name
	case KindTuple:
		if len(got.Tuple) != len(expected.Tuple) {
			return false
		}
		for i := range got.Tuple {
			if !IsAssignable(got.Tuple[i], expected.Tuple[i]) {
				return false
			}
		}
		return true
	case KindInline:
		for k, ev := range expected.Fields {
			gv, ok := got.Fields[k]
			if !ok || !IsAssignable(gv, ev) {
				return false
			}
		}
		return true
	}

	return false
}

// IsCompatible parses both strings and checks IsAssignable.
// Falls back to string equality if either hint cannot be parsed.
func IsCompatible(got, expected string) bool {
	got = strings.TrimSpace(got)
	expected = strings.TrimSpace(expected)
	if expected == "" || expected == "any" || got == expected {
		return true
	}
	gt, errG := Parse(got)
	et, errE := Parse(expected)
	if errG != nil || errE != nil {
		return false
	}
	return IsAssignable(gt, et)
}

type parser struct {
	src string
	pos int
}

func (p *parser) skipWS() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) peek() byte {
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) parseHint() (*Type, error) {
	p.skipWS()
	c := p.peek()
	switch c {
	case '(':
		return p.parseUnion()
	case '{':
		return p.parseInline()
	case '[':
		return p.parseTuple()
	case '\'', '"':
		return p.parseString()
	}
	if (c >= '0' && c <= '9') || c == '-' || c == '+' {
		return p.parseInt()
	}

	name, err := p.parseName()
	if err != nil {
		return nil, err
	}
	p.skipWS()

	// Generic forms: list<T>, set<T>, thing<T>, dict<K:V>, wrap<A:B>
	if p.peek() == '<' {
		p.pos++ // '<'
		p.skipWS()
		switch name {
		case "list", "set", "thing":
			elem, err := p.parseHint()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if p.peek() != '>' {
				return nil, fmt.Errorf("expected '>' at %d", p.pos)
			}
			p.pos++
			kind := KindList
			if name == "set" {
				kind = KindSet
			} else if name == "thing" {
				kind = KindThing
			}
			return &Type{Kind: kind, Elem: elem}, nil

		case "dict":
			key, err := p.parseHint()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if p.peek() != ':' {
				return nil, fmt.Errorf("expected ':' in dict hint at %d", p.pos)
			}
			p.pos++
			val, err := p.parseHint()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if p.peek() != '>' {
				return nil, fmt.Errorf("expected '>' at %d", p.pos)
			}
			p.pos++
			return &Type{Kind: KindDict, Key: key, Val: val}, nil

		case "wrap":
			from, err := p.parseHint()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if p.peek() != ':' {
				return nil, fmt.Errorf("expected ':' in wrap hint at %d", p.pos)
			}
			p.pos++
			to, err := p.parseHint()
			if err != nil {
				return nil, err
			}
			p.skipWS()
			if p.peek() != '>' {
				return nil, fmt.Errorf("expected '>' at %d", p.pos)
			}
			p.pos++
			return &Type{Kind: KindWrap, From: from, To: to}, nil

		default:
			return nil, fmt.Errorf("unknown generic type %q", name)
		}
	}

	return &Type{Kind: KindNamed, Name: name}, nil
}

func (p *parser) parseUnion() (*Type, error) {
	p.pos++ // '('
	var members []*Type
	for {
		p.skipWS()
		m, err := p.parseHint()
		if err != nil {
			return nil, err
		}
		members = append(members, m)
		p.skipWS()
		if p.peek() == '|' {
			p.pos++
			continue
		}
		if p.peek() == ')' {
			p.pos++
			break
		}
		return nil, fmt.Errorf("expected '|' or ')' in union at %d", p.pos)
	}
	return &Type{Kind: KindUnion, Union: members}, nil
}

func (p *parser) parseInline() (*Type, error) {
	p.pos++ // '{'
	fields := map[string]*Type{}
	p.skipWS()
	if p.peek() == '}' {
		p.pos++
		return &Type{Kind: KindInline, Fields: fields}, nil
	}
	for {
		p.skipWS()
		k, err := p.parseName()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.peek() != ':' {
			return nil, fmt.Errorf("expected ':' after field %q at %d", k, p.pos)
		}
		p.pos++
		v, err := p.parseHint()
		if err != nil {
			return nil, err
		}
		fields[k] = v
		p.skipWS()
		if p.peek() == ',' {
			p.pos++
			p.skipWS()
			if p.peek() == '}' {
				p.pos++
				break
			}
			continue
		}
		if p.peek() == '}' {
			p.pos++
			break
		}
		return nil, fmt.Errorf("expected ',' or '}' in inline hint at %d", p.pos)
	}
	return &Type{Kind: KindInline, Fields: fields}, nil
}

func (p *parser) parseTuple() (*Type, error) {
	p.pos++ // '['
	var elems []*Type
	p.skipWS()
	if p.peek() == ']' {
		p.pos++
		return &Type{Kind: KindTuple, Tuple: elems}, nil
	}
	for {
		p.skipWS()
		el, err := p.parseHint()
		if err != nil {
			return nil, err
		}
		elems = append(elems, el)
		p.skipWS()
		if p.peek() == ',' {
			p.pos++
			p.skipWS()
			if p.peek() == ']' {
				p.pos++
				break
			}
			continue
		}
		if p.peek() == ']' {
			p.pos++
			break
		}
		return nil, fmt.Errorf("expected ',' or ']' in tuple hint at %d", p.pos)
	}
	return &Type{Kind: KindTuple, Tuple: elems}, nil
}

func (p *parser) parseString() (*Type, error) {
	quote := p.src[p.pos]
	start := p.pos
	p.pos++
	for p.pos < len(p.src) {
		if p.src[p.pos] == quote {
			p.pos++
			if p.pos < len(p.src) && p.src[p.pos] == quote {
				p.pos++
				continue
			}
			return &Type{Kind: KindString, Name: p.src[start:p.pos]}, nil
		}
		p.pos++
	}
	return nil, fmt.Errorf("unterminated string literal in type hint")
}

func (p *parser) parseInt() (*Type, error) {
	start := p.pos
	if p.peek() == '-' || p.peek() == '+' {
		p.pos++
	}
	for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start || (p.pos == start+1 && (p.src[start] == '-' || p.src[start] == '+')) {
		return nil, fmt.Errorf("expected integer in type hint at %d", start)
	}
	return &Type{Kind: KindInt, Name: p.src[start:p.pos]}, nil
}

func (p *parser) parseName() (string, error) {
	start := p.pos
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if (p.pos == start && !isLetter) || (!isLetter && !isDigit) {
			break
		}
		p.pos++
	}
	if p.pos == start {
		return "", fmt.Errorf("expected type name at %d", start)
	}
	return p.src[start:p.pos], nil
}
