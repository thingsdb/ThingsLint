package lexer

import (
	"fmt"
	"unicode"
)

type Kind int

const (
	EOF Kind = iota
	Illegal

	Ident
	Int
	Float
	String
	Regex
	TemplateStart // opening `
	TemplateText  // literal text chunk inside `...`
	TemplateExpr  // { inside template
	TemplateEnd   // closing `

	// Keywords
	KwIf
	KwElse
	KwReturn
	KwFor
	KwIn
	KwContinue
	KwBreak
	KwTrue
	KwFalse
	KwNil

	// Punctuation / delimiters
	LParen   // (
	RParen   // )
	LBrace   // {
	RBrace   // }
	LBracket // [
	RBracket // ]
	Semi     // ;
	Colon    // :
	Comma    // ,
	Dot      // .
	DotDot   // ..
	Question // ?
	Arrow    // ->
	AnoStart // &{

	// Operators & assignments
	Assign  // =
	PlusEq  // +=
	MinusEq // -=
	MulEq   // *=
	DivEq   // /=
	ModEq   // %=
	AndEq   // &=
	XorEq   // ^=
	OrEq    // |=

	Plus      // +
	Minus     // -
	Star      // *
	Slash     // /
	Percent   // %
	Tilde     // ~
	Bang      // !
	Amp       // &
	Caret     // ^
	Pipe      // |
	Shl       // <<
	Shr       // >>
	Eq        // ==
	NotEq     // !=
	Spaceship // <=>
	LtEq      // <=
	GtEq      // >=
	Lt        // <
	Gt        // >
	And       // &&
	Or        // ||
)

var keywords = map[string]Kind{
	"if":       KwIf,
	"else":     KwElse,
	"return":   KwReturn,
	"for":      KwFor,
	"in":       KwIn,
	"continue": KwContinue,
	"break":    KwBreak,
	"true":     KwTrue,
	"false":    KwFalse,
	"nil":      KwNil,
}

type Token struct {
	Kind    Kind
	Literal string
	Line    int
	Col     int
}

type Lexer struct {
	src  string
	pos  int
	line int
	col  int

	// Template nesting stack: each entry tracks brace depth inside a `{expr}`
	// segment of a template string. When braceDepth hits 0 on '}', we resume
	// scanning template text.
	tmplStack []int
	inTmplTxt bool
	prevKind  Kind
}

func New(src string) *Lexer {
	return &Lexer{
		src:      src,
		line:     1,
		col:      1,
		prevKind: EOF,
	}
}

func Tokenize(src string) ([]Token, error) {
	l := New(src)
	var toks []Token
	for {
		t := l.Next()
		toks = append(toks, t)
		if t.Kind == Illegal {
			return toks, fmt.Errorf("%d:%d: %s", t.Line, t.Col, t.Literal)
		}
		if t.Kind == EOF {
			break
		}
	}
	return toks, nil
}

func (l *Lexer) Next() Token {
	// Inside template literal text mode
	if l.inTmplTxt {
		tok := l.readTemplateText()
		l.prevKind = tok.Kind
		return tok
	}

	l.skipWSAndComments()

	line, col := l.line, l.col
	if l.pos >= len(l.src) {
		return Token{Kind: EOF, Line: line, Col: col}
	}

	c := l.src[l.pos]

	// Closing brace returning from template {expr} to template text
	if c == '}' && len(l.tmplStack) > 0 && l.tmplStack[len(l.tmplStack)-1] == 0 {
		l.tmplStack = l.tmplStack[:len(l.tmplStack)-1]
		l.advance()
		l.inTmplTxt = true
		tok := Token{Kind: RBrace, Literal: "}", Line: line, Col: col}
		l.prevKind = tok.Kind
		return tok
	}

	// Track brace depth while inside a template {expr}
	if len(l.tmplStack) > 0 {
		switch c {
		case '{':
			l.tmplStack[len(l.tmplStack)-1]++
		case '}':
			l.tmplStack[len(l.tmplStack)-1]--
		}
	}

	var tok Token
	switch {
	case isIdentStart(c):
		tok = l.readIdent()
	case c >= '0' && c <= '9':
		tok = l.readNumber()
	case c == '.' && l.peek(1) >= '0' && l.peek(1) <= '9':
		tok = l.readNumber()
	case c == '\'' || c == '"':
		tok = l.readString(c)
	case c == '`':
		l.advance()
		l.inTmplTxt = true
		tok = Token{Kind: TemplateStart, Literal: "`", Line: line, Col: col}
	case c == '/' && l.canStartRegex():
		tok = l.readRegex()
	default:
		tok = l.readPunct()
	}

	l.prevKind = tok.Kind
	return tok
}

func (l *Lexer) advance() byte {
	c := l.src[l.pos]
	l.pos++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *Lexer) peek(offset int) byte {
	idx := l.pos + offset
	if idx >= len(l.src) {
		return 0
	}
	return l.src[idx]
}

func (l *Lexer) skipWSAndComments() {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			l.advance()
			continue
		}
		// // line comment
		if c == '/' && l.peek(1) == '/' {
			l.advance()
			l.advance()
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.advance()
			}
			continue
		}
		// /* block comment */
		if c == '/' && l.peek(1) == '*' {
			l.advance()
			l.advance()
			for l.pos < len(l.src) {
				if l.src[l.pos] == '*' && l.peek(1) == '/' {
					l.advance()
					l.advance()
					break
				}
				l.advance()
			}
			continue
		}
		break
	}
}

func (l *Lexer) readIdent() Token {
	start, line, col := l.pos, l.line, l.col
	for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
		l.advance()
	}
	lit := l.src[start:l.pos]
	if kw, ok := keywords[lit]; ok {
		return Token{Kind: kw, Literal: lit, Line: line, Col: col}
	}
	return Token{Kind: Ident, Literal: lit, Line: line, Col: col}
}

func (l *Lexer) readNumber() Token {
	start, line, col := l.pos, l.line, l.col
	isFloat := false

	if l.src[l.pos] == '0' && l.pos+1 < len(l.src) {
		switch l.peek(1) {
		case 'b', 'B', 'o', 'O', 'x', 'X':
			l.advance()
			l.advance()
			for l.pos < len(l.src) && isHexDigit(l.src[l.pos]) {
				l.advance()
			}
			return Token{Kind: Int, Literal: l.src[start:l.pos], Line: line, Col: col}
		}
	}

	for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
		l.advance()
	}
	if l.pos < len(l.src) && l.src[l.pos] == '.' && l.peek(1) != '.' {
		isFloat = true
		l.advance()
		for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			l.advance()
		}
	}
	if isFloat && l.pos < len(l.src) && l.src[l.pos] == 'e' {
		l.advance()
		if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
			l.advance()
		}
		for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			l.advance()
		}
	}

	kind := Int
	if isFloat {
		kind = Float
	}
	return Token{Kind: kind, Literal: l.src[start:l.pos], Line: line, Col: col}
}

// ThingsDB strings escape quotes by doubling them: 'it”s' or "a""b".
func (l *Lexer) readString(quote byte) Token {
	start, line, col := l.pos, l.line, l.col
	l.advance() // opening quote
	for l.pos < len(l.src) {
		if l.src[l.pos] == quote {
			l.advance()
			// Doubled quote stays inside the string
			if l.pos < len(l.src) && l.src[l.pos] == quote {
				l.advance()
				continue
			}
			return Token{Kind: String, Literal: l.src[start:l.pos], Line: line, Col: col}
		}
		l.advance()
	}
	return Token{Kind: Illegal, Literal: "unterminated string", Line: line, Col: col}
}

func (l *Lexer) readTemplateText() Token {
	start, line, col := l.pos, l.line, l.col
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '`' {
			// Doubled backtick `` is an escaped literal backtick inside a template string.
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '`' {
				l.advance()
				l.advance()
				continue
			}
			if l.pos > start {
				return Token{Kind: TemplateText, Literal: l.src[start:l.pos], Line: line, Col: col}
			}
			l.advance()
			l.inTmplTxt = false
			return Token{Kind: TemplateEnd, Literal: "`", Line: line, Col: col}
		}
		if c == '{' {
			if l.peek(1) == '{' {
				l.advance()
				l.advance()
				continue
			}
			if l.pos > start {
				return Token{Kind: TemplateText, Literal: l.src[start:l.pos], Line: line, Col: col}
			}
			l.advance()
			l.inTmplTxt = false
			l.tmplStack = append(l.tmplStack, 0)
			return Token{Kind: TemplateExpr, Literal: "{", Line: line, Col: col}
		}
		if c == '}' && l.peek(1) == '}' {
			l.advance()
			l.advance()
			continue
		}
		l.advance()
	}
	return Token{Kind: Illegal, Literal: "unterminated template string", Line: line, Col: col}
}

func (l *Lexer) readRegex() Token {
	start, line, col := l.pos, l.line, l.col
	l.advance() // opening '/'
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' && l.pos+1 < len(l.src) {
			l.advance()
			l.advance()
			continue
		}
		if c == '/' {
			l.advance()
			for l.pos < len(l.src) && l.src[l.pos] >= 'a' && l.src[l.pos] <= 'z' {
				l.advance()
			}
			return Token{Kind: Regex, Literal: l.src[start:l.pos], Line: line, Col: col}
		}
		l.advance()
	}
	return Token{Kind: Illegal, Literal: "unterminated regex", Line: line, Col: col}
}

func (l *Lexer) canStartRegex() bool {
	switch l.prevKind {
	case Ident, Int, Float, String, Regex, TemplateEnd,
		KwTrue, KwFalse, KwNil, RParen, RBracket, RBrace:
		return false
	default:
		return true
	}
}

func (l *Lexer) readPunct() Token {
	line, col := l.line, l.col
	c := l.advance()
	next := byte(0)
	if l.pos < len(l.src) {
		next = l.src[l.pos]
	}

	switch c {
	case '(':
		return Token{Kind: LParen, Literal: "(", Line: line, Col: col}
	case ')':
		return Token{Kind: RParen, Literal: ")", Line: line, Col: col}
	case '{':
		return Token{Kind: LBrace, Literal: "{", Line: line, Col: col}
	case '}':
		return Token{Kind: RBrace, Literal: "}", Line: line, Col: col}
	case '[':
		return Token{Kind: LBracket, Literal: "[", Line: line, Col: col}
	case ']':
		return Token{Kind: RBracket, Literal: "]", Line: line, Col: col}
	case ';':
		return Token{Kind: Semi, Literal: ";", Line: line, Col: col}
	case ':':
		return Token{Kind: Colon, Literal: ":", Line: line, Col: col}
	case ',':
		return Token{Kind: Comma, Literal: ",", Line: line, Col: col}
	case '?':
		return Token{Kind: Question, Literal: "?", Line: line, Col: col}
	case '~':
		return Token{Kind: Tilde, Literal: "~", Line: line, Col: col}
	case '.':
		if next == '.' {
			l.advance()
			return Token{Kind: DotDot, Literal: "..", Line: line, Col: col}
		}
		return Token{Kind: Dot, Literal: ".", Line: line, Col: col}
	case '-':
		if next == '>' {
			l.advance()
			return Token{Kind: Arrow, Literal: "->", Line: line, Col: col}
		}
		if next == '=' {
			l.advance()
			return Token{Kind: MinusEq, Literal: "-=", Line: line, Col: col}
		}
		return Token{Kind: Minus, Literal: "-", Line: line, Col: col}
	case '+':
		if next == '=' {
			l.advance()
			return Token{Kind: PlusEq, Literal: "+=", Line: line, Col: col}
		}
		return Token{Kind: Plus, Literal: "+", Line: line, Col: col}
	case '*':
		if next == '=' {
			l.advance()
			return Token{Kind: MulEq, Literal: "*=", Line: line, Col: col}
		}
		return Token{Kind: Star, Literal: "*", Line: line, Col: col}
	case '/':
		if next == '=' {
			l.advance()
			return Token{Kind: DivEq, Literal: "/=", Line: line, Col: col}
		}
		return Token{Kind: Slash, Literal: "/", Line: line, Col: col}
	case '%':
		if next == '=' {
			l.advance()
			return Token{Kind: ModEq, Literal: "%=", Line: line, Col: col}
		}
		return Token{Kind: Percent, Literal: "%", Line: line, Col: col}
	case '=':
		if next == '=' {
			l.advance()
			return Token{Kind: Eq, Literal: "==", Line: line, Col: col}
		}
		return Token{Kind: Assign, Literal: "=", Line: line, Col: col}
	case '!':
		if next == '=' {
			l.advance()
			return Token{Kind: NotEq, Literal: "!=", Line: line, Col: col}
		}
		return Token{Kind: Bang, Literal: "!", Line: line, Col: col}
	case '<':
		if next == '=' {
			l.advance()
			if l.pos < len(l.src) && l.src[l.pos] == '>' {
				l.advance()
				return Token{Kind: Spaceship, Literal: "<=>", Line: line, Col: col}
			}
			return Token{Kind: LtEq, Literal: "<=", Line: line, Col: col}
		}
		if next == '<' {
			l.advance()
			return Token{Kind: Shl, Literal: "<<", Line: line, Col: col}
		}
		return Token{Kind: Lt, Literal: "<", Line: line, Col: col}
	case '>':
		if next == '=' {
			l.advance()
			return Token{Kind: GtEq, Literal: ">=", Line: line, Col: col}
		}
		if next == '>' {
			l.advance()
			return Token{Kind: Shr, Literal: ">>", Line: line, Col: col}
		}
		return Token{Kind: Gt, Literal: ">", Line: line, Col: col}
	case '&':
		if next == '{' {
			l.advance()
			return Token{Kind: AnoStart, Literal: "&{", Line: line, Col: col}
		}
		if next == '&' {
			l.advance()
			return Token{Kind: And, Literal: "&&", Line: line, Col: col}
		}
		if next == '=' {
			l.advance()
			return Token{Kind: AndEq, Literal: "&=", Line: line, Col: col}
		}
		return Token{Kind: Amp, Literal: "&", Line: line, Col: col}
	case '^':
		if next == '=' {
			l.advance()
			return Token{Kind: XorEq, Literal: "^=", Line: line, Col: col}
		}
		return Token{Kind: Caret, Literal: "^", Line: line, Col: col}
	case '|':
		if next == '|' {
			l.advance()
			return Token{Kind: Or, Literal: "||", Line: line, Col: col}
		}
		if next == '=' {
			l.advance()
			return Token{Kind: OrEq, Literal: "|=", Line: line, Col: col}
		}
		return Token{Kind: Pipe, Literal: "|", Line: line, Col: col}
	}

	return Token{Kind: Illegal, Literal: fmt.Sprintf("unexpected character %q", c), Line: line, Col: col}
}

func isIdentStart(c byte) bool {
	return c == '_' || unicode.IsLetter(rune(c))
}

func isIdentPart(c byte) bool {
	return c == '_' || unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c))
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') ||
		(c >= 'a' && c <= 'f') ||
		(c >= 'A' && c <= 'F')
}
