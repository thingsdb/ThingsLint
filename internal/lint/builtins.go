package lint

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
	"github.com/thingsdb/ThingsLint/internal/types"
)

func checkBuiltinMethod(ifaces *schema.Interfaces, srcName string, call parser.Call) []Diagnostic {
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
			if call.Args[0].ClosureReturn != "" && !types.IsCompatible(call.Args[0].ClosureReturn, "int") {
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
				if third := call.Args[2].Type; third != "" && !types.IsCompatible(third, "str") {
					return []Diagnostic{{
						Code:    CodeTypeMismatch,
						Source:  srcName,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("'emit' argument 3 (event): expected str, got %s", third),
					}}
				}
			} else if second != "" && !types.IsCompatible(second, "str") {
				return []Diagnostic{{
					Code:    CodeTypeMismatch,
					Source:  srcName,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("'emit' argument 2 (event_or_flags): expected (str | int), got %s", second),
				}}
			}
		}
	case "replace":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base == "datetime" || base == "timeval" {
			return checkDateTimeReplace(srcName, call)
		}
		if base != "str" || len(call.Args) < 2 {
			return nil
		}
		var diags []Diagnostic
		// Rule 1: replacement closure must return str
		if call.Args[1].ClosureArity > 0 || call.Args[1].Type == "closure" || strings.HasPrefix(call.Args[1].Type, "closure(") {
			if ret := call.Args[1].ClosureReturn; ret != "" && !types.IsCompatible(ret, "str") {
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
	case "move":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "datetime" && base != "timeval" {
			return nil
		}
		return checkTimeUnit(srcName, call)
	case "again_in":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "task" {
			return nil
		}
		return checkTimeUnit(srcName, call)
	case "search":
		base, _ := parser.SplitGeneric(call.Receiver)
		if base != "thing" && base != "typed" {
			if _, isCustomType := ifaces.Types[base]; !isCustomType {
				return nil
			}
		}
		return checkThingSearch(srcName, call)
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

func isBuiltinCollectionMutator(call parser.Call) bool {
	if !call.IsMethod {
		return false
	}
	base, _ := parser.SplitGeneric(call.Receiver)
	return base == "list" || base == "set" || base == "dict"
}

// specializeElemType narrows "any" to the receiver's element type for
// built-in methods that must match a restricted collection's type (e.g. list<User>.push).
func specializeElemType(recv, method, expected string) string {
	if expected != "any" {
		return expected
	}
	base, genArgs := parser.SplitGeneric(recv)
	if len(genArgs) != 1 {
		return expected
	}
	switch base {
	case "list":
		switch method {
		case "push", "unshift":
			return genArgs[0]
		}
	case "set":
		switch method {
		case "add":
			return genArgs[0]
		}
	}
	return expected
}

var validTimeUnits = map[string]bool{
	"years":   true,
	"months":  true,
	"weeks":   true,
	"days":    true,
	"hours":   true,
	"minutes": true,
	"seconds": true,
}

func checkTimeUnit(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 || call.Args[0].Literal == "" {
		return nil
	}
	unit := call.Args[0].Literal
	if !validTimeUnits[unit] {
		return []Diagnostic{{
			Code:    CodeTypeMismatch,
			Source:  srcName,
			Line:    call.Line,
			Col:     call.Col,
			Message: fmt.Sprintf("'%s' invalid unit '%s' (expected one of: years, months, weeks, days, hours, minutes, seconds)", call.Name, unit),
		}}
	}
	return nil
}

var validDateTimeReplaceFields = map[string]bool{
	"year":   true,
	"month":  true,
	"day":    true,
	"hour":   true,
	"minute": true,
	"second": true,
}

func checkDateTimeReplace(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) == 0 {
		return nil
	}
	t := strings.TrimSpace(call.Args[0].Type)
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return nil
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if inner == "" {
		return nil
	}

	var diags []Diagnostic
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		idx := strings.IndexByte(entry, ':')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(entry[:idx])
		if key == "" {
			continue
		}
		if !validDateTimeReplaceFields[key] {
			diags = append(diags, Diagnostic{
				Code:    CodeUnknownProperty,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'replace' unknown field '%s' on %s (expected one of: year, month, day, hour, minute, second)", key, call.Receiver),
			})
			continue
		}
		val := strings.TrimSpace(entry[idx+1:])
		if val != "" && !types.IsCompatible(val, "int") {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'replace' field '%s' on %s: expected int, got %s", key, call.Receiver, val),
			})
		}
	}
	return diags
}

var validThingSearchOptions = map[string]bool{
	"deep":  true,
	"limit": true,
}

func checkThingSearch(srcName string, call parser.Call) []Diagnostic {
	if len(call.Args) < 2 {
		return nil
	}
	t := strings.TrimSpace(call.Args[1].Type)
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return nil
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if inner == "" {
		return nil
	}

	var diags []Diagnostic
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		idx := strings.IndexByte(entry, ':')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(entry[:idx])
		if key == "" {
			continue
		}
		if !validThingSearchOptions[key] {
			diags = append(diags, Diagnostic{
				Code:    CodeUnknownProperty,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'search' unknown option '%s' on %s (expected one of: deep, limit)", key, call.Receiver),
			})
			continue
		}
		val := strings.TrimSpace(entry[idx+1:])
		if val != "" && !types.IsCompatible(val, "int") {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'search' option '%s' on %s: expected int, got %s", key, call.Receiver, val),
			})
		}
	}
	return diags
}
