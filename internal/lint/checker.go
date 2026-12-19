package lint

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
)

type Diagnostic struct {
	Source  string
	Line    int
	Col     int
	Message string
}

func CheckAll(ifaces *schema.Interfaces, sources []schema.Source) []Diagnostic {
	var diags []Diagnostic
	for _, src := range sources {
		diags = append(diags, checkSource(ifaces, src)...)
	}
	return diags
}

func checkSource(ifaces *schema.Interfaces, src schema.Source) []Diagnostic {
	var diags []Diagnostic

	lookupReturn := func(name string) string {
		if ifaces.Builtins != nil {
			if f, ok := ifaces.Builtins.Functions[name]; ok {
				return f.Returns
			}
		}
		if ifaces.Procedures != nil {
			if proc, ok := ifaces.Procedures[name]; ok {
				return proc.Returns
			}
		}
		return ""
	}

	p, _ := parser.ParseWithTypes(src.Code, lookupReturn)
	for _, err := range p.Errors {
		diags = append(diags, Diagnostic{
			Source:  src.Name,
			Line:    err.Line,
			Col:     err.Col,
			Message: err.Message,
		})
	}

	for _, call := range p.Calls {
		var fn *schema.Callable
		if ifaces.Builtins != nil {
			if f, ok := ifaces.Builtins.Functions[call.Name]; ok {
				fn = f
			}
		}
		if fn == nil && ifaces.Procedures != nil {
			if proc, ok := ifaces.Procedures[call.Name]; ok {
				fn = proc
			}
		}

		if fn == nil {
			if !call.IsMethod {
				diags = append(diags, Diagnostic{
					Source:  src.Name,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("unknown function '%s'", call.Name),
				})
			}
			continue
		}

		argCount := len(call.Args)
		minArgs := 0
		for _, param := range fn.Params {
			if !param.Optional {
				minArgs++
			}
		}
		maxArgs := len(fn.Params)

		if argCount < minArgs || argCount > maxArgs {
			var expected string
			if minArgs == maxArgs {
				expected = fmt.Sprintf("%d", minArgs)
			} else {
				expected = fmt.Sprintf("%d to %d", minArgs, maxArgs)
			}
			diags = append(diags, Diagnostic{
				Source:  src.Name,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' expects %s argument(s), got %d", call.Name, expected, argCount),
			})
		} else {
			for i, arg := range call.Args {
				if arg.Type == "" {
					continue
				}
				expected := fn.Params[i].Type
				if !isTypeCompatible(arg.Type, expected) {
					diags = append(diags, Diagnostic{
						Source: src.Name,
						Line:   call.Line,
						Col:    call.Col,
						Message: fmt.Sprintf("'%s' argument %d (%s): expected %s, got %s",
							call.Name, i+1, fn.Params[i].Name, expected, arg.Type),
					})
				}
			}
		}

		if fn.WSE && !call.HasBang {
			diags = append(diags, Diagnostic{
				Source:  src.Name,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' has side-effects (wse); missing '!'", call.Name),
			})
		}
	}

	return diags
}

func isTypeCompatible(got, expected string) bool {
	expected = strings.TrimSpace(expected)
	if expected == "" || expected == "any" || got == expected {
		return true
	}
	if strings.HasPrefix(expected, "(") && strings.HasSuffix(expected, ")") {
		inner := expected[1 : len(expected)-1]
		for _, part := range strings.Split(inner, "|") {
			if isTypeCompatible(got, part) {
				return true
			}
		}
	}
	return false
}
