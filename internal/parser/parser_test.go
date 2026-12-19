package parser

import (
	"testing"
)

func TestParseCallArgTypes(t *testing.T) {
	src := `f('hi', 42, -5, +3.14, true, nil, x);`
	p, err := Parse(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(p.Calls))
	}

	call := p.Calls[0]
	if call.Name != "f" {
		t.Fatalf("expected call name 'f', got %q", call.Name)
	}

	want := []string{"str", "int", "int", "float", "bool", "nil", ""}
	if len(call.Args) != len(want) {
		t.Fatalf("expected %d args, got %d", len(want), len(call.Args))
	}
	for i, w := range want {
		if call.Args[i].Type != w {
			t.Errorf("arg[%d]: got type %q, want %q", i, call.Args[i].Type, w)
		}
	}
}

func TestParseMissingSemicolon(t *testing.T) {
	src := "a = 1\nb = 2;"
	p, err := Parse(src)
	if err != nil {
		t.Fatalf("unexpected lexer error: %v", err)
	}
	if len(p.Errors) != 1 {
		t.Fatalf("expected 1 parse error, got %d: %v", len(p.Errors), p.Errors)
	}
	if p.Errors[0].Line != 2 || p.Errors[0].Col != 1 {
		t.Errorf("expected error at 2:1, got %d:%d (%s)", p.Errors[0].Line, p.Errors[0].Col, p.Errors[0].Message)
	}
}

func TestParseScopedVariables(t *testing.T) {
	src := `
		a = 1;
		b = a;
		has_var(b);
		c = |x: str| {
			has_var(x);
		};
		has_var(x);
	`
	p, err := Parse(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 3 {
		t.Fatalf("expected 3 calls, got %d", len(p.Calls))
	}
	if got := p.Calls[0].Args[0].Type; got != "int" {
		t.Errorf("call 0 (b): got %q, want \"int\"", got)
	}
	if got := p.Calls[1].Args[0].Type; got != "str" {
		t.Errorf("call 1 (closure x): got %q, want \"str\"", got)
	}
	if got := p.Calls[2].Args[0].Type; got != "" {
		t.Errorf("call 2 (outer x): got %q, want \"\"", got)
	}
}

func TestParseCallReturnTypeInference(t *testing.T) {
	src := `
		b = bool(1);
		has_var(b);
	`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(p.Calls))
	}
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var arg 0 (b): got %q, want \"bool\"", got)
	}
}

func TestParseDirectCallArgReturnType(t *testing.T) {
	src := `has_var(bool(1));`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	if len(p.Calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(p.Calls))
	}
	// p.Calls[0] is bool(1), p.Calls[1] is has_var(...)
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var arg 0 (bool(1)): got %q, want \"bool\"", got)
	}
}

func TestParseBlockArgType(t *testing.T) {
	src := `
		has_var({bool(1)});
		x = { a = 1; 'hi' };
		has_var(x);
		if (1) { 'Hi!'; };
	`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	// p.Calls[0] = bool(1), p.Calls[1] = has_var({bool(1)}), p.Calls[2] = has_var(x)
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var({bool(1)}): got %q, want \"bool\"", got)
	}
	if got := p.Calls[2].Args[0].Type; got != "str" {
		t.Errorf("has_var(x): got %q, want \"str\"", got)
	}
}

func TestParseParenthesizedAndStrayBrace(t *testing.T) {
	src := `
		has_var((bool(1)));
		has_var({(bool(1))});
	`
	retTypes := func(name string) string {
		if name == "bool" {
			return "bool"
		}
		return ""
	}

	p, err := ParseWithTypes(src, retTypes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(p.Errors) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors)
	}
	// Calls: [0]=bool(1), [1]=has_var, [2]=bool(1), [3]=has_var
	if got := p.Calls[1].Args[0].Type; got != "bool" {
		t.Errorf("has_var((bool(1))): got %q, want \"bool\"", got)
	}
	if got := p.Calls[3].Args[0].Type; got != "bool" {
		t.Errorf("has_var({(bool(1))}): got %q, want \"bool\"", got)
	}
}
