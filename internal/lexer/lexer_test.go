package lexer

import (
	"testing"
)

func TestTokenizeTemplates(t *testing.T) {
	src := "`hello {{world}} {x + 1} end`"
	toks, err := Tokenize(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []struct {
		kind Kind
		lit  string
	}{
		{TemplateStart, "`"},
		{TemplateText, "hello {{world}} "},
		{TemplateExpr, "{"},
		{Ident, "x"},
		{Plus, "+"},
		{Int, "1"},
		{RBrace, "}"},
		{TemplateText, " end"},
		{TemplateEnd, "`"},
		{EOF, ""},
	}

	assertTokens(t, toks, want)
}

func TestTokenizeDoubledQuoteStrings(t *testing.T) {
	src := `'it''s' "a""b"`
	toks, err := Tokenize(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []struct {
		kind Kind
		lit  string
	}{
		{String, `'it''s'`},
		{String, `"a""b"`},
		{EOF, ""},
	}

	assertTokens(t, toks, want)
}

func TestTokenizeRegexVsDivision(t *testing.T) {
	src := `r = /foo\/bar/i; x = a / b;`
	toks, err := Tokenize(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []struct {
		kind Kind
		lit  string
	}{
		{Ident, "r"},
		{Assign, "="},
		{Regex, `/foo\/bar/i`},
		{Semi, ";"},
		{Ident, "x"},
		{Assign, "="},
		{Ident, "a"},
		{Slash, "/"},
		{Ident, "b"},
		{Semi, ";"},
		{EOF, ""},
	}

	assertTokens(t, toks, want)
}

func TestTokenizeOperators(t *testing.T) {
	src := `a <=> b; x..y(); &{k: 1}; |x: int| -> (str) x;`
	toks, err := Tokenize(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []struct {
		kind Kind
		lit  string
	}{
		{Ident, "a"},
		{Spaceship, "<=>"},
		{Ident, "b"},
		{Semi, ";"},
		{Ident, "x"},
		{DotDot, ".."},
		{Ident, "y"},
		{LParen, "("},
		{RParen, ")"},
		{Semi, ";"},
		{AnoStart, "&{"},
		{Ident, "k"},
		{Colon, ":"},
		{Int, "1"},
		{RBrace, "}"},
		{Semi, ";"},
		{Pipe, "|"},
		{Ident, "x"},
		{Colon, ":"},
		{Ident, "int"},
		{Pipe, "|"},
		{Arrow, "->"},
		{LParen, "("},
		{Ident, "str"},
		{RParen, ")"},
		{Ident, "x"},
		{Semi, ";"},
		{EOF, ""},
	}

	assertTokens(t, toks, want)
}

func assertTokens(t *testing.T, got []Token, want []struct {
	kind Kind
	lit  string
}) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("token count mismatch: got %d, want %d\ngot: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Kind != want[i].kind || got[i].Literal != want[i].lit {
			t.Errorf("token[%d]: got (%v, %q), want (%v, %q)",
				i, got[i].Kind, got[i].Literal, want[i].kind, want[i].lit)
		}
	}
}
