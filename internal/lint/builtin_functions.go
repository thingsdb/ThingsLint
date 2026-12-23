package lint

import (
	"fmt"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
	"github.com/thingsdb/ThingsLint/internal/types"
)

func checkBuiltinFunc(ifaces *schema.Interfaces, srcName string, call parser.Call) []Diagnostic {
	switch call.Name {
	case "task":
		return checkTaskCall(srcName, call)
	case "fut":
		return checkFutCall(srcName, call)
	case "datetime", "timeval":
		return checkDateTimeCall(srcName, call)
	case "export":
		if opts := lookupParamOptions(ifaces, call, 0); opts != nil {
			return checkOptionsMap(srcName, call, 0, "option", opts)
		}
	case "import", "json_dump":
		if opts := lookupParamOptions(ifaces, call, 1); opts != nil {
			return checkOptionsMap(srcName, call, 1, "option", opts)
		}
	case "mod_enum":
		return checkModEnum(srcName, call)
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
	// Note: if you want to distinguish `|| ...` (0-param literal) from `my_cb` (variable),
	// add an `IsClosureLiteral bool` flag on CallArg or check `closureArg.ClosureArity >= 0`.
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
		} else if call.Args[3].Type != "" && !types.IsCompatible(call.Args[3].Type, "str") {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'mod_enum' action 'ren' argument 4 (to): expected str, got %s", call.Args[3].Type),
			})
		}
	}
	return diags
}
