package parser

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
)

// parseProgram matches: List(statement, delimiter=Repeat(';', mi=1))
func (p *Parser) parseProgram() {
	var lastTok lexer.Token
	lastType := ""
	hasStmt := false

	for p.peek().Kind != lexer.EOF {
		if p.match(lexer.Semi) {
			continue
		}
		startPos := p.pos
		lastTok = p.peek()
		lastType = p.parseStatement()
		hasStmt = true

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
		if p.pos == startPos {
			p.advance()
		}
	}

	if hasStmt && len(p.returnStack) > 0 && p.returnStack[0] != "" && lastType != "" && !strings.HasPrefix(lastType, "closure(") {
		p.ReturnChecks = append(p.ReturnChecks, ReturnCheck{
			Line:     lastTok.Line,
			Col:      lastTok.Col,
			Got:      lastType,
			Expected: p.returnStack[0],
		})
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
	case lexer.Pipe, lexer.Or:
		defaults := p.closureDefaults
		p.closureDefaults = nil // consume so nested closures don't inherit them
		typ, _, _, _ := p.parseClosureWithDefaults(defaults)
		return typ
	default:
		return p.parseExpr(0)
	}
}

func (p *Parser) parseIf() {
	p.advance() // 'if'
	p.expect(lexer.LParen, "expected '(' after 'if'")
	guard, hasGuard := p.peekTypeGuard()
	p.parseExpr(0)
	p.expect(lexer.RParen, "expected ')' after if condition")

	var orig string
	if hasGuard {
		orig = p.lookupVarOrPath(guard.varName)
	}
	// then branch
	if hasGuard && orig != "" {
		narrowed := orig
		if guard.negated {
			if guard.exactMatch {
				narrowed = stripFromUnion(orig, guard.stripTypes)
			}
		} else {
			narrowed = joinUnion(guard.stripTypes)
		}
		p.setVar(guard.varName, narrowed)
		p.parseStatement()
		// Only restore orig if the branch didn't reassign guard.varName.
		if p.lookupVarOrPath(guard.varName) == narrowed {
			p.setVar(guard.varName, orig)
		}
	} else {
		p.parseStatement()
	}

	// else branch
	if p.match(lexer.KwElse) {
		if hasGuard && orig != "" {
			narrowed := orig
			if guard.negated {
				narrowed = joinUnion(guard.stripTypes)
			} else if guard.exactMatch {
				narrowed = stripFromUnion(orig, guard.stripTypes)
			}
			p.setVar(guard.varName, narrowed)
			p.parseStatement()
			if p.lookupVarOrPath(guard.varName) == narrowed {
				p.setVar(guard.varName, orig)
			}
		} else {
			p.parseStatement()
		}
	}
}

func (p *Parser) parseReturn() {
	kw := p.advance() // 'return'
	expected := ""
	if len(p.returnStack) > 0 {
		expected = p.returnStack[len(p.returnStack)-1]
	}

	if p.peek().Kind == lexer.Semi || p.peek().Kind == lexer.RBrace || p.peek().Kind == lexer.EOF {
		if expected != "" {
			p.ReturnChecks = append(p.ReturnChecks, ReturnCheck{
				Line:     kw.Line,
				Col:      kw.Col,
				Got:      "nil",
				Expected: expected,
			})
		}
		return
	}

	// return takes 0 to 3 comma-separated expressions
	for i := 0; i < 3; i++ {
		startTok := p.peek()
		got := p.parseExpr(0)
		if i == 0 && expected != "" && got != "" {
			p.ReturnChecks = append(p.ReturnChecks, ReturnCheck{
				Line:     startTok.Line,
				Col:      startTok.Col,
				Got:      got,
				Expected: expected,
			})
		}
		if !p.match(lexer.Comma) {
			return
		}
	}
}

func (p *Parser) parseFor() {
	p.expect(lexer.KwFor, "expected 'for'")
	p.expect(lexer.LParen, "expected '('")

	var vars []string
	for p.peek().Kind == lexer.Ident {
		vars = append(vars, p.advance().Literal)
		if !p.match(lexer.Comma) {
			break
		}
	}

	p.expect(lexer.KwIn, "expected 'in'")
	iterType := p.parseExpr(0)
	p.expect(lexer.RParen, "expected ')'")

	p.pushScope()
	if first, second, ok := IterTypes(iterType); ok {
		if len(vars) >= 1 {
			p.setVar(vars[0], first)
		}
		if len(vars) >= 2 {
			p.setVar(vars[1], second)
		}
		for _, v := range vars[min(2, len(vars)):] {
			p.setVar(v, "any")
		}
	} else {
		for _, v := range vars {
			p.setVar(v, "any")
		}
	}
	p.parseBlock()
	p.popScope()
}

func (p *Parser) parseBlock() string {
	p.expect(lexer.LBrace, "expected '{'")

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

func (p *Parser) parseClosure() string {
	typ, _, _, _ := p.parseClosureWithDefaults(nil)
	return typ
}

// ParseClosureFromTokens parses a closure literal starting at toks[0] and
func ParseClosureFromTokens(toks []lexer.Token) (sig string, arity int, ret string, consumed int) {
	p := &Parser{toks: toks}
	sig, arity, ret, _ = p.parseClosureWithDefaults(nil)
	return sig, arity, ret, p.pos
}
func (p *Parser) parseClosureWithDefaults(defaults []string) (string, int, string, []ClosureParam) {
	p.pushScope()
	defer p.popScope()

	var paramTypes []string
	var closureParams []ClosureParam
	if p.match(lexer.Or) {
		// empty parameter list: ||
	} else {
		p.advance() // '|'
		paramIdx := 0
		if p.peek().Kind != lexer.Pipe {
			for {
				param, ok := p.expect(lexer.Ident, "expected parameter name")
				pt := "any"
				explicitType := ""
				hasExplicitType := false

				if p.match(lexer.Colon) {
					start := p.pos
					p.skipTypeHint(false)
					if ok && p.pos > start {
						pt = strings.TrimSpace(p.joinTokens(start, p.pos))
						explicitType = pt
						hasExplicitType = true
					}
				} else if ok && paramIdx < len(defaults) && defaults[paramIdx] != "" {
					pt = defaults[paramIdx]
				} else if ok {
					if prev := p.lookupVar(param.Literal); prev != "" && prev != "nil" {
						pt = prev
					}
				}
				if ok {
					p.setVar(param.Literal, pt)
					closureParams = append(closureParams, ClosureParam{
						Name:            param.Literal,
						TypeExpr:        explicitType,
						HasExplicitType: hasExplicitType,
						Line:            param.Line,
						Col:             param.Col,
					})
				}
				paramTypes = append(paramTypes, pt)
				paramIdx++
				if !p.match(lexer.Comma) || p.peek().Kind == lexer.Pipe {
					break
				}
			}
		}
		p.expect(lexer.Pipe, "expected '|' after closure parameters")
	}

	retHint := ""
	if p.match(lexer.Arrow) {
		p.expect(lexer.LParen, "expected '(' for return type hint")
		start := p.pos
		p.skipTypeHint(true)
		if p.pos > start {
			retHint = "(" + p.joinTokens(start, p.pos) + ")"
		}
		p.expect(lexer.RParen, "expected ')' after return type hint")
	}

	p.returnStack = append(p.returnStack, retHint)
	bodyTok := p.peek()
	bodyType := p.parseStatement()
	p.returnStack = p.returnStack[:len(p.returnStack)-1]

	if retHint != "" && bodyType != "" {
		p.ReturnChecks = append(p.ReturnChecks, ReturnCheck{
			Line:     bodyTok.Line,
			Col:      bodyTok.Col,
			Got:      bodyType,
			Expected: retHint,
		})
	}

	ret := retHint
	if ret == "" {
		ret = "(any)"
	}

	closureRet := retHint
	if closureRet == "" {
		closureRet = bodyType
	}
	closureRet = unwrapSingleType(closureRet)
	return fmt.Sprintf("closure(%s)->%s", strings.Join(paramTypes, ","), ret), len(paramTypes), closureRet, closureParams
}

// skipTypeHint consumes a ThingsDB type hint.
// When allowPipe is true (e.g. inside `-> (...)`), `|` is treated as a union operator.
func (p *Parser) skipTypeHint(allowPipe bool) {
	depth := 0
	for p.peek().Kind != lexer.EOF {
		k := p.peek().Kind
		if depth == 0 && (k == lexer.Comma || (!allowPipe && k == lexer.Pipe) || k == lexer.RParen || k == lexer.RBrace || k == lexer.RBracket) {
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

func (p *Parser) IsCompatible(got, expected string) bool {
	return IsCompatibleWithTypes(got, expected, p.isCustomTypeFn)
}
