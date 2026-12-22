package lint

import (
	"fmt"

	"github.com/thingsdb/ThingsLint/internal/parser"
)

func checkBuiltinFunc(srcName string, call parser.Call) []Diagnostic {
	switch call.Name {
	case "task":
		return checkTaskCall(srcName, call)
	case "fut":
		return checkFutCall(srcName, call)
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
