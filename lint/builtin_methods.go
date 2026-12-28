package lint

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func checkBuiltinMethod(ifaces *schema.Interfaces, srcName string, call parser.Call, isCustomTypeFn func(name string) bool) []Diagnostic {
	switch call.Name {
	case "sort":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "list" && base != "tuple" {
			return nil
		}
		var diags []Diagnostic
		if len(call.Args) == 2 {
			if call.Args[0].Type == "bool" {
				diags = append(diags, Diagnostic{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: "'sort' cannot take a second argument when the first argument is a bool",
				})
			} else if call.Args[0].ClosureArity == 2 {
				diags = append(diags, Diagnostic{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: "'sort' cannot use the 'reverse' argument with a 2-argument comparator closure",
				})
			}
		}
		if len(call.Args) >= 1 && call.Args[0].ClosureArity == 2 {
			if call.Args[0].ClosureReturn != "" && !parser.IsCompatible(call.Args[0].ClosureReturn, "int") {
				diags = append(diags, Diagnostic{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("'sort' 2-argument comparator closure must return int, got %s", call.Args[0].ClosureReturn),
				})
			}
		}
		return diags
	case "emit":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "room" || len(call.Args) == 0 {
			return nil
		}
		first := call.Args[0].Type
		if first == "" || first == "any" {
			return nil
		}
		// .emit(deep, ...)
		if first == "int" {
			if len(call.Args) < 2 {
				return []Diagnostic{{
					Code:    CodeWrongArity,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: "'emit' with a 'deep' argument requires an event name",
				}}
			}
			second := call.Args[1].Type
			if second == "int" {
				// .emit(deep, flags, event, ...)
				if len(call.Args) < 3 {
					return []Diagnostic{{
						Code:    CodeWrongArity,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: "'emit' with 'deep' and 'flags' arguments requires an event name",
					}}
				}
				if third := call.Args[2].Type; third != "" && !parser.IsCompatible(third, "str") {
					return []Diagnostic{{
						Code:    CodeTypeMismatch,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'emit' argument 3 (event): expected str, got %s", formatType(third)),
					}}
				}
			} else if second != "" && !parser.IsCompatible(second, "str") {
				return []Diagnostic{{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("'emit' argument 2 (event_or_flags): expected (str | int), got %s", formatType(second)),
				}}
			}
		}
	case "replace":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base == "datetime" || base == "timeval" {
			if opts := lookupParamOptions(ifaces, call, 0); opts != nil {
				return checkOptionsMap(srcName, call, 0, "property", opts, isCustomTypeFn)
			}
		}
		if base != "str" || len(call.Args) < 2 {
			return nil
		}
		var diags []Diagnostic
		// Rule 1: replacement closure must return str
		if call.Args[1].ClosureArity > 0 || call.Args[1].Type == "closure" || strings.HasPrefix(call.Args[1].Type, "closure(") {
			if ret := call.Args[1].ClosureReturn; ret != "" && !parser.IsCompatible(ret, "str") {
				diags = append(diags, Diagnostic{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("'replace' replacement closure must return str, got %s", ret),
				})
			}
		}
		// Rule 2: negative limit is not allowed with a regex pattern
		if len(call.Args) >= 3 && call.Args[0].Type == "regex" && strings.HasPrefix(call.Args[2].Literal, "-") {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: "'replace' cannot use a negative limit with a regex pattern",
			})
		}
		return diags
	case "split":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "str" || len(call.Args) != 2 {
			return nil
		}
		if call.Args[0].Type == "int" {
			return []Diagnostic{{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: "'split' cannot take a second argument when the first argument is a limit (int)",
			}}
		}
		return nil
	case "search":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "thing" && base != "typed" {
			if _, isCustomType := ifaces.Types[base]; !isCustomType {
				return nil
			}
		}
		if opts := lookupParamOptions(ifaces, call, 1); opts != nil {
			return checkOptionsMap(srcName, call, 1, "option", opts, isCustomTypeFn)
		}
	case "wrap":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "thing" && base != "typed" {
			if len(call.Args) > 0 && call.Args[0].Literal != "" {
				target := call.Args[0].Literal
				if lookupTypeDef(ifaces, target) == nil {
					return []Diagnostic{{
						Code:    CodeUnknownWrapTarget,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("unknown wrap target type '%s'", target),
					}}
				}
			}
		}
	}
	return nil
}

func isCollectionMutatorName(name string) bool {
	switch name {
	case "extend_unique", "extend", "fill", "pop", "push", "shift", "splice", "unshift", "add":
		return true
	default:
		return false
	}
}

func isBuiltinCollectionMutator(call parser.Call) bool {
	if !call.IsMethod || !isCollectionMutatorName(call.Name) {
		return false
	}
	base, _ := parser.SplitGeneric(call.Receiver)
	return base == "list" || base == "set" || base == "dict"
}

func isAnyOrNilOnlyUnion(typ string) bool {
	for _, candidate := range []string{typ, formatType(typ)} {
		trimmed := strings.TrimSpace(candidate)
		switch trimmed {
		case "", "any", "(any)", "nil", "(nil)":
			return true
		}
		if members, ok := parser.UnwrapUnion(trimmed); ok && len(members) > 0 {
			allMatch := true
			for _, m := range members {
				if !isAnyOrNilOnlyUnion(m) {
					allMatch = false
					break
				}
			}
			if allMatch {
				return true
			}
		}
	}
	return false
}

func specializeElemType(recv, method, expected string) string {
	base, genArgs := parser.SplitGeneric(recv)
	if len(genArgs) != 1 {
		return expected
	}
	switch base {
	case "list":
		if expected == "any" {
			switch method {
			case "push", "unshift":
				return genArgs[0]
			}
		}
	case "set":
		if method == "add" && (expected == "any" || expected == "(thing | typed)") {
			return genArgs[0]
		}
	}
	return expected
}
