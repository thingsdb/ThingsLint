package lint

import (
	"maps"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/lexer"
	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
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
				parseSetTypeFields(toks, i+4, td.Fields)
			}
		case "del_type":
			deletedTypes = append(deletedTypes, name)
		case "new_enum":
			if ifaces.Enums == nil {
				ifaces.Enums = make(map[string]*schema.EnumDef)
			}
			if _, exists := ifaces.Enums[name]; !exists {
				ifaces.Enums[name] = &schema.EnumDef{
					Kind:    "enum",
					Name:    name,
					Members: make(map[string]any),
					Methods: make(map[string]*schema.Callable),
				}
			}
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
		}
	}

	// Apply deletions after additions/updates.
	for _, name := range deletedTypes {
		delete(ifaces.Types, name)
	}
}

// parseSetTypeFields extracts top-level key: 'type' pairs from a `{ ... }`
// token block starting at braceIdx.
func parseSetTypeFields(toks []lexer.Token, braceIdx int, fields map[string]string) {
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
		// Match: <ident|string> : <string>
		if (toks[i].Kind == lexer.Ident || toks[i].Kind == lexer.String) &&
			i+2 < len(toks) && toks[i+1].Kind == lexer.Colon && toks[i+2].Kind == lexer.String {
			key := toks[i].Literal
			if toks[i].Kind == lexer.String {
				key = unquoteStringLiteral(key)
			}
			val := unquoteStringLiteral(toks[i+2].Literal)
			if key != "" && val != "" {
				fields[key] = val
			}
			i += 2
		}
	}
}
