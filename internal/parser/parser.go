package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
)

type Error struct {
	Line    int
	Col     int
	Message string
}

type CallArg struct {
	Type    string
	Literal string
}

type Call struct {
	Name        string
	VarType     string
	Line        int
	Col         int
	IsMethod    bool
	Receiver    string
	HasBang     bool
	Args        []CallArg
	FirstStrArg string
	InFuture    bool // true when inside a future(|| { ... }) callback
	IsChained   bool // true when called on a property/chain like .users.push() or t.arr.push()
}

type ReturnCheck struct {
	Line     int
	Col      int
	Got      string
	Expected string
}

type PropAccess struct {
	Receiver string
	Name     string
	Line     int
	Col      int
	IsAssign bool
}

type TypeInstKey struct {
	Name string
	Line int
	Col  int
}

type TypeInst struct {
	Name string
	Line int
	Col  int
	Keys []TypeInstKey
}

type BinOp struct {
	Op    string
	Left  string // inferred type of left operand (e.g. "int", "str", "any")
	Right string // inferred type of right operand
	Line  int
	Col   int
}

type UnknownVar struct {
	Name string
	Line int
	Col  int
}

func (e Error) String() string {
	return fmt.Sprintf("%d:%d: %s", e.Line, e.Col, e.Message)
}

type Parser struct {
	toks               []lexer.Token
	pos                int
	Errors             []Error
	Calls              []Call
	Props              []PropAccess
	BinOps             []BinOp
	TypeInsts          []TypeInst
	ReturnChecks       []ReturnCheck
	UnknownVars        []UnknownVar
	scopes             []map[string]string
	returnStack        []string
	returnTypeFn       func(name string) string
	methodReturnTypeFn func(recv, name string) string
	propTypeFn         func(recv, prop string) string
	rootType           string
	inFuture           int
	closureDefaults    []string
	modules            map[string]bool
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

func ParseWithMethodTypes(
	src string,
	returnTypeFn func(name string) string,
	methodReturnTypeFn func(recv, name string) string,
) (*Parser, error) {
	toks, err := lexer.Tokenize(src)
	p := &Parser{
		toks:               toks,
		scopes:             []map[string]string{{}},
		returnTypeFn:       returnTypeFn,
		methodReturnTypeFn: methodReturnTypeFn,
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

type Options struct {
	ReturnTypeFn       func(name string) string
	MethodReturnTypeFn func(recv, name string) string
	PropTypeFn         func(recv, prop string) string
	ExpectedReturn     string
	InitialVars        map[string]string
	Modules            map[string]bool
	RootType           string
	ClosureDefaults    []string
}

func ParseWithOptions(src string, opts Options) (*Parser, error) {
	toks, err := lexer.Tokenize(src)
	p := &Parser{
		toks:               toks,
		scopes:             []map[string]string{{}},
		returnTypeFn:       opts.ReturnTypeFn,
		methodReturnTypeFn: opts.MethodReturnTypeFn,
		propTypeFn:         opts.PropTypeFn,
		rootType:           opts.RootType,
		closureDefaults:    opts.ClosureDefaults,
		modules:            opts.Modules,
	}
	for name, typ := range opts.InitialVars {
		p.setVar(name, typ)
	}
	if opts.ExpectedReturn != "" {
		p.returnStack = []string{opts.ExpectedReturn}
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
	case lexer.Pipe, lexer.Or:
		defaults := p.closureDefaults
		p.closureDefaults = nil // consume so nested closures don't inherit them
		return p.parseClosureWithDefaults(defaults)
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
	}
	p.parseBlock()
	p.popScope()
}

func (p *Parser) parseClosure() string {
	return p.parseClosureWithDefaults(nil)
}

func (p *Parser) parseClosureWithDefaults(defaults []string) string {
	p.pushScope()
	defer p.popScope()

	var paramTypes []string
	if p.match(lexer.Or) {
		// empty parameter list: ||
	} else {
		p.advance() // '|'
		paramIdx := 0
		if p.peek().Kind != lexer.Pipe {
			for {
				param, ok := p.expect(lexer.Ident, "expected parameter name")
				pt := "any"
				if p.match(lexer.Colon) {
					start := p.pos
					p.skipTypeHint(false)
					if ok && p.pos > start {
						pt = p.joinTokens(start, p.pos)
					}
				} else if ok && paramIdx < len(defaults) && defaults[paramIdx] != "" {
					pt = defaults[paramIdx]
				} else if ok && p.lookupVar(param.Literal) != "" {
					// Don't shadow an existing type (e.g. InitialVars["this"]) with "any".
					pt = p.lookupVar(param.Literal)
				}
				if ok {
					p.setVar(param.Literal, pt)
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
	return fmt.Sprintf("closure(%s)->%s", strings.Join(paramTypes, ","), ret)
}

func (p *Parser) joinTokens(start, end int) string {
	s := ""
	for i := start; i < end; i++ {
		s += p.toks[i].Literal
	}
	return s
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
			thenType := p.parseExpr(0)
			p.expect(lexer.Colon, "expected ':' in ternary expression")
			elseType := p.parseExpr(prec)
			if thenType != "" && thenType == elseType {
				typ = thenType
			} else {
				typ = ""
			}
			continue
		}
		rhsType := p.parseExpr(prec + 1)
		p.BinOps = append(p.BinOps, BinOp{
			Op:    op.Literal,
			Left:  typ,
			Right: rhsType,
			Line:  op.Line,
			Col:   op.Col,
		})
		typ = inferBinaryType(op.Kind, typ, rhsType)
	}
	return typ
}

func inferBinaryType(op lexer.Kind, lhs, rhs string) string {
	isSet := func(t string) bool {
		base, _ := SplitGeneric(t)
		return base == "set"
	}
	isNum := func(t string) bool {
		return t == "int" || t == "float"
	}

	switch op {
	case lexer.Eq, lexer.NotEq, lexer.LtEq, lexer.GtEq, lexer.Lt, lexer.Gt,
		lexer.And, lexer.Or:
		return "bool"
	case lexer.Spaceship:
		return "int"
	case lexer.Shl, lexer.Shr:
		if lhs == "int" && rhs == "int" {
			return "int"
		}
		return ""
	case lexer.Amp, lexer.Caret, lexer.Pipe:
		if lhs == "int" && rhs == "int" {
			return "int"
		}
		if isSet(lhs) && isSet(rhs) {
			if lhs == rhs {
				return lhs
			}
			return "set"
		}
		return ""
	case lexer.Plus:
		if lhs == "str" && rhs == "str" {
			return "str"
		}
		if lhs == "bytes" && rhs == "bytes" {
			return "bytes"
		}
		if lhs == "int" && rhs == "int" {
			return "int"
		}
		if isNum(lhs) && isNum(rhs) {
			return "float"
		}
		return ""
	case lexer.Minus:
		if lhs == "int" && rhs == "int" {
			return "int"
		}
		if isNum(lhs) && isNum(rhs) {
			return "float"
		}
		if isSet(lhs) && isSet(rhs) {
			return lhs
		}
		return ""
	case lexer.Star:
		if lhs == "int" && rhs == "int" {
			return "int"
		}
		if isNum(lhs) && isNum(rhs) {
			return "float"
		}
		if (lhs == "str" && rhs == "int") || (lhs == "int" && rhs == "str") {
			return "str"
		}
		return ""
	case lexer.Percent:
		if lhs == "int" && rhs == "int" {
			return "int"
		}
		if isNum(lhs) && isNum(rhs) {
			return "float"
		}
		return ""
	case lexer.Slash:
		if isNum(lhs) && isNum(rhs) {
			return "float"
		}
		return ""
	default:
		return ""
	}
}

func (p *Parser) parsePrefix() string {
	for p.match(lexer.Tilde, lexer.Bang, lexer.Plus, lexer.Minus) {
	}
	typ := p.parsePrimary()
	return p.parsePostfix(typ)
}

func (p *Parser) parseIdent() string {
	ident := p.advance()

	if p.peek().Kind == lexer.LParen {
		if ident.Literal == "future" {
			p.inFuture++
		}
		args, hasBang := p.parseCall(nil)
		if ident.Literal == "future" {
			p.inFuture--
		}
		p.Calls = append(p.Calls, Call{
			Name:     ident.Literal,
			VarType:  p.lookupVar(ident.Literal),
			Line:     ident.Line,
			Col:      ident.Col,
			IsMethod: false,
			HasBang:  hasBang,
			Args:     args,
			InFuture: p.inFuture > 0,
		})
		if p.returnTypeFn != nil {
			return p.returnTypeFn(ident.Literal)
		}
		return ""
	}
	if isAssign(p.peek().Kind) {
		op := p.advance()
		typ := p.parseStatement()
		if op.Kind == lexer.Assign && typ != "" {
			p.setVar(ident.Literal, typ)
		}
		return typ
	}
	if p.peek().Kind == lexer.LBrace {
		keys := p.parseThingOrEnum()
		p.TypeInsts = append(p.TypeInsts, TypeInst{
			Name: ident.Literal,
			Line: ident.Line,
			Col:  ident.Col,
			Keys: keys,
		})
		return ident.Literal
	}
	if typ := p.lookupVar(ident.Literal); typ != "" {
		return typ
	}
	if p.modules[ident.Literal] {
		return "module:" + ident.Literal
	}
	p.UnknownVars = append(p.UnknownVars, UnknownVar{
		Name: ident.Literal,
		Line: ident.Line,
		Col:  ident.Col,
	})
	return ""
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
		return p.parseIdent()
	case lexer.AnoStart:
		p.parseThingLiteral()
		return "thing"
	case lexer.LBrace:
		// Empty {} or { key: value } is a thing/dict literal, not a block.
		if p.peekNext().Kind == lexer.RBrace ||
			((p.peekNext().Kind == lexer.Ident || p.peekNext().Kind == lexer.String) &&
				p.peekAt(2).Kind == lexer.Colon) {
			p.parseThingLiteral()
			return "thing"
		}
		return p.parseBlock()
	case lexer.LBracket:
		return p.parseArray()
	case lexer.LParen:
		p.advance()
		typ := p.parseStatement()
		p.expect(lexer.RParen, "expected ')'")
		return typ
	case lexer.Dot, lexer.DotDot:
		recv := p.lookupVar("this")
		if recv == "" {
			recv = p.rootType
		}
		return p.parseChain(recv, true)
	case lexer.Pipe, lexer.Or:
		return p.parseClosure()
	default:
		p.errorf(t.Line, t.Col, "unexpected token %q", t.Literal)
		if t.Kind != lexer.EOF && t.Kind != lexer.Semi && t.Kind != lexer.RBrace {
			p.advance()
		}
		return ""
	}
}

func (p *Parser) parsePostfix(recv string) string {
	for {
		switch p.peek().Kind {
		case lexer.LBracket:
			isSlice, idx := p.parseIndex()
			if isSlice {
				// Slicing keeps the collection type (e.g. list<User>[0:2] -> list<User>)
				continue
			}
			recv = indexElemType(recv, idx)
		case lexer.Dot, lexer.DotDot:
			recv = p.parseChain(recv, false)
		default:
			return recv
		}
	}
}

func indexElemType(recv string, idx int) string {
	recv = strings.TrimSpace(recv)
	// Unwrap outer parentheses, e.g. "([str, int])" -> "[str, int]"
	for strings.HasPrefix(recv, "(") && strings.HasSuffix(recv, ")") {
		recv = strings.TrimSpace(recv[1 : len(recv)-1])
	}
	// Tuple types, e.g. "[str, int]"
	if strings.HasPrefix(recv, "[") && strings.HasSuffix(recv, "]") {
		if idx < 0 {
			return "any"
		}
		inner := strings.TrimSpace(recv[1 : len(recv)-1])
		parts := SplitOnTopLevel(inner, ',')
		if idx < len(parts) {
			return strings.TrimSpace(parts[idx])
		}
		return "any"
	}
	base, args := SplitGeneric(recv)
	switch base {
	case "list":
		if len(args) == 1 {
			return args[0]
		}
	case "dict":
		if len(args) == 2 {
			return args[1]
		}
	}
	return ""
}

func (p *Parser) peekAt(offset int) lexer.Token {
	if p.pos+offset >= len(p.toks) {
		return lexer.Token{Kind: lexer.EOF}
	}
	return p.toks[p.pos+offset]
}

func (p *Parser) peekNext() lexer.Token {
	if p.pos+1 >= len(p.toks) {
		return lexer.Token{Kind: lexer.EOF}
	}
	return p.toks[p.pos+1]
}

func (p *Parser) parseCall(inferredParams []string) ([]CallArg, bool) {
	var args []CallArg
	p.expect(lexer.LParen, "expected '('")
	if p.peek().Kind != lexer.RParen {
		for {
			var lit string
			if p.peek().Kind == lexer.String {
				next := p.peekAt(1).Kind
				if next == lexer.RParen || next == lexer.Comma {
					lit = strings.Trim(p.peek().Literal, `'"`)
				}
			}
			var typ string
			if len(args) == 0 && len(inferredParams) > 0 && (p.peek().Kind == lexer.Pipe || p.peek().Kind == lexer.Or) {
				typ = p.parseClosureWithDefaults(inferredParams)
			} else {
				typ = p.parseStatement()
			}
			args = append(args, CallArg{Type: typ, Literal: lit})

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

func (p *Parser) parseIndex() (isSlice bool, idx int) {
	isSlice = false
	idx = -1

	p.expect(lexer.LBracket, "expected '['")

	// Fast path: single integer literal index like [0]
	if p.peek().Kind == lexer.Int && p.peekAt(1).Kind == lexer.RBracket {
		tok := p.advance() // consume int
		p.advance()        // consume ']'
		if n, err := strconv.Atoi(tok.Literal); err == nil {
			idx = n
		}
	} else {
		// Slice: up to 3 parts separated by ':'
		for i := 0; i < 3; i++ {
			if p.peek().Kind != lexer.Colon && p.peek().Kind != lexer.RBracket {
				p.parseExpr(0)
			}
			if !p.match(lexer.Colon) {
				break
			}
			isSlice = true
		}
		p.expect(lexer.RBracket, "expected ']'")
	}

	if isAssign(p.peek().Kind) {
		p.advance()
		p.parseStatement()
	}
	return isSlice, idx
}

func (p *Parser) parseChain(recv string, isChained bool) string {

	for p.match(lexer.Dot, lexer.DotDot) {
		var ident lexer.Token
		var ok bool
		if p.peek().Kind == lexer.KwElse {
			ident = p.advance()
			ok = true
		} else {
			ident, ok = p.expect(lexer.Ident, "expected property or method name")
		}
		if p.peek().Kind == lexer.LParen {
			inferred := closureParamDefaults(recv, ident.Literal)
			args, hasBang := p.parseCall(inferred)
			if ok {
				p.Calls = append(p.Calls, Call{
					Name:      ident.Literal,
					VarType:   p.lookupVar(ident.Literal),
					Line:      ident.Line,
					Col:       ident.Col,
					IsMethod:  true,
					Receiver:  recv,
					HasBang:   hasBang,
					Args:      args,
					InFuture:  p.inFuture > 0,
					IsChained: isChained,
				})
				if narrowed := narrowMethodReturn(recv, ident.Literal, args); narrowed != "" {
					recv = narrowed
				} else if p.methodReturnTypeFn != nil && recv != "" {
					recv = p.methodReturnTypeFn(recv, ident.Literal)
				} else {
					recv = ""
				}
			} else {
				recv = ""
			}
			isChained = true
		} else if isAssign(p.peek().Kind) {
			if ok && recv != "" {
				p.Props = append(p.Props, PropAccess{
					Receiver: recv,
					Name:     ident.Literal,
					Line:     ident.Line,
					Col:      ident.Col,
					IsAssign: true,
				})
			}
			p.advance()
			p.parseStatement()
			return ""
		} else {
			if ok && recv != "" {
				p.Props = append(p.Props, PropAccess{
					Receiver: recv,
					Name:     ident.Literal,
					Line:     ident.Line,
					Col:      ident.Col,
				})
				if p.propTypeFn != nil {
					recv = p.propTypeFn(recv, ident.Literal)
				} else {
					recv = ""
				}
			} else {
				recv = ""
			}
			isChained = true
		}
	}
	return recv
}

func (p *Parser) parseArray() string {
	p.expect(lexer.LBracket, "expected '['")
	if p.match(lexer.RBracket) {
		return "list"
	}

	var elemTypes []string
	seen := make(map[string]bool)
	hasAny := false

	addType := func(t string) {
		if hasAny {
			return
		}
		if t == "" || t == "any" {
			hasAny = true
			return
		}
		if members, ok := UnwrapUnion(t); ok {
			for _, m := range members {
				m = strings.TrimSpace(m)
				if m == "" || m == "any" {
					hasAny = true
					return
				}
				if !seen[m] {
					seen[m] = true
					elemTypes = append(elemTypes, m)
				}
			}
			return
		}
		if !seen[t] {
			seen[t] = true
			elemTypes = append(elemTypes, t)
		}
	}

	for {
		addType(p.parseExpr(0))
		if !p.match(lexer.Comma) {
			break
		}
		if p.peek().Kind == lexer.RBracket {
			break
		}
	}
	p.expect(lexer.RBracket, "expected ']'")

	if hasAny || len(elemTypes) == 0 {
		return "list"
	}
	if len(elemTypes) == 1 {
		return "list<" + elemTypes[0] + ">"
	}
	return "list<(" + strings.Join(elemTypes, " | ") + ")>"
}

func (p *Parser) parseThingLiteral() {
	p.advance() // '{' or '&{'
	if p.peek().Kind != lexer.RBrace {
		for {
			p.expect(lexer.Ident, "expected key name")
			p.expect(lexer.Colon, "expected ':' after key name")
			if p.peek().Kind != lexer.Comma {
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

func (p *Parser) parseThingOrEnum() []TypeInstKey {
	p.advance() // '{'
	if p.peek().Kind == lexer.RBrace {
		p.advance()
		return nil
	}
	// Enum closure E{|x| ...}
	if p.peek().Kind == lexer.Pipe || p.peek().Kind == lexer.Or {
		p.parseClosure()
		p.expect(lexer.RBrace, "expected '}'")
		return nil
	}

	var keys []TypeInstKey
	// Key: value (thing instance) or single name (enum member)
	if tok, ok := p.expect(lexer.Ident, "expected field or enum member name"); ok {
		keys = append(keys, TypeInstKey{
			Name: tok.Literal,
			Line: tok.Line,
			Col:  tok.Col,
		})
	}
	if p.match(lexer.Colon) {
		if p.peek().Kind != lexer.Comma {
			p.parseStatement()
		}
		for p.match(lexer.Comma) {
			if p.peek().Kind == lexer.RBrace {
				break
			}
			if tok, ok := p.expect(lexer.Ident, "expected field name"); ok {
				keys = append(keys, TypeInstKey{
					Name: tok.Literal,
					Line: tok.Line,
					Col:  tok.Col,
				})
			}
			p.expect(lexer.Colon, "expected ':' after field name")
			if p.peek().Kind != lexer.Comma {
				p.parseStatement()
			}
		}
	}
	p.expect(lexer.RBrace, "expected '}'")
	return keys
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

func closureParamDefaults(recv, method string) []string {
	switch method {
	case "find", "filter", "map", "each", "every", "some", "find_index", "vmap":
	default:
		return nil
	}

	first, second, ok := IterTypes(recv)
	if !ok {
		return nil
	}
	if method == "vmap" {
		if second != "" {
			return []string{second} // vmap passes V as the first arg
		}
		return []string{first}
	}
	if second != "" {
		return []string{first, second}
	}
	return []string{first}
}

func SplitGeneric(typ string) (base string, args []string) {
	// ThingsDB list shorthand: [User]
	if strings.HasPrefix(typ, "[") && strings.HasSuffix(typ, "]") {
		inner := strings.TrimSpace(typ[1 : len(typ)-1])
		return "list", []string{inner}
	}
	lt := strings.IndexByte(typ, '<')
	gt := strings.LastIndexByte(typ, '>')
	if lt <= 0 || gt <= lt {
		return typ, nil
	}
	base = strings.TrimSpace(typ[:lt])
	inner := typ[lt+1 : gt]
	sep := ","
	if strings.Contains(inner, ":") {
		sep = ":"
	}
	for _, part := range strings.Split(inner, sep) {
		args = append(args, strings.TrimSpace(part))
	}
	return base, args
}

func SplitOnTopLevel(s string, sep byte) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '{', '[', '<':
			depth++
		case ')', '}', ']', '>':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if start < len(s) {
		parts = append(parts, strings.TrimSpace(s[start:]))
	}
	return parts
}

func closureReturnType(sig string) string {
	idx := strings.Index(sig, "->")
	if idx == -1 {
		return ""
	}
	ret := strings.TrimSpace(sig[idx+2:])
	ret = strings.TrimPrefix(ret, "(")
	ret = strings.TrimSuffix(ret, ")")
	return strings.TrimSpace(ret)
}

func narrowMethodReturn(recv, method string, args []CallArg) string {
	base, gargs := SplitGeneric(recv)

	switch {
	case base == "dict" && len(gargs) == 2 && method == "vmap" && len(args) >= 1:
		valType := "any"
		if ret := closureReturnType(args[0].Type); ret != "" && ret != "any" {
			valType = ret
		}
		return fmt.Sprintf("dict<%s:%s>", gargs[0], valType)

	case base == "dict" && len(gargs) == 2 && method == "get":
		return narrowWithAlt(gargs[1], args)

	case (base == "list" || base == "set") && len(gargs) == 1 && method == "find":
		return narrowWithAlt(gargs[0], args)
	case base == "int" && method == "of_type" && len(args) >= 1 && args[0].Literal != "":
		return args[0].Literal

	case base == "list" && method == "map_type" && len(args) >= 1 && args[0].Literal != "":
		return "list<" + args[0].Literal + ">"
	}
	return ""
}

func narrowWithAlt(elemType string, args []CallArg) string {
	if len(args) == 1 {
		return unionTwo(elemType, "nil")
	}
	if len(args) >= 2 && args[1].Type != "" && args[1].Type != "any" {
		return unionTwo(elemType, args[1].Type)
	}
	return ""
}

func unionTwo(a, b string) string {
	if a == b {
		return a
	}
	return fmt.Sprintf("(%s | %s)", a, b)
}
