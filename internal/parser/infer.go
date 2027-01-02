package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
)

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
	sep := byte(',')
	if parts := SplitOnTopLevel(inner, ':'); len(parts) > 1 {
		return base, parts
	}
	return base, SplitOnTopLevel(inner, sep)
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

func UnwrapUnion(t string) ([]string, bool) {
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "(") || !strings.HasSuffix(t, ")") {
		return nil, false
	}
	inner := t[1 : len(t)-1]
	var parts []string
	seen := make(map[string]bool)
	addPart := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		if sub, ok := UnwrapUnion(p); ok {
			for _, s := range sub {
				if !seen[s] {
					seen[s] = true
					parts = append(parts, s)
				}
			}
			return
		}
		if !seen[p] {
			seen[p] = true
			parts = append(parts, p)
		}
	}

	depth := 0
	start := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(', '<', '{', '[':
			depth++
		case ')', '>', '}', ']':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				addPart(inner[start:i])
				start = i + 1
			}
		}
	}
	addPart(inner[start:])
	if len(parts) <= 1 {
		return nil, false
	}
	return parts, true
}

func UnionMembers(t string) ([]string, bool) {
	t = strings.TrimSpace(t)
	if t == "" {
		return nil, false
	}
	if members, ok := UnwrapUnion(t); ok {
		return members, true
	}
	if !strings.Contains(t, "|") {
		return nil, false
	}

	rawParts := SplitOnTopLevel(t, '|')
	if len(rawParts) < 2 {
		return nil, false
	}

	var out []string
	seen := make(map[string]bool, len(rawParts))
	var add func(part string)
	add = func(part string) {
		part = strings.TrimSpace(part)
		if part == "" {
			return
		}
		if nested, ok := UnionMembers(part); ok {
			for _, m := range nested {
				add(m)
			}
			return
		}
		if !seen[part] {
			seen[part] = true
			out = append(out, part)
		}
	}

	for _, raw := range rawParts {
		add(raw)
	}
	if len(out) < 2 {
		return nil, false
	}
	return out, true
}

func unionContainsMember(typ, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	if strings.TrimSpace(typ) == target {
		return true
	}
	members, ok := UnionMembers(typ)
	if !ok {
		return false
	}
	for _, m := range members {
		if strings.TrimSpace(m) == target {
			return true
		}
	}
	return false
}

func stripFromUnion(typ string, remove []string) string {
	members, ok := UnionMembers(typ)
	if !ok {
		return typ
	}
	var kept []string
	for _, m := range members {
		m = strings.TrimSpace(m)
		if slices.Contains(remove, m) {
			continue
		}
		kept = append(kept, m)
	}
	if len(kept) == 0 {
		return typ
	}
	if len(kept) == 1 {
		return kept[0]
	}
	return "(" + strings.Join(kept, " | ") + ")"
}

func joinUnion(types []string) string {
	var out []string
	seen := make(map[string]bool, len(types))
	var add func(string)
	add = func(t string) {
		t = strings.TrimSpace(t)
		if t == "" {
			return
		}
		if members, ok := UnwrapUnion(t); ok {
			for _, m := range members {
				add(m)
			}
			return
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, t := range types {
		add(t)
	}
	if len(out) == 0 {
		return ""
	}
	if len(out) == 1 {
		return out[0]
	}
	return "(" + strings.Join(out, " | ") + ")"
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

	case (base == "list" || base == "tuple") && method == "map_type" && len(args) >= 1 && args[0].Literal != "":
		return "list<" + args[0].Literal + ">" // tuple also return a list

	case (base == "list" || base == "tuple" || base == "dict" || base == "set" || base == "thing" || base == "typed") && method == "map" && len(args) >= 1:
		ret := args[0].ClosureReturn
		if ret == "" || ret == "any" {
			ret = closureReturnType(args[0].Type)
		}
		if ret != "" && ret != "any" {
			return "list<" + ret + ">" // tuple, dict, set, thing, typed also return a list
		}

	case (base == "list" || base == "tuple" || base == "set") && method == "reduce" && len(args) >= 1:
		ret := args[0].ClosureReturn
		if ret == "" || ret == "any" {
			ret = closureReturnType(args[0].Type)
		}
		if ret != "" && ret != "any" {
			return unwrapSingleType(ret)
		}
		if len(args) >= 2 && args[1].Type != "" && args[1].Type != "any" {
			return args[1].Type
		}
		if elem, _, ok := IterTypes(recv); ok {
			return elem
		}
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

func closureParamDefaults(recv, method string) []string {
	base, _ := SplitGeneric(recv)

	switch base {
	case "list", "tuple", "set":
		switch method {
		case "sum":
			if base == "set" {
				return nil
			}
		case "sort":
			if base == "set" {
				return nil
			}
			elem, _, ok := IterTypes(recv)
			if !ok {
				return nil
			}
			return []string{elem, elem}
		case "remove":
			if base == "tuple" {
				return nil
			}
		case "find", "filter", "map", "each", "every", "some", "find_index":
		case "reduce":
			elem, _, ok := IterTypes(recv)
			if !ok {
				return nil
			}
			// o = accumulator (unknown until 2nd arg is parsed), i = element
			return []string{"any", elem}
		default:
			return nil
		}
	case "dict", "thing", "typed":
		switch method {
		case "filter", "map", "each", "vmap":
		default:
			return nil
		}

	default:
		return nil
	}

	first, second, ok := IterTypes(recv)
	if !ok {
		return nil
	}
	if (base == "dict" || base == "thing" || base == "typed") && method == "vmap" {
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
func inferBinaryType(op lexer.Kind, lhs, rhs string) string {
	var opStr string
	switch op {
	case lexer.Eq:
		opStr = "=="
	case lexer.NotEq:
		opStr = "!="
	case lexer.LtEq:
		opStr = "<="
	case lexer.GtEq:
		opStr = ">="
	case lexer.Lt:
		opStr = "<"
	case lexer.Gt:
		opStr = ">"
	case lexer.Spaceship:
		opStr = "<=>"
	case lexer.And:
		opStr = "&&"
	case lexer.Or:
		opStr = "||"
	case lexer.Shl:
		opStr = "<<"
	case lexer.Shr:
		opStr = ">>"
	case lexer.Amp:
		opStr = "&"
	case lexer.Caret:
		opStr = "^"
	case lexer.Pipe:
		opStr = "|"
	case lexer.Plus:
		opStr = "+"
	case lexer.Minus:
		opStr = "-"
	case lexer.Star:
		opStr = "*"
	case lexer.Slash:
		opStr = "/"
	case lexer.Percent:
		opStr = "%"
	default:
		return ""
	}
	res, ok := CheckBinOp(opStr, lhs, rhs)
	if !ok {
		return ""
	}
	return res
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

func unwrapSingleType(t string) string {
	if !strings.HasPrefix(t, "(") || !strings.HasSuffix(t, ")") {
		return t
	}
	inner := t[1 : len(t)-1]
	// Only unwrap if there's no top-level '|' (and no mismatched parens)
	depth := 0
	for _, r := range inner {
		switch r {
		case '(', '<':
			depth++
		case ')', '>':
			depth--
			if depth < 0 {
				return t
			}
		case '|':
			if depth == 0 {
				return t
			}
		}
	}
	if depth != 0 {
		return t
	}
	return strings.TrimSpace(inner)
}

func splitRegexLiteral(lit string) (pattern, flags string) {
	if len(lit) < 2 || lit[0] != '/' {
		return lit, ""
	}
	end := strings.LastIndexByte(lit, '/')
	if end <= 0 {
		return lit[1:], ""
	}
	return lit[1:end], lit[end+1:]
}

func tryReturnType(args []CallArg) string {
	if len(args) == 0 {
		return "any"
	}
	stmtType := strings.TrimSpace(args[0].Type)
	if stmtType == "" || stmtType == "any" {
		return "any"
	}
	if stmtType == "error" {
		return "error"
	}
	if strings.HasPrefix(stmtType, "(") && strings.HasSuffix(stmtType, ")") {
		inner := strings.TrimSpace(stmtType[1 : len(stmtType)-1])
		for _, part := range SplitOnTopLevel(inner, '|') {
			if strings.TrimSpace(part) == "error" {
				return stmtType
			}
		}
		return "(error | " + inner + ")"
	}
	return "(error | " + stmtType + ")"
}

func typeAllReturnType(args []CallArg) string {
	if len(args) == 0 || args[0].Literal == "" {
		return "set<typed>"
	}
	return "set<" + args[0].Literal + ">"
}

// FormatClosureSig formats a closure literal header starting at toks[start]
// (`||` or `|...|`) into the "closure(t1,t2)->ret" form used by parseClosureSig.
// Returns "" if toks[start] does not start a closure header.
func FormatClosureSig(toks []lexer.Token, start int) string {
	if start >= len(toks) {
		return ""
	}
	i := start
	var paramTypes []string

	switch toks[i].Kind {
	case lexer.Or:
		// || (no parameters)
		i++
	case lexer.Pipe:
		// |a: int, b: {x: int, y: str}|
		i++
		for i < len(toks) && toks[i].Kind != lexer.Pipe {
			if toks[i].Kind == lexer.Ident {
				i++ // skip parameter name
				typ := "any"
				if i < len(toks) && toks[i].Kind == lexer.Colon {
					i++ // skip ':'
					typ, i = collectTypeHint(toks, i, true)
					if typ == "" {
						typ = "any"
					}
				}
				paramTypes = append(paramTypes, typ)
			}
			if i < len(toks) && toks[i].Kind == lexer.Comma {
				i++
			} else if i < len(toks) && toks[i].Kind != lexer.Pipe {
				i++
			}
		}
		if i < len(toks) && toks[i].Kind == lexer.Pipe {
			i++
		}
	default:
		return ""
	}

	ret := "any"
	if i < len(toks) && toks[i].Kind == lexer.Arrow {
		i++
		if i < len(toks) && toks[i].Kind == lexer.LParen {
			// ret_hint = Sequence('->', hint_union)
			parsedRet, _ := collectTypeHint(toks, i, false)
			if parsedRet != "" {
				// Strip outer parens so parseClosureSig gets "User" or "User|nil"
				if strings.HasPrefix(parsedRet, "(") && strings.HasSuffix(parsedRet, ")") {
					parsedRet = parsedRet[1 : len(parsedRet)-1]
				}
				ret = parsedRet
			}
		}
	}

	return "closure(" + strings.Join(paramTypes, ",") + ")->" + ret
}

// collectTypeHint joins tokens for a single type hint while respecting nested
// (), {}, [], and <> delimiters. When stopAtParamEnd is true, it stops at a
// top-level ',' or '|'.
func collectTypeHint(toks []lexer.Token, start int, stopAtParamEnd bool) (string, int) {
	var parts []string
	depth := 0
	i := start
	for i < len(toks) {
		k := toks[i].Kind
		if stopAtParamEnd && depth == 0 && (k == lexer.Comma || k == lexer.Pipe) {
			break
		}
		switch k {
		case lexer.LParen, lexer.LBrace, lexer.LBracket, lexer.Lt:
			depth++
		case lexer.RParen, lexer.RBrace, lexer.RBracket, lexer.Gt:
			if depth == 0 {
				return strings.Join(parts, ""), i
			}
			depth--
			parts = append(parts, toks[i].Literal)
			i++
			if !stopAtParamEnd && depth == 0 {
				return strings.Join(parts, ""), i
			}
			continue
		}
		parts = append(parts, toks[i].Literal)
		i++
	}
	return strings.Join(parts, ""), i
}
