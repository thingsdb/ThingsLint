package lint

import (
	"maps"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func cloneTypeDef(src *schema.TypeDef) *schema.TypeDef {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Fields != nil {
		cp.Fields = maps.Clone(src.Fields)
	}
	if src.ROFields != nil {
		cp.ROFields = append([]string(nil), src.ROFields...)
	}
	if src.Methods != nil {
		cp.Methods = maps.Clone(src.Methods)
	}
	return &cp
}

func cloneTypeDefs(src map[string]*schema.TypeDef) map[string]*schema.TypeDef {
	if src == nil {
		return nil
	}
	cp := make(map[string]*schema.TypeDef, len(src))
	for k, v := range src {
		cp[k] = cloneTypeDef(v)
	}
	return cp
}

func cloneInterfaces(src *schema.Interfaces) *schema.Interfaces {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Root != nil {
		r := *src.Root
		cp.Root = &r
	}
	if src.Types != nil {
		cp.Types = cloneTypeDefs(src.Types)
	}
	if src.Enums != nil {
		cp.Enums = maps.Clone(src.Enums)
	}
	if src.Funcs != nil {
		cp.Funcs = maps.Clone(src.Funcs)
	}
	if src.Procedures != nil {
		cp.Procedures = maps.Clone(src.Procedures)
	}
	return &cp
}

func unquoteStringLiteral(lit string) string {
	if len(lit) < 2 {
		return lit
	}
	q := lit[0]
	if q != '\'' && q != '"' {
		return lit
	}
	inner := lit[1 : len(lit)-1]
	// ThingsDB escapes quotes by doubling them: 'it''s' or "a""b"
	doubled := string([]byte{q, q})
	return strings.ReplaceAll(inner, doubled, string(q))
}

func prescanSchema(ifaces *schema.Interfaces, code string) {
	if ifaces == nil {
		return
	}
	toks, _ := lexer.Tokenize(code)
	var deletedTypes []string

	for i := 0; i+2 < len(toks); i++ {
		// Detect .prop = expr on a normal root thing (e.g. .t = 5;).
		if i+3 < len(toks) &&
			toks[i].Kind == lexer.Dot &&
			toks[i+1].Kind == lexer.Ident &&
			toks[i+2].Kind == lexer.Assign {

			isRootRecv := i == 0 ||
				(toks[i-1].Kind == lexer.Ident && (toks[i-1].Literal == "this" || toks[i-1].Literal == "root")) ||
				(toks[i-1].Kind == lexer.Semi || toks[i-1].Kind == lexer.LBrace)

			if isRootRecv && ifaces.Root != nil && ifaces.Root.Kind == "thing" && ifaces.Root.Type == "" {
				propName := toks[i+1].Literal
				if ifaces.Root.Keys == nil {
					ifaces.Root.Keys = make(map[string]string)
				}
				if _, exists := ifaces.Root.Keys[propName]; !exists {
					valType := "any"
					switch toks[i+3].Kind {
					case lexer.Int:
						valType = "int"
					case lexer.Float:
						valType = "float"
					case lexer.String:
						valType = "str"
					case lexer.KwTrue, lexer.KwFalse:
						valType = "bool"
					case lexer.Pipe:
						if sig := parser.FormatClosureSig(toks, i+3); sig != "" {
							valType = sig
						}
					}
					ifaces.Root.Keys[propName] = valType
				}
			}
			continue
		}

		// Detect .to_type('TypeName') on root/this before the Ident guard below.
		if i+3 < len(toks) &&
			toks[i].Kind == lexer.Dot &&
			toks[i+1].Kind == lexer.Ident &&
			toks[i+1].Literal == "to_type" &&
			toks[i+2].Kind == lexer.LParen &&
			toks[i+3].Kind == lexer.String {

			isRootRecv := i == 0 ||
				(toks[i-1].Kind == lexer.Ident && (toks[i-1].Literal == "this" || toks[i-1].Literal == "root")) ||
				(toks[i-1].Kind == lexer.Semi || toks[i-1].Kind == lexer.LBrace)

			if isRootRecv {
				if typeName := unquoteStringLiteral(toks[i+3].Literal); typeName != "" {
					if ifaces.Root == nil {
						ifaces.Root = &schema.Root{} // match your Root struct type
					}
					ifaces.Root.Kind = "type"
					ifaces.Root.Name = typeName
					ifaces.Root.Type = typeName
				}
			}
			continue
		}

		if toks[i].Kind != lexer.Ident || toks[i+1].Kind != lexer.LParen || toks[i+2].Kind != lexer.String {
			continue
		}
		// Skip method calls like foo.new_type('Bar')
		if i > 0 && toks[i-1].Kind == lexer.Dot {
			continue
		}
		name := unquoteStringLiteral(toks[i+2].Literal)
		if name == "" {
			continue
		}

		switch toks[i].Literal {
		case "new_type":
			if ifaces.Types == nil {
				ifaces.Types = make(map[string]*schema.TypeDef)
			}
			if _, exists := ifaces.Types[name]; !exists {
				ifaces.Types[name] = &schema.TypeDef{
					Kind:    "type",
					Name:    name,
					Fields:  make(map[string]string),
					Methods: make(map[string]*schema.Callable),
				}
			}
		case "set_enum":
			if ifaces.Enums == nil {
				ifaces.Enums = make(map[string]*schema.EnumDef)
			}
			ed, exists := ifaces.Enums[name]
			if !exists {
				ed = &schema.EnumDef{
					Kind:    "enum",
					Name:    name,
					Members: make(map[string]any),
					Methods: make(map[string]*schema.Callable),
				}
				ifaces.Enums[name] = ed
			}
			if ed.Members == nil {
				ed.Members = make(map[string]any)
			}
			if ed.Methods == nil {
				ed.Methods = make(map[string]*schema.Callable)
			}
			// Expect: set_enum ( 'Name' , { MEMBER: value, method: |this| ... } )
			if i+4 < len(toks) && toks[i+3].Kind == lexer.Comma && toks[i+4].Kind == lexer.LBrace {
				parseSetEnumMembers(toks, i+4, ed)
			}
		case "set_type":
			if ifaces.Types == nil {
				ifaces.Types = make(map[string]*schema.TypeDef)
			}
			td, exists := ifaces.Types[name]
			if !exists {
				td = &schema.TypeDef{
					Kind:    "type",
					Name:    name,
					Fields:  make(map[string]string),
					Methods: make(map[string]*schema.Callable),
				}
				ifaces.Types[name] = td
			}
			if td.Fields == nil {
				td.Fields = make(map[string]string)
			}
			// Expect: set_type ( 'Name' , { field: 'type', ... } )
			if i+4 < len(toks) && toks[i+3].Kind == lexer.Comma && toks[i+4].Kind == lexer.LBrace {
				parseSetTypeFields(toks, i+4, td)
			}
		case "del_type":
			deletedTypes = append(deletedTypes, name)
		case "new_procedure":
			if ifaces.Procedures == nil {
				ifaces.Procedures = make(map[string]*schema.Callable)
			}
			if _, exists := ifaces.Procedures[name]; !exists {
				proc := &schema.Callable{
					Kind:    "procedure",
					Name:    name,
					Returns: "any",
				}
				if i+4 < len(toks) && toks[i+3].Kind == lexer.Comma {
					if sig := parser.FormatClosureSig(toks, i+4); sig != "" {
						if parsed := parseClosureSig(sig); parsed != nil {
							parsed.Kind = "procedure"
							parsed.Name = name
							proc = parsed
						}
					}
				}
				ifaces.Procedures[name] = proc
			}
		case "new_func":
			if ifaces.Funcs == nil {
				ifaces.Funcs = make(map[string]*schema.Callable)
			}
			if _, exists := ifaces.Funcs[name]; !exists {
				proc := &schema.Callable{
					Kind:    "func",
					Name:    name,
					Returns: "any",
				}
				if i+4 < len(toks) && toks[i+3].Kind == lexer.Comma {
					if sig := parser.FormatClosureSig(toks, i+4); sig != "" {
						if parsed := parseClosureSig(sig); parsed != nil {
							parsed.Kind = "func"
							parsed.Name = name
							proc = parsed
						}
					}
				}
				ifaces.Funcs[name] = proc
			}
		}
	}

	// Apply deletions after additions/updates.
	for _, name := range deletedTypes {
		delete(ifaces.Types, name)
	}
}

func parseSetTypeFields(toks []lexer.Token, braceIdx int, td *schema.TypeDef) {
	if td.Fields == nil {
		td.Fields = make(map[string]string)
	}
	if td.Methods == nil {
		td.Methods = make(map[string]*schema.Callable)
	}

	depth := 0
	for i := braceIdx; i < len(toks); i++ {
		switch toks[i].Kind {
		case lexer.LBrace:
			depth++
			continue
		case lexer.RBrace:
			depth--
			if depth == 0 {
				return
			}
			continue
		}
		if depth != 1 {
			continue
		}
		if (toks[i].Kind != lexer.Ident && toks[i].Kind != lexer.String) ||
			i+2 >= len(toks) || toks[i+1].Kind != lexer.Colon {
			continue
		}
		key := toks[i].Literal
		if toks[i].Kind == lexer.String {
			key = unquoteStringLiteral(key)
		}
		switch toks[i+2].Kind {
		case lexer.String:
			val := normalizeSetTypeField(unquoteStringLiteral(toks[i+2].Literal))
			if key != "" && val != "" {
				td.Fields[key] = val
			}
			i += 2
		case lexer.Pipe, lexer.Or:
			if key != "" {
				sig, _, ret, consumed := parser.ParseClosureFromTokens(toks[i+2:])
				if fn := parseClosureSig(sig); fn != nil {
					fn.Name = key
					if ret != "" {
						fn.Returns = ret
					}
					td.Methods[key] = fn
				}
				if consumed > 0 {
					i += 2 + consumed - 1
					continue
				}
			}
			i += 2
		}
	}
}

func normalizeSetTypeField(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	// 1. Strip prefix flags: & + - ^ * ? !
	s = strings.TrimLeft(s, "&+-^*?!")
	if s == "" {
		return ""
	}

	// 2. Trailing '?' makes the whole type optional (T | nil)
	optional := false
	if strings.HasSuffix(s, "?") {
		optional = true
		s = strings.TrimSpace(s[:len(s)-1])
		if s == "" {
			return ""
		}
	}

	base := normalizeSetTypeBase(s)
	if base == "" {
		return ""
	}

	if optional {
		if base == "any" || base == "nil" {
			return base
		}
		return "(" + base + " | nil)"
	}
	return base
}

func normalizeSetTypeBase(s string) string {
	// Regex pattern: /pattern/
	if len(s) >= 2 && s[0] == '/' && strings.LastIndexByte(s, '/') > 0 {
		return "str"
	}

	// List: [] or [T]
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return "list"
		}
		return "list<" + normalizeSetTypeField(inner) + ">"
	}

	// Set: {} or {T}
	if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return "set"
		}
		return "set<" + normalizeSetTypeField(inner) + ">"
	}

	// Split off <...> or {...} suffix (e.g. dict<K:V>, thing<T>, str<..>, E{M})
	name := s
	generic := ""
	if idx := strings.IndexByte(s, '<'); idx >= 0 && strings.HasSuffix(s, ">") {
		name = strings.TrimSpace(s[:idx])
		generic = strings.TrimSpace(s[idx+1 : len(s)-1])
	} else if idx := strings.IndexByte(s, '{'); idx >= 0 && strings.HasSuffix(s, "}") {
		// Custom enum default/member syntax: E{M} -> E
		name = strings.TrimSpace(s[:idx])
	}

	switch name {
	case "#":
		return "int"
	case "int", "uint", "pint", "nint":
		return "int"
	case "float":
		return "float"
	case "bool":
		return "bool"
	case "str", "utf8", "email", "tel", "url":
		return "str"
	case "bytes":
		return "bytes"
	case "raw":
		return "(str | bytes)"
	case "number":
		return "(int | float)"
	case "thing":
		if generic != "" {
			return "thing<" + normalizeSetTypeField(generic) + ">"
		}
		return "(thing | typed)"
	case "dict":
		if generic != "" {
			if k, v, ok := splitTopLevelColon(generic); ok {
				return "dict<" + normalizeSetTypeField(k) + ":" + normalizeSetTypeField(v) + ">"
			}
		}
		return "dict"
	case "any", "closure", "datetime", "enum", "error",
		"regex", "room", "task", "template", "timeval", "uuid", "nil":
		return name
	default:
		// Custom type or custom enum name
		return name
	}
}

// splitTopLevelColon splits "K:V" at the first ':' outside <>, [], {}.
func splitTopLevelColon(s string) (string, string, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<', '[', '{':
			depth++
		case '>', ']', '}':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return "", "", false
}

func parseSetEnumMembers(toks []lexer.Token, braceIdx int, ed *schema.EnumDef) {
	depth := 0
	for i := braceIdx; i < len(toks); i++ {
		switch toks[i].Kind {
		case lexer.LBrace, lexer.LParen, lexer.LBracket:
			depth++
			continue
		case lexer.RBrace:
			depth--
			if depth == 0 {
				return
			}
			continue
		case lexer.RParen, lexer.RBracket:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 1 {
			continue
		}
		// Match: <ident|string> : <expr>
		if (toks[i].Kind == lexer.Ident || toks[i].Kind == lexer.String) &&
			i+2 < len(toks) && toks[i+1].Kind == lexer.Colon {
			key := toks[i].Literal
			if toks[i].Kind == lexer.String {
				key = unquoteStringLiteral(key)
			}
			valTok := toks[i+2]
			if key == "" {
				continue
			}

			// Closures (`|...|` or `||`) are enum methods, not value members.
			if valTok.Kind == lexer.Pipe || valTok.Kind == lexer.Or {
				ed.Methods[key] = &schema.Callable{Name: key}
				i += 2
				continue
			}

			// First non-method member determines the enum's Type and Default.
			memberType := inferEnumLiteralType(valTok)
			if ed.Type == "" {
				ed.Type = memberType
				ed.Default = key
			}
			ed.Members[key] = valTok.Literal
			i++
		}
	}
}

func inferEnumLiteralType(tok lexer.Token) string {
	switch tok.Kind {
	case lexer.String:
		return "str"
	case lexer.Int:
		return "int"
	case lexer.Float:
		return "float"
	case lexer.LBrace:
		return "thing"
	default:
		return "any"
	}
}
