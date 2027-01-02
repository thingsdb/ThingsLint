package parser

import (
	"slices"
	"strconv"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
)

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
	guard, hasGuard := p.peekBinOpGuard()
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

		// Short-circuit narrowing for `is_nil(a) || a.x` and `!is_nil(a) && a.x`.
		var restoreVar, restoreType string
		var restorePath, restorePathPrev string
		var restorePathExisted bool

		if hasGuard && (op.Kind == lexer.Or || op.Kind == lexer.And) {
			if orig := p.lookupVarOrPath(guard.varName); orig != "" {
				// `||` runs RHS when LHS is false; `&&` runs RHS when LHS is true.
				stripBranch := (op.Kind == lexer.Or && !guard.negated) || (op.Kind == lexer.And && guard.negated)
				narrowBranch := op.Kind == lexer.And && !guard.negated && guard.narrowTo

				var targetType string
				if narrowBranch && len(guard.stripTypes) > 0 && guard.stripTypes[0] != "" {
					candidate := guard.stripTypes[0]
					if orig == candidate || unionContainsMember(orig, candidate) {
						targetType = candidate
					}
				} else if stripBranch && guard.exactMatch {
					narrowed := stripFromUnion(orig, guard.stripTypes)
					targetType = narrowed
					if narrowed == "" || (narrowed == orig && slices.Contains(guard.stripTypes, orig)) {
						// RHS is unreachable (e.g., `a = nil; is_nil(a) || a.x`)
						targetType = "any"
					} else if narrowed == orig {
						targetType = ""
					}
				}

				if targetType != "" {
					if strings.Contains(guard.varName, ".") {
						restorePath = guard.varName
						restorePathPrev, restorePathExisted = p.lookupPathType(guard.varName)
						p.setPathType(guard.varName, targetType)
					} else {
						restoreVar, restoreType = guard.varName, orig
						p.setVar(guard.varName, targetType)
					}
				}
			}
			hasGuard = false
		}

		rhsType := p.parseExpr(prec + 1)

		if restorePath != "" {
			p.restorePathType(restorePath, restorePathPrev, restorePathExisted)
		}
		if restoreVar != "" {
			p.setVar(restoreVar, restoreType)
		}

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

func (p *Parser) parsePrefix() string {
	hasPrefix := false
	for p.match(lexer.Tilde, lexer.Bang, lexer.Plus, lexer.Minus) {
		hasPrefix = true
	}
	exprPath := ""
	if !hasPrefix && p.peek().Kind == lexer.Ident {
		exprPath = p.peek().Literal
	}
	typ := p.parsePrimary()
	return p.parsePostfix(typ, exprPath)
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
		tok := p.peek()
		pat, flags := splitRegexLiteral(tok.Literal)
		p.Regexes = append(p.Regexes, Regex{
			Pattern: pat,
			Flags:   flags,
			Line:    tok.Line,
			Col:     tok.Col,
		})
		p.advance()
		return "regex"
	case lexer.TemplateStart:
		p.parseTemplate()
		return "str"
	case lexer.Ident:
		return p.parseIdent()
	case lexer.AnoStart:
		return p.parseThingLiteral()
	case lexer.LBrace:
		// Empty {} or { key: value } is a thing/dict literal, not a block.
		if p.peekNext().Kind == lexer.RBrace ||
			((p.peekNext().Kind == lexer.Ident || p.peekNext().Kind == lexer.String) &&
				p.peekAt(2).Kind == lexer.Colon) {
			return p.parseThingLiteral()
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
		recv := p.rootType
		if recv == "" {
			recv = p.lookupVar("this")
		}
		p.lastStorage = StorageStored
		recv, _ = p.parseChain(recv, "", true)
		return recv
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

func (p *Parser) parsePostfix(recv, exprPath string) string {
	for {
		switch p.peek().Kind {
		case lexer.LBracket:
			isSlice, idx := p.parseIndex()
			if isSlice {
				continue
			}
			exprPath = ""
			recv = indexElemType(recv, idx)
		case lexer.Dot, lexer.DotDot:
			recv, exprPath = p.parseChain(recv, exprPath, false)
		default:
			return recv
		}
	}
}

func (p *Parser) parseIdent() string {
	ident := p.advance()

	if p.peek().Kind == lexer.LParen {
		isFuture := ident.Literal == "future" || ident.Literal == "fut"
		if isFuture {
			p.inFuture++
		}
		var assertGuard typeNarrowing
		var hasAssert bool
		switch ident.Literal {
		case "type_assert":
			assertGuard, hasAssert = p.peekTypeAssert()
		case "assert":
			assertGuard, hasAssert = p.peekAssertGuard()
		}
		args, hasBang := p.parseCall(ident.Literal, nil)
		if isFuture {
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
		if hasAssert {
			if orig := p.lookupVarOrPath(assertGuard.varName); orig != "" {
				if assertGuard.negated {
					if assertGuard.exactMatch {
						p.setVar(assertGuard.varName, stripFromUnion(orig, assertGuard.stripTypes))
					}
				} else {
					p.setVar(assertGuard.varName, joinUnion(assertGuard.stripTypes))
				}
			}
		}
		if ident.Literal == "try" {
			return tryReturnType(args)
		}
		if ident.Literal == "type_all" {
			return typeAllReturnType(args)
		}
		if p.returnTypeFn != nil {
			ret := p.returnTypeFn(ident.Literal)
			if ident.Literal == "thing" || ret == ident.Literal {
				if len(args) > 0 {
					p.lastStorage = StorageStored
				} else {
					p.lastStorage = StorageUnstored
				}
			} else {
				p.lastStorage = StorageUnknown
			}
			return ret
		}
		p.lastStorage = StorageUnknown
		return ""
	}
	if isAssign(p.peek().Kind) {
		op := p.advance()
		if op.Kind == lexer.Assign && p.lookupVar(ident.Literal) == "" &&
			(p.peek().Kind == lexer.Pipe || p.peek().Kind == lexer.Or) {
			p.setVar(ident.Literal, "closure")
		}
		p.lastStorage = StorageUnknown
		typ := p.parseStatement()
		if op.Kind == lexer.Assign {
			if typ == "" {
				typ = "any"
			}
			p.setVar(ident.Literal, typ)
			p.setStorage(ident.Literal, p.lastStorage)
		}
		return typ
	}
	if p.peek().Kind == lexer.LBrace {
		keys, retype := p.parseThingOrEnum()
		p.TypeInsts = append(p.TypeInsts, TypeInst{
			Name:       ident.Literal,
			Line:       ident.Line,
			Col:        ident.Col,
			Keys:       keys,
			ReturnType: retype,
		})
		p.lastStorage = StorageUnstored
		return ident.Literal
	}
	if typ := p.lookupVar(ident.Literal); typ != "" {
		p.lastStorage = p.lookupStorage(ident.Literal)
		return typ
	}
	if p.modules[ident.Literal] || p.StubModules[ident.Literal] {
		p.lastStorage = StorageUnknown
		return "module:" + ident.Literal
	}
	p.UnknownVars = append(p.UnknownVars, UnknownVar{
		Name: ident.Literal,
		Line: ident.Line,
		Col:  ident.Col,
	})
	return ""
}

func (p *Parser) parseCall(callName string, inferredParams []string) ([]CallArg, bool) {
	var args []CallArg
	p.expect(lexer.LParen, "expected '('")
	if p.peek().Kind != lexer.RParen {
		for {
			var lit string
			switch p.peek().Kind {
			case lexer.String:
				next := p.peekAt(1).Kind
				if next == lexer.RParen || next == lexer.Comma {
					lit = unquoteTypeLiteral(p.peek().Literal)
				}
			case lexer.Int:
				next := p.peekAt(1).Kind
				if next == lexer.RParen || next == lexer.Comma {
					lit = p.peek().Literal
				}
			case lexer.Minus, lexer.Plus:
				if p.peekAt(1).Kind == lexer.Int {
					next := p.peekAt(2).Kind
					if next == lexer.RParen || next == lexer.Comma {
						lit = p.peek().Literal + p.peekAt(1).Literal
					}
				}
			}

			var typ, closureRet string
			closureArity := -1
			var hasListLen bool
			var listLen int
			var stringItems []string
			var closureParams []ClosureParam
			if p.peek().Kind == lexer.Pipe || p.peek().Kind == lexer.Or {
				closureDefaults := p.modifyClosureDefaults(callName, args, len(args), inferredParams)
				typ, closureArity, closureRet, closureParams = p.parseClosureWithDefaults(closureDefaults)
			} else {
				listLen, hasListLen = p.peekListLiteralLen()
				if items, ok := p.peekListLiteralStrings(); ok {
					stringItems = items
				}
				typ = p.parseStatement()
			}
			args = append(args, CallArg{
				Type:          typ,
				Literal:       lit,
				ClosureArity:  closureArity,
				ClosureReturn: closureRet,
				HasListLen:    hasListLen,
				ListLen:       listLen,
				StringItems:   stringItems,
				ClosureParams: closureParams,
			})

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

func (p *Parser) parseChain(recv, exprPath string, isChained bool) (string, string) {
	if !isChained && recv == "$root" {
		p.lastStorage = StorageStored
	}
	for p.match(lexer.Dot, lexer.DotDot) {
		optional := p.prev().Kind == lexer.DotDot
		var ident lexer.Token
		var ok bool
		if p.peek().Kind == lexer.KwElse {
			ident = p.advance()
			ok = true
		} else {
			ident, ok = p.expect(lexer.Ident, "expected property or method name")
		}
		recvStorage := p.lastStorage
		if p.peek().Kind == lexer.LParen {
			inferred := closureParamDefaults(recv, ident.Literal)
			args, hasBang := p.parseCall(ident.Literal, inferred)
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
				if ident.Literal == "id" && len(args) == 0 && recvStorage != StorageUnknown {
					if recvStorage == StorageStored {
						recv = "int"
					} else {
						recv = "nil"
					}
				} else {
					if recvStorage == StorageStored && (ident.Literal == "add" || ident.Literal == "push" || ident.Literal == "set") {
						for _, arg := range args {
							if arg.Literal != "" {
								p.setStorage(arg.Literal, StorageStored)
							}
						}
					}
					if narrowed := narrowMethodReturn(recv, ident.Literal, args); narrowed != "" {
						recv = narrowed
					} else if p.methodReturnTypeFn != nil && recv != "" {
						recv = p.methodReturnTypeFn(recv, ident.Literal)
					} else {
						recv = ""
					}
				}
				p.lastStorage = StorageUnknown
			} else {
				recv = ""
			}
			isChained = true
		} else if isAssign(p.peek().Kind) {
			idx := -1
			if ok && recv != "" {
				idx = len(p.Props)
				p.Props = append(p.Props, PropAccess{
					Receiver: recv,
					Name:     ident.Literal,
					Line:     ident.Line,
					Col:      ident.Col,
					IsAssign: true,
					Optional: optional,
				})
			}
			p.advance()
			var rhsVar string
			if p.peek().Kind == lexer.Ident {
				next := p.peekAt(1).Kind
				if next == lexer.Semi || next == lexer.Comma || next == lexer.RBrace || next == lexer.EOF {
					rhsVar = p.peek().Literal
				}
			}
			valType := p.parseStatement()
			if rhsVar != "" && recvStorage == StorageStored {
				p.setStorage(rhsVar, StorageStored)
			}
			if idx >= 0 {
				p.Props[idx].ValueType = valType
			}
			p.lastStorage = StorageUnknown
			return "", ""
		} else {
			fullPath := ""
			if ok && exprPath != "" {
				fullPath = exprPath + "." + ident.Literal
			}
			if ok && recv != "" {
				p.Props = append(p.Props, PropAccess{
					Receiver: recv,
					Name:     ident.Literal,
					Line:     ident.Line,
					Col:      ident.Col,
					Optional: optional,
				})
				if fullPath != "" {
					if narrowed, ok := p.lookupPathType(fullPath); ok && narrowed != "" {
						recv = narrowed
					} else if narrowed := p.lookupVar(fullPath); narrowed != "" {
						recv = narrowed
					} else if p.propTypeFn != nil {
						recv = p.propTypeFn(recv, ident.Literal)
					} else {
						recv = ""
					}
				} else if p.propTypeFn != nil {
					recv = p.propTypeFn(recv, ident.Literal)
				} else {
					recv = ""
				}
			} else {
				recv = ""
			}
			if fullPath != "" {
				exprPath = fullPath
			} else {
				exprPath = ""
			}
			// Reading a property from a stored thing yields a stored value.
			if recvStorage != StorageStored {
				p.lastStorage = StorageUnknown
			}
			isChained = true
		}
	}
	return recv, exprPath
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

func (p *Parser) parseThingLiteral() string {
	isAnon := p.peek().Kind == lexer.AnoStart
	p.lastStorage = StorageUnstored
	p.advance() // '{' or '&{'
	var fields []string
	if p.peek().Kind != lexer.RBrace {
		for {
			keyTok, _ := p.expect(lexer.Ident, "expected key name")
			p.expect(lexer.Colon, "expected ':' after key name")
			valType := "any"
			if p.peek().Kind != lexer.Comma && p.peek().Kind != lexer.RBrace {
				if t := p.parseStatement(); t != "" {
					valType = t
				}
			}
			if keyTok.Literal != "" {
				fields = append(fields, keyTok.Literal+": "+valType)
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
	if isAnon {
		p.lastStorage = StorageUnknown
		return "anonymous"
	}
	p.lastStorage = StorageUnstored
	if len(fields) == 0 {
		return "thing"
	}
	return "{" + strings.Join(fields, ", ") + "}"
}

func (p *Parser) parseThingOrEnum() ([]TypeInstKey, string) {
	p.advance() // '{'
	if p.peek().Kind == lexer.RBrace {
		p.advance()
		return nil, ""
	}
	// Enum closure E{|x| ...}
	if p.peek().Kind == lexer.Pipe || p.peek().Kind == lexer.Or {
		_, _, retType, _ := p.parseClosureWithDefaults(nil)
		if retType == "" {
			retType = "any"
		}
		p.expect(lexer.RBrace, "expected '}'")
		return nil, retType
	}

	var keys []TypeInstKey
	// Key: value (thing instance) or single name (enum member)
	if tok, ok := p.expect(lexer.Ident, "expected field or enum member name"); ok {
		keys = append(keys, TypeInstKey{
			Name:      tok.Literal,
			Line:      tok.Line,
			Col:       tok.Col,
			ValueType: p.lookupVar(tok.Literal),
		})
	}
	if p.match(lexer.Colon) {
		if p.peek().Kind != lexer.Comma && p.peek().Kind != lexer.RBrace {
			valType := p.parseExpr(0)
			if len(keys) > 0 {
				keys[len(keys)-1].ValueType = valType
			}
		}
		for p.match(lexer.Comma) {
			if p.peek().Kind == lexer.RBrace {
				break
			}
			if tok, ok := p.expect(lexer.Ident, "expected field name"); ok {
				keys = append(keys, TypeInstKey{
					Name:      tok.Literal,
					Line:      tok.Line,
					Col:       tok.Col,
					ValueType: p.lookupVar(tok.Literal),
				})
			}
			p.expect(lexer.Colon, "expected ':' after field name")
			if p.peek().Kind != lexer.Comma && p.peek().Kind != lexer.RBrace {
				valType := p.parseExpr(0)
				if len(keys) > 0 {
					keys[len(keys)-1].ValueType = valType
				}
			}
		}
	}
	p.expect(lexer.RBrace, "expected '}'")
	return keys, ""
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

// peekListLiteralLen counts the top-level comma-separated elements of a list
// literal `[...]` starting at p.pos, returning (len, true) only if the entire
// argument is a single list literal (i.e. followed by ',' or ')').
func (p *Parser) peekListLiteralLen() (int, bool) {
	if p.peekAt(0).Kind != lexer.LBracket {
		return 0, false
	}
	depth := 0
	count := 0
	sawElem := false
	for off := 0; ; off++ {
		tok := p.peekAt(off)
		if tok.Kind == lexer.EOF {
			return 0, false
		}
		switch tok.Kind {
		case lexer.LBracket, lexer.LParen, lexer.LBrace:
			if off > 0 && depth == 1 {
				sawElem = true
			}
			depth++
		case lexer.RBracket, lexer.RParen, lexer.RBrace:
			depth--
			if depth == 0 {
				if tok.Kind != lexer.RBracket {
					return 0, false
				}
				next := p.peekAt(off + 1).Kind
				if next != lexer.Comma && next != lexer.RParen {
					return 0, false
				}
				if sawElem {
					count++
				}
				return count, true
			}
		case lexer.Comma:
			if depth == 1 {
				count++
				sawElem = false
			}
		default:
			if depth == 1 {
				sawElem = true
			}
		}
	}
}
