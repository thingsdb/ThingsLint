package parser

import (
	"fmt"

	"github.com/thingsdb/ThingsLint/internal/lexer"
)

type Error struct {
	Line    int
	Col     int
	Message string
}

type CallArg struct {
	Type string // "str", "int", "float", "bool", "nil", or "" for non-literals
}

type Call struct {
	Name     string
	Line     int
	Col      int
	IsMethod bool
	HasBang  bool
	Args     []CallArg
}

func (e Error) String() string {
	return fmt.Sprintf("%d:%d: %s", e.Line, e.Col, e.Message)
}

type Parser struct {
	toks         []lexer.Token
	pos          int
	Errors       []Error
	Calls        []Call
	scopes       []map[string]string
	returnTypeFn func(name string) string
}

func Parse(src string) (*Parser, error) {
	return ParseWithTypes(src, nil)
}

func ParseWithTypes(src string, returnTypeFn func(name string) string) (*Parser, error) {
	toks, err := lexer.Tokenize(src)
	p := &Parser{
		toks:         toks,
		scopes:       []map[string]string{{}}, // root scope
		returnTypeFn: returnTypeFn,
	}
	if err != nil {
		if len(toks) > 0 {
			last := toks[len(toks)-1]
			p.errorf(last.Line, last.Col, "%s", last.Literal)
		}
		return p, err
	}
	p.parseProgram()
	return p, nil
}

func (p *Parser) pushScope() {
	p.scopes = append(p.scopes, map[string]string{})
}

func (p *Parser) popScope() {
	if len(p.scopes) > 1 {
		p.scopes = p.scopes[:len(p.scopes)-1]
	}
}

func (p *Parser) setVar(name, typ string) {
	if typ == "" {
		return
	}
	p.scopes[len(p.scopes)-1][name] = typ
}

func (p *Parser) lookupVar(name string) string {
	for i := len(p.scopes) - 1; i >= 0; i-- {
		if typ, ok := p.scopes[i][name]; ok {
			return typ
		}
	}
	return ""
}

func (p *Parser) peek() lexer.Token {
	if p.pos >= len(p.toks) {
		return lexer.Token{Kind: lexer.EOF}
	}
	return p.toks[p.pos]
}

func (p *Parser) advance() lexer.Token {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *Parser) match(kinds ...lexer.Kind) bool {
	k := p.peek().Kind
	for _, want := range kinds {
		if k == want {
			p.pos++
			return true
		}
	}
	return false
}

func (p *Parser) expect(kind lexer.Kind, msg string) (lexer.Token, bool) {
	t := p.peek()
	if t.Kind == kind {
		p.pos++
		return t, true
	}
	p.errorf(t.Line, t.Col, "%s (got %q)", msg, t.Literal)
	return t, false
}

func (p *Parser) errorf(line, col int, format string, args ...any) {
	p.Errors = append(p.Errors, Error{
		Line:    line,
		Col:     col,
		Message: fmt.Sprintf(format, args...),
	})
}

// parseProgram matches: List(statement, delimiter=Repeat(';', mi=1))
func (p *Parser) parseProgram() {
	for p.peek().Kind != lexer.EOF {
		if p.match(lexer.Semi) {
			continue
		}
		startPos := p.pos
		p.parseStatement()
		if p.peek().Kind == lexer.EOF {
			break
		}
		if !p.match(lexer.Semi) {
			t := p.peek()
			p.errorf(t.Line, t.Col, "missing ';' before %q", t.Literal)
			p.syncStatement()
			if p.peek().Kind == lexer.RBrace {
				p.advance()
			}
		}
		for p.match(lexer.Semi) {
		}
		// Safety net: guarantee forward progress on any malformed input
		if p.pos == startPos {
			p.advance()
		}
	}
}

// syncStatement skips tokens until the next ';', '}', or EOF.
func (p *Parser) syncStatement() {
	for p.peek().Kind != lexer.EOF {
		if p.peek().Kind == lexer.Semi || p.peek().Kind == lexer.RBrace {
			return
		}
		p.advance()
	}
}

func (p *Parser) parseStatement() string {
	switch p.peek().Kind {
	case lexer.KwContinue, lexer.KwBreak:
		p.advance()
		return ""
	case lexer.KwIf:
		p.parseIf()
		return ""
	case lexer.KwReturn:
		p.parseReturn()
		return ""
	case lexer.KwFor:
		p.parseFor()
		return ""
	case lexer.Pipe:
		p.parseClosure()
		return ""
	case lexer.LBrace:
		return p.parseBlock()
	default:
		return p.parseExpr(0)
	}
}

func (p *Parser) parseIf() {
	p.advance() // 'if'
	p.expect(lexer.LParen, "expected '(' after 'if'")
	p.parseExpr(0)
	p.expect(lexer.RParen, "expected ')' after if condition")
	p.parseStatement()
	if p.match(lexer.KwElse) {
		p.parseStatement()
	}
}

func (p *Parser) parseReturn() {
	p.advance() // 'return'
	// return takes 0 to 3 comma-separated expressions
	for i := 0; i < 3; i++ {
		if p.peek().Kind == lexer.Semi || p.peek().Kind == lexer.RBrace || p.peek().Kind == lexer.EOF {
			return
		}
		p.parseExpr(0)
		if !p.match(lexer.Comma) {
			return
		}
	}
}

func (p *Parser) parseFor() {
	p.advance() // 'for'
	p.expect(lexer.LParen, "expected '(' after 'for'")
	p.expect(lexer.Ident, "expected loop variable name")
	for p.match(lexer.Comma) {
		if p.peek().Kind == lexer.KwIn {
			break
		}
		p.expect(lexer.Ident, "expected loop variable name")
	}
	p.expect(lexer.KwIn, "expected 'in' in for loop")
	p.parseExpr(0)
	p.expect(lexer.RParen, "expected ')' after for header")
	p.parseStatement()
}

func (p *Parser) parseClosure() {
	p.advance() // '|'
	p.pushScope()
	defer p.popScope()

	if p.peek().Kind != lexer.Pipe {
		for {
			param, ok := p.expect(lexer.Ident, "expected parameter name")
			if p.match(lexer.Colon) {
				start := p.pos
				p.skipTypeHint()
				if ok && p.pos > start {
					p.setVar(param.Literal, p.joinTokens(start, p.pos))
				}
			}
			if !p.match(lexer.Comma) {
				break
			}
			if p.peek().Kind == lexer.Pipe {
				break
			}
		}
	}
	p.expect(lexer.Pipe, "expected '|' after closure parameters")
	if p.match(lexer.Arrow) {
		p.expect(lexer.LParen, "expected '(' for return type hint")
		p.skipTypeHint()
		p.expect(lexer.RParen, "expected ')' after return type hint")
	}
	p.parseStatement()
}

func (p *Parser) joinTokens(start, end int) string {
	s := ""
	for i := start; i < end; i++ {
		s += p.toks[i].Literal
	}
	return s
}

// skipTypeHint consumes a ThingsDB type hint (single, union, generic, or literal).
func (p *Parser) skipTypeHint() {
	depth := 0
	for p.peek().Kind != lexer.EOF {
		k := p.peek().Kind
		if depth == 0 && (k == lexer.Comma || k == lexer.Pipe || k == lexer.RParen || k == lexer.RBrace || k == lexer.RBracket) {
			return
		}
		switch k {
		case lexer.Lt, lexer.LParen, lexer.LBrace, lexer.LBracket:
			depth++
		case lexer.Gt, lexer.RParen, lexer.RBrace, lexer.RBracket:
			if depth == 0 {
				return
			}
			depth--
		}
		p.advance()
	}
}

func (p *Parser) parseBlock() string {
	p.expect(lexer.LBrace, "expected '{'")
	p.pushScope()
	defer p.popScope()

	lastType := ""
	for p.peek().Kind != lexer.RBrace && p.peek().Kind != lexer.EOF {
		if p.match(lexer.Semi) {
			continue
		}
		lastType = p.parseStatement()

		if p.peek().Kind == lexer.RBrace || p.peek().Kind == lexer.EOF {
			break
		}
		if !p.match(lexer.Semi) {
			t := p.peek()
			p.errorf(t.Line, t.Col, "missing ';' before %q", t.Literal)
			p.syncStatement()
		}
		for p.match(lexer.Semi) {
		}
	}
	p.expect(lexer.RBrace, "expected '}'")
	return lastType
}

// Operator precedence matching LangDef opr0..opr9
func precedence(k lexer.Kind) int {
	switch k {
	case lexer.Question:
		return 1
	case lexer.Or:
		return 2
	case lexer.And:
		return 3
	case lexer.Shl, lexer.Shr:
		return 4
	case lexer.Eq, lexer.NotEq, lexer.Spaceship, lexer.LtEq, lexer.GtEq, lexer.Lt, lexer.Gt:
		return 5
	case lexer.Pipe:
		return 6
	case lexer.Caret:
		return 7
	case lexer.Amp:
		return 8
	case lexer.Plus, lexer.Minus:
		return 9
	case lexer.Star, lexer.Slash, lexer.Percent:
		return 10
	default:
		return 0
	}
}

func isAssign(k lexer.Kind) bool {
	switch k {
	case lexer.Assign, lexer.PlusEq, lexer.MinusEq, lexer.MulEq,
		lexer.DivEq, lexer.ModEq, lexer.AndEq, lexer.XorEq, lexer.OrEq:
		return true
	default:
		return false
	}
}

func (p *Parser) parseExpr(minPrec int) string {
	typ := p.parsePrefix()

	for {
		prec := precedence(p.peek().Kind)
		if prec == 0 || prec < minPrec {
			break
		}
		op := p.advance()
		if op.Kind == lexer.Question {
			p.parseExpr(0)
			p.expect(lexer.Colon, "expected ':' in ternary expression")
			p.parseExpr(prec)
			typ = ""
			continue
		}
		p.parseExpr(prec + 1)
		typ = ""
	}
	return typ
}

func (p *Parser) parsePrefix() string {
	// Prefix unary operators: ~, !, +, -
	for p.match(lexer.Tilde, lexer.Bang, lexer.Plus, lexer.Minus) {
	}
	typ := p.parsePrimary()
	p.parsePostfix()
	return typ
}

func (p *Parser) parsePrimary() string {
	t := p.peek()
	switch t.Kind {
	case lexer.KwTrue, lexer.KwFalse:
		p.advance()
		return "bool"
	case lexer.KwNil:
		p.advance()
		return "nil"
	case lexer.Int:
		p.advance()
		return "int"
	case lexer.Float:
		p.advance()
		return "float"
	case lexer.String:
		p.advance()
		return "str"
	case lexer.Regex:
		p.advance()
		return "regex"
	case lexer.TemplateStart:
		p.parseTemplate()
		return "str"
	case lexer.Ident:
		ident := p.advance()
		if p.peek().Kind == lexer.LParen {
			args, hasBang := p.parseCall()
			p.Calls = append(p.Calls, Call{
				Name:     ident.Literal,
				Line:     ident.Line,
				Col:      ident.Col,
				IsMethod: false,
				HasBang:  hasBang,
				Args:     args,
			})
			if p.returnTypeFn != nil {
				return p.returnTypeFn(ident.Literal)
			}
			return ""
		} else if isAssign(p.peek().Kind) {
			op := p.advance()
			typ := p.parseStatement()
			if op.Kind == lexer.Assign && typ != "" {
				p.setVar(ident.Literal, typ)
			}
			return typ
		} else if p.peek().Kind == lexer.LBrace {
			p.parseThingOrEnum()
			return ident.Literal
		}
		return p.lookupVar(ident.Literal)
	case lexer.AnoStart:
		p.parseThingLiteral()
		return "thing"
	case lexer.LBrace:
		p.parseThingLiteral()
		return "thing"
	case lexer.LBracket:
		p.parseArray()
		return "list"
	case lexer.LParen:
		p.advance()
		typ := p.parseStatement()
		p.expect(lexer.RParen, "expected ')'")
		return typ
	case lexer.Dot, lexer.DotDot:
		p.parseChain()
		return ""
	default:
		p.errorf(t.Line, t.Col, "unexpected token %q", t.Literal)
		if t.Kind != lexer.EOF && t.Kind != lexer.Semi && t.Kind != lexer.RBrace {
			p.advance()
		}
		return ""
	}
}

func (p *Parser) parsePostfix() {
	for {
		switch p.peek().Kind {
		case lexer.LBracket:
			p.parseIndex()
		case lexer.Dot, lexer.DotDot:
			p.parseChain()
		default:
			return
		}
	}
}

func (p *Parser) parseCall() ([]CallArg, bool) {
	var args []CallArg
	p.expect(lexer.LParen, "expected '('")
	if p.peek().Kind != lexer.RParen {
		for {
			typ := p.parseStatement()
			args = append(args, CallArg{Type: typ})

			if !p.match(lexer.Comma) {
				break
			}
			if p.peek().Kind == lexer.RParen {
				break
			}
		}
	}
	p.expect(lexer.RParen, "expected ')'")
	hasBang := p.match(lexer.Bang)
	return args, hasBang
}

func (p *Parser) inferExprType(toks []lexer.Token) string {
	if len(toks) == 1 {
		switch toks[0].Kind {
		case lexer.String:
			return "str"
		case lexer.Int:
			return "int"
		case lexer.Float:
			return "float"
		case lexer.KwTrue, lexer.KwFalse:
			return "bool"
		case lexer.KwNil:
			return "nil"
		case lexer.Ident:
			return p.lookupVar(toks[0].Literal)
		}
	}
	if len(toks) == 2 && (toks[0].Kind == lexer.Minus || toks[0].Kind == lexer.Plus) {
		switch toks[1].Kind {
		case lexer.Int:
			return "int"
		case lexer.Float:
			return "float"
		}
	}
	// Direct function call: e.g. bool(1) or has_var('x')
	if p.returnTypeFn != nil && len(toks) >= 3 &&
		toks[0].Kind == lexer.Ident &&
		toks[1].Kind == lexer.LParen {
		if toks[len(toks)-1].Kind == lexer.RParen ||
			(len(toks) >= 4 && toks[len(toks)-1].Kind == lexer.Bang && toks[len(toks)-2].Kind == lexer.RParen) {
			return p.returnTypeFn(toks[0].Literal)
		}
	}
	return ""
}

func (p *Parser) parseIndex() {
	p.expect(lexer.LBracket, "expected '['")
	// Slice: up to 3 parts separated by ':'
	for i := 0; i < 3; i++ {
		if p.peek().Kind != lexer.Colon && p.peek().Kind != lexer.RBracket {
			p.parseExpr(0)
		}
		if !p.match(lexer.Colon) {
			break
		}
	}
	p.expect(lexer.RBracket, "expected ']'")
	if isAssign(p.peek().Kind) {
		p.advance()
		p.parseStatement()
	}
}

func (p *Parser) parseChain() {
	for p.match(lexer.Dot, lexer.DotDot) {
		ident, ok := p.expect(lexer.Ident, "expected property or method name")
		if p.peek().Kind == lexer.LParen {
			args, hasBang := p.parseCall()
			if ok {
				p.Calls = append(p.Calls, Call{
					Name:     ident.Literal,
					Line:     ident.Line,
					Col:      ident.Col,
					IsMethod: true,
					HasBang:  hasBang,
					Args:     args,
				})
			}
		} else if isAssign(p.peek().Kind) {
			p.advance()
			p.parseStatement()
			return
		}
	}
}

func (p *Parser) parseArray() {
	p.expect(lexer.LBracket, "expected '['")
	if p.peek().Kind != lexer.RBracket {
		for {
			p.parseStatement()
			if !p.match(lexer.Comma) {
				break
			}
			if p.peek().Kind == lexer.RBracket {
				break
			}
		}
	}
	p.expect(lexer.RBracket, "expected ']'")
}

func (p *Parser) parseThingLiteral() {
	p.advance() // '{' or '&{'
	if p.peek().Kind != lexer.RBrace {
		for {
			p.expect(lexer.Ident, "expected key name")
			p.expect(lexer.Colon, "expected ':' after key name")
			if p.peek().Kind != lexer.Comma && p.peek().Kind != lexer.RBrace {
				p.parseStatement()
			}
			if !p.match(lexer.Comma) {
				break
			}
			if p.peek().Kind == lexer.RBrace {
				break
			}
		}
	}
	p.expect(lexer.RBrace, "expected '}'")
}

func (p *Parser) parseThingOrEnum() {
	p.advance() // '{'
	if p.peek().Kind == lexer.RBrace {
		p.advance()
		return
	}
	// Enum closure E{|x| ...}
	if p.peek().Kind == lexer.Pipe {
		p.parseClosure()
		p.expect(lexer.RBrace, "expected '}'")
		return
	}
	// Key: value (thing instance) or single name (enum member)
	p.expect(lexer.Ident, "expected field or enum member name")
	if p.match(lexer.Colon) {
		if p.peek().Kind != lexer.Comma && p.peek().Kind != lexer.RBrace {
			p.parseStatement()
		}
		for p.match(lexer.Comma) {
			if p.peek().Kind == lexer.RBrace {
				break
			}
			p.expect(lexer.Ident, "expected field name")
			p.expect(lexer.Colon, "expected ':' after field name")
			if p.peek().Kind != lexer.Comma && p.peek().Kind != lexer.RBrace {
				p.parseStatement()
			}
		}
	}
	p.expect(lexer.RBrace, "expected '}'")
}

func (p *Parser) parseTemplate() {
	p.advance() // TemplateStart
	for p.peek().Kind != lexer.TemplateEnd && p.peek().Kind != lexer.EOF {
		if p.match(lexer.TemplateText) {
			continue
		}
		if p.match(lexer.TemplateExpr) {
			p.parseStatement()
			p.expect(lexer.RBrace, "expected '}' in template expression")
			continue
		}
		p.advance()
	}
	p.expect(lexer.TemplateEnd, "expected closing '`'")
}
