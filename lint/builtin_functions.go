package lint

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func checkBuiltinFunc(ifaces *schema.Interfaces, srcName string, call parser.Call, isCustomTypeFn func(name string) bool) []Diagnostic {
	switch call.Name {
	case "datetime", "timeval":
		return checkDateTimeCall(srcName, call)
	case "enum":
		return checkEnum(srcName, call)
	case "export":
		if opts := lookupParamOptions(ifaces, call, 0); opts != nil {
			return checkOptionsMap(srcName, call, 0, "option", opts, isCustomTypeFn)
		}
	case "fut":
		return checkFutCall(srcName, call)
	case "import", "json_dump":
		if opts := lookupParamOptions(ifaces, call, 1); opts != nil {
			return checkOptionsMap(srcName, call, 1, "option", opts, isCustomTypeFn)
		}
	case "mod_enum":
		return checkModEnum(srcName, call)
	case "mod_type":
		return checkModType(ifaces, srcName, call)
	case "new":
		return checkNew(srcName, call)
	case "new_procedure":
		return checkNewProcedure(srcName, call, isCustomTypeFn)
	case "new_type":
		return checkNewType(srcName, call)
	case "regex":
		return checkRegex(srcName, call)
	case "rename_enum":
		return checkRenameEnum(srcName, call)
	case "rename_type":
		return checkRenameType(srcName, call)
	case "run":
		return checkRun(srcName, call)
	case "set_enum":
		return checkSetEnum(srcName, call)
	case "set_type":
		return checkSetType(srcName, call)
	case "task":
		return checkTaskCall(srcName, call)
	}
	return nil
}

func checkFutCall(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 {
		return nil
	}
	var argsArg *parser.CallArg
	if len(call.Args) >= 2 {
		argsArg = &call.Args[1]
	}
	return checkClosureArgsMatch(srcName, call, call.Args[0], argsArg, 0)
}

func checkTaskCall(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 {
		return nil
	}
	switch call.Args[0].Type {
	case "int":
		if len(call.Args) > 1 {
			return []Diagnostic{{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: "'task' with an id (int) takes only 1 argument",
			}}
		}
		return nil
	case "datetime":
		if len(call.Args) < 2 {
			return []Diagnostic{{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: "'task' with a start time (datetime) requires a closure argument",
			}}
		}
		var argsArg *parser.CallArg
		if len(call.Args) >= 3 {
			argsArg = &call.Args[2]
		}
		return checkClosureArgsMatch(srcName, call, call.Args[1], argsArg, 1)
	}
	return nil
}

func checkClosureArgsMatch(srcName string, call parser.Call, closureArg parser.CallArg, argsArg *parser.CallArg, implicitArgs int) []Diagnostic {
	if closureArg.ClosureArity < 0 {
		return nil
	}
	if closureArg.Type != "closure" && closureArg.ClosureArity == 0 && closureArg.ClosureReturn == "" {
		return nil
	}
	// If it's a non-literal closure variable (e.g. task(start, my_cb, [1])), skip.
	explicitArgs := 0
	if argsArg != nil {
		if !argsArg.HasListLen {
			return nil
		}
		explicitArgs = argsArg.ListLen
	}
	// task(start, || { ... }) is valid when no args are passed.
	if closureArg.ClosureArity == 0 && explicitArgs == 0 {
		return nil
	}
	expected := implicitArgs + explicitArgs
	if closureArg.ClosureArity != expected {
		msg := fmt.Sprintf("'%s' closure expects %d parameter(s) to match %d argument(s), got %d",
			call.Name, expected, explicitArgs, closureArg.ClosureArity)
		if implicitArgs == 1 {
			msg = fmt.Sprintf("'%s' closure expects %d parameter(s) (1 for '%s' + %d arg(s)), got %d",
				call.Name, expected, call.Name, explicitArgs, closureArg.ClosureArity)
		}
		return []Diagnostic{{
			Code:    CodeClosureArityMismatch,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: msg,
		}}
	}
	return nil
}

func checkDateTimeCall(srcName string, call parser.Call) []Diagnostic {
	n := len(call.Args)
	if n == 0 {
		return nil
	}

	firstType := call.Args[0].Type
	switch firstType {
	case "float":
		if n > 1 {
			return []Diagnostic{{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' with a float timestamp takes only 1 argument, got %d", call.Name, n),
			}}
		}
		return nil

	case "str":
		if n > 2 {
			return []Diagnostic{{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' with a string takes 1 or 2 arguments (str, [fmt]), got %d", call.Name, n),
			}}
		}
		if n == 2 && call.Args[1].Type != "" && call.Args[1].Type != "any" && call.Args[1].Type != "str" {
			return []Diagnostic{{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' format argument must be str, got %s", call.Name, call.Args[1].Type),
			}}
		}
		return nil

	case "int":
		if n == 1 {
			// datetime(ts) / timeval(ts)
			return nil
		}
		if n < 3 {
			return []Diagnostic{{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' with year and month requires at least 3 arguments (year, month, day)", call.Name),
			}}
		}
		if n > 7 {
			return []Diagnostic{{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' accepts at most 7 arguments, got %d", call.Name, n),
			}}
		}

		// args[1] (month) and args[2] (day) must be int
		for i := 1; i <= 2; i++ {
			t := call.Args[i].Type
			if t != "" && t != "any" && t != "int" {
				return []Diagnostic{{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("'%s' argument %d must be int, got %s", call.Name, i+1, t),
				}}
			}
		}

		// args[3..5] may be int or a trailing str zone; args[6] must be str zone
		for i := 3; i < n; i++ {
			t := call.Args[i].Type
			if t == "" || t == "any" {
				continue
			}
			if i == 6 {
				if t != "str" {
					return []Diagnostic{{
						Code:    CodeTypeMismatch,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'%s' time zone argument must be str, got %s", call.Name, t),
					}}
				}
				continue
			}
			if t == "str" {
				if i != n-1 {
					return []Diagnostic{{
						Code:    CodeTypeMismatch,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'%s' time zone (str) must be the last argument", call.Name),
					}}
				}
				continue
			}
			if t != "int" {
				return []Diagnostic{{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("'%s' argument %d must be int or str (time zone), got %s", call.Name, i+1, t),
				}}
			}
		}
		return nil
	}

	return nil
}

func checkModEnum(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 || call.Args[1].Literal == "" {
		return nil // dynamic action variable
	}
	action := call.Args[1].Literal
	var diags []Diagnostic

	switch action {
	case "add", "mod":
		if len(call.Args) != 4 {
			diags = append(diags, Diagnostic{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_enum' action '%s' expects 4 arguments (enum, '%s', name, value), got %d", action, action, len(call.Args)),
			})
		}
	case "def", "del":
		if len(call.Args) != 3 {
			diags = append(diags, Diagnostic{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_enum' action '%s' expects 3 arguments (enum, '%s', name), got %d", action, action, len(call.Args)),
			})
		}
	case "ren":
		if len(call.Args) != 4 {
			diags = append(diags, Diagnostic{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_enum' action 'ren' expects 4 arguments (enum, 'ren', name, to), got %d", len(call.Args)),
			})
		} else if call.Args[3].Type != "" && !parser.IsCompatible(call.Args[3].Type, "str") {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_enum' action 'ren' argument 4 (to): expected str, got %s", formatType(call.Args[3].Type)),
			})
		}
	}
	return diags
}

func checkModType(ifaces *schema.Interfaces, srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 || call.Args[1].Literal == "" {
		return nil // dynamic action variable
	}
	action := call.Args[1].Literal
	var diags []Diagnostic

	expectArity := func(want int, sig string) bool {
		if len(call.Args) != want {
			diags = append(diags, Diagnostic{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_type' action '%s' expects %d arguments (%s), got %d", action, want, sig, len(call.Args)),
			})
			return false
		}
		return true
	}

	expectMinMaxArity := func(min, max int, sig string) bool {
		if len(call.Args) < min || len(call.Args) > max {
			diags = append(diags, Diagnostic{
				Code:    CodeWrongArity,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_type' action '%s' expects %d to %d arguments (%s), got %d", action, min, max, sig, len(call.Args)),
			})
			return false
		}
		return true
	}

	expectType := func(idx int, name, want string) {
		if got := call.Args[idx].Type; got != "" && !parser.IsCompatible(got, want) {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_type' action '%s' argument %d (%s): expected %s, got %s", action, idx+1, name, formatType(want), formatType(got)),
			})
		}
	}

	switch action {
	case "add":
		if expectMinMaxArity(4, 5, "type, 'add', name, definition[, init]") {
			expectType(2, "name", "str")
			expectType(3, "definition", "(str | closure)")
			// arg 5 (init) is optional 'any' (fixed value or callback)
		}
	case "mod":
		if expectMinMaxArity(4, 5, "type, 'mod', name, definition[, callback]") {
			expectType(2, "name", "str")
			expectType(3, "definition", "(str | closure)")
			if len(call.Args) == 5 {
				expectType(4, "callback", "closure")
			}
		}
	case "all":
		if expectArity(3, "type, 'all', callback") {
			expectType(2, "callback", "closure")
		}
	case "del":
		if expectArity(3, "type, 'del', name") {
			expectType(2, "name", "str")
		}
	case "hid", "idx", "wpo":
		if expectArity(3, "type, '"+action+"', mode") {
			expectType(2, "mode", "bool")
		}
	case "nro":
		if expectArity(4, "type, 'nro', property, callback") {
			expectType(2, "property", "str")
			expectType(3, "callback", "closure")
		}
	case "rel":
		if expectArity(4, "type, 'rel', property, to") {
			expectType(2, "property", "str")
			expectType(3, "to", "str")

			typeName := call.Args[0].Literal
			propName := call.Args[2].Literal
			toName := call.Args[3].Literal
			if typeName == "" || ifaces == nil {
				break
			}
			td := lookupTypeDef(ifaces, typeName)
			if td == nil {
				break
			}
			if propName != "" {
				fieldType, ok := td.Fields[propName]
				if !ok {
					diags = append(diags, Diagnostic{
						Code:    CodeModTypeSchema,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'mod_type' action 'rel': unknown field '%s' on type '%s'", propName, formatType(typeName)),
					})
					break
				}
				targetType, ok := relTargetType(fieldType)
				if !ok {
					diags = append(diags, Diagnostic{
						Code:    CodeTypeMismatch,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'mod_type' action 'rel': field '%s' on type '%s' must be set<T> or (T | nil), got %s", propName, formatType(typeName), fieldType),
					})
					break
				}
				if toName != "" {
					if targetTD := lookupTypeDef(ifaces, targetType); targetTD != nil {
						if _, ok := targetTD.Fields[toName]; !ok {
							diags = append(diags, Diagnostic{
								Code:    CodeModTypeSchema,
								Source:  srcName,
								Line:    call.Line,
								Col:     call.Col,
								Message: fmt.Sprintf("'mod_type' action 'rel': unknown target field '%s' on type '%s'", toName, formatType(targetType)),
							})
						}
					}
				}
			}
		}
	case "ren":
		if expectArity(4, "type, 'ren', name, to") {
			expectType(2, "name", "str")
			expectType(3, "to", "str")
		}
	case "row":
		if expectArity(3, "type, 'row', columns") {
			expectType(2, "columns", "(list<str> | tuple<str> | nil)")

			typeName := call.Args[0].Literal
			if typeName == "" || ifaces == nil || len(call.Args[2].StringItems) == 0 {
				break
			}
			td := lookupTypeDef(ifaces, typeName)
			if td == nil {
				break
			}
			for _, col := range call.Args[2].StringItems {
				_, isField := td.Fields[col]
				_, isMethod := td.Methods[col]
				if !isField && !isMethod {
					diags = append(diags, Diagnostic{
						Code:    CodeModTypeSchema,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'mod_type' action 'row': unknown field or method '%s' on type '%s'", col, formatType(typeName)),
					})
				}
			}
		}
	}

	return diags
}

// relTargetType extracts T from set<T> or (T | nil) / (nil | T).
// It returns ("", false) for plain T or any other type.
func relTargetType(fieldType string) (string, bool) {
	t := strings.TrimSpace(fieldType)
	if base, args := parser.SplitGeneric(t); base == "set" && len(args) == 1 {
		return strings.TrimSpace(args[0]), true
	}
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		parts := parser.SplitOnTopLevel(t[1:len(t)-1], '|')
		if len(parts) == 2 {
			a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			if a == "nil" && b != "nil" {
				return b, true
			}
			if b == "nil" && a != "nil" {
				return a, true
			}
		}
	}
	return "", false
}

func checkNew(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 || call.Args[0].Literal == "" {
		return nil
	}
	typeName := call.Args[0].Literal
	suggestion := typeName + "{}"
	if len(call.Args) >= 2 {
		suggestion = typeName + "{...}"
	}
	return []Diagnostic{
		{
			Code:    CodePreferDirectSyntax,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("avoid 'new(%q, ...)' with a string literal; use '%s' instead", typeName, suggestion),
		},
	}
}

func checkEnum(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 || call.Args[0].Literal == "" {
		return nil
	}
	enumName := call.Args[0].Literal
	suggestion := enumName + "()"
	if len(call.Args) == 2 {
		suggestion = enumName + "(...)"
	}
	return []Diagnostic{
		{
			Code:    CodePreferDirectSyntax,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("avoid 'enum(%q, ...)' with a string literal; use '%s' instead", enumName, suggestion),
		},
	}
}

func checkRun(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 || call.Args[0].Literal == "" {
		return nil
	}
	procedureName := call.Args[0].Literal
	suggestion := procedureName + "()"
	if len(call.Args) >= 2 {
		suggestion = procedureName + "(...)"
	}
	return []Diagnostic{
		{
			Code:    CodePreferDirectSyntax,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("avoid 'run(%q, ...)' with a string literal; use '%s' instead", procedureName, suggestion),
		},
	}
}

var typeNameRe = regexp.MustCompile(`^[A-Z_][A-Za-z0-9_]{0,254}$`)

func checkNewType(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 || call.Args[0].Literal == "" {
		return nil // dynamic name variable
	}
	name := call.Args[0].Literal
	if typeNameRe.MatchString(name) {
		return nil
	}

	var reason string
	switch {
	case len(name) > 255:
		reason = "must be at most 255 characters"
	case name[0] >= 'a' && name[0] <= 'z':
		reason = "cannot start with a lowercase letter"
	default:
		reason = "must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'"
	}

	return []Diagnostic{
		{
			Code:    CodeInvalidName,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("'new_type' invalid type name %q: %s", name, reason),
		},
	}
}

func checkRenameType(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 || call.Args[1].Literal == "" {
		return nil // dynamic name variable
	}
	name := call.Args[1].Literal
	if typeNameRe.MatchString(name) {
		return nil
	}

	var reason string
	switch {
	case len(name) > 255:
		reason = "must be at most 255 characters"
	case name[0] >= 'a' && name[0] <= 'z':
		reason = "cannot start with a lowercase letter"
	default:
		reason = "must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'"
	}

	return []Diagnostic{
		{
			Code:    CodeInvalidName,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("'rename_type' invalid type name %q: %s", name, reason),
		},
	}
}

func checkRenameEnum(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 || call.Args[1].Literal == "" {
		return nil // dynamic name variable
	}
	name := call.Args[1].Literal
	if typeNameRe.MatchString(name) {
		return nil
	}

	var reason string
	switch {
	case len(name) > 255:
		reason = "must be at most 255 characters"
	case name[0] >= 'a' && name[0] <= 'z':
		reason = "cannot start with a lowercase letter"
	default:
		reason = "must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'"
	}

	return []Diagnostic{
		{
			Code:    CodeInvalidName,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("'rename_enum' invalid enum name %q: %s", name, reason),
		},
	}
}

func checkRegex(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 || call.Args[0].Literal == "" {
		return nil // dynamic pattern, e.g. regex(pat)
	}
	pat := call.Args[0].Literal
	escaped := strings.ReplaceAll(pat, "/", `\/`)
	var diags []Diagnostic

	diags = append(diags, Diagnostic{
		Code:    CodePreferDirectSyntax,
		Source:  srcName,
		Line:    call.Line,
		Col:     call.Col,
		Message: fmt.Sprintf("avoid 'regex(%q)' with a string literal; use '/%s/' instead", pat, escaped),
	})

	if err := validateRegex(pat); err != nil {
		diags = append(diags, Diagnostic{
			Code:    CodeInvalidRegex,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("invalid regex pattern %q: %v", pat, err),
		})
	}
	return diags
}

func checkSetEnum(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 {
		return nil
	}
	name := call.Args[0].Literal
	var diags []Diagnostic
	if !typeNameRe.MatchString(name) {
		var reason string
		switch {
		case len(name) == 0:
			reason = "cannot be empty"
		case len(name) > 255:
			reason = "must be at most 255 characters"
		case name[0] >= 'a' && name[0] <= 'z':
			reason = "cannot start with a lowercase letter"
		default:
			reason = "must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'"
		}

		diags = append(diags, Diagnostic{
			Code:    CodeInvalidName,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("'set_enum' invalid enum name %q: %s", name, reason),
		})
	}

	fields, ok := parser.ParseInlineThingFields(call.Args[1].Type)
	if !ok {
		return diags
	}

	names := make([]string, 0, len(fields))
	for k := range fields {
		names = append(names, k)
	}
	sort.Strings(names)

	var firstName, firstType string
	for _, fieldName := range names {
		typ := fields[fieldName]
		if typ == "" || typ == "any" {
			return diags
		}
		// Methods (closures) are allowed on enums alongside value members.
		if typ == "closure" || strings.HasPrefix(typ, "closure(") {
			continue
		}
		if firstType == "" {
			firstName, firstType = fieldName, typ
			continue
		}
		if !parser.IsCompatible(typ, firstType) && !parser.IsCompatible(firstType, typ) {
			diags = append(diags, Diagnostic{
				Code:   CodeTypeMismatch,
				Source: srcName,
				Line:   call.Line,
				Col:    call.Col,
				Message: fmt.Sprintf(
					"'set_enum' members must all have the same type: '%s' is %s, expected %s (matching '%s')",
					fieldName, typ, firstType, firstName,
				),
			})
		}
	}

	return diags
}

func checkSetType(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 || call.Args[0].Literal == "" {
		return nil // dynamic name variable
	}
	name := call.Args[0].Literal
	if typeNameRe.MatchString(name) {
		return nil
	}

	var reason string
	switch {
	case len(name) > 255:
		reason = "must be at most 255 characters"
	case name[0] >= 'a' && name[0] <= 'z':
		reason = "cannot start with a lowercase letter"
	default:
		reason = "must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'"
	}

	return []Diagnostic{
		{
			Code:    CodeInvalidName,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("'set_type' invalid type name %q: %s", name, reason),
		},
	}
}

func isMsgpackCompatibleInputType(typeExpr string, isCustomTypeFn func(name string) bool) bool {
	t := strings.TrimSpace(typeExpr)
	if t == "" {
		return true
	}

	// Thing/wrap literal annotation, e.g. {tag:str,count:int}
	if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") {
		return true
	}

	// Nullable shorthand, e.g. str? or list<str>?
	if strings.HasSuffix(t, "?") {
		t = strings.TrimSpace(strings.TrimSuffix(t, "?"))
	}

	// Generic container, e.g. list<str>
	base := t
	if idx := strings.IndexByte(t, '<'); idx >= 0 {
		base = strings.TrimSpace(t[:idx])
	}

	switch base {
	case "any", "nil", "bool", "int", "float", "str", "bytes", "thing", "list", "tuple":
		return true
	}

	if isCustomTypeFn != nil && isCustomTypeFn(base) {
		return false
	}
	return false
}

func checkNewProcedure(srcName string, call parser.Call, isCustomTypeFn func(name string) bool) []Diagnostic {
	var closureArg *parser.CallArg
	for i := range call.Args {
		arg := &call.Args[i]
		if arg.Type == "closure" || len(arg.ClosureParams) > 0 || arg.ClosureArity >= 0 || arg.ClosureReturn != "" {
			closureArg = arg
			break
		}
	}
	if closureArg == nil || len(closureArg.ClosureParams) == 0 {
		return nil
	}

	var diags []Diagnostic
	for _, param := range closureArg.ClosureParams {
		if !param.HasExplicitType {
			continue
		}
		typeExpr := strings.TrimSpace(param.TypeExpr)
		if typeExpr == "" {
			continue
		}
		if !isMsgpackCompatibleInputType(typeExpr, isCustomTypeFn) {
			line, col := param.Line, param.Col
			if line == 0 {
				line, col = call.Line, call.Col
			}
			diags = append(diags, Diagnostic{
				Code:   CodeNonMsgpackInput, // or your existing warning code
				Source: srcName,
				Line:   line,
				Col:    col,
				Message: fmt.Sprintf(
					"procedure parameter '%s' has non-msgpack input type '%s' (cannot be received from external calls); consider `new_func(..)` for internal calls",
					param.Name,
					typeExpr,
				),
			})
		}
	}
	return diags
}
