package lint

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
	"github.com/thingsdb/ThingsLint/internal/types"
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

	lookupMethodReturn := func(recv, name string) string {
		if m := lookupMethod(ifaces, recv, name); m != nil {
			return m.Returns
		}
		return ""
	}

	expectedRet, initVars, isWSE, isCallable := sourceMeta(ifaces, src)

	p, _ := parser.ParseWithOptions(src.Code, parser.Options{
		ReturnTypeFn:       lookupReturn,
		MethodReturnTypeFn: lookupMethodReturn,
		PropTypeFn: func(recv, name string) string {
			typ, _ := lookupProp(ifaces, recv, name)
			return typ
		},
		ExpectedReturn: expectedRet,
		InitialVars:    initVars,
		RootType:       rootReceiverName(ifaces.Root),
	})

	for _, prop := range p.Props {
		if prop.Receiver == "$root" {
			if _, ok := lookupProp(ifaces, prop.Receiver, prop.Name); !ok {
				diags = append(diags, Diagnostic{
					Source:  src.Name,
					Line:    prop.Line,
					Col:     prop.Col,
					Message: fmt.Sprintf("unknown property '%s' on root thing", prop.Name),
				})
			}
			continue
		}
		base := prop.Receiver
		if idx := strings.IndexByte(base, '<'); idx >= 0 {
			base = base[:idx]
		}
		if lookupTypeDef(ifaces, base) == nil {
			continue
		}
		if _, ok := lookupProp(ifaces, prop.Receiver, prop.Name); !ok {
			diags = append(diags, Diagnostic{
				Source:  src.Name,
				Line:    prop.Line,
				Col:     prop.Col,
				Message: fmt.Sprintf("unknown property '%s' on type '%s'", prop.Name, prop.Receiver),
			})
		} else if prop.IsAssign && isReadOnlyProp(ifaces, prop.Receiver, prop.Name) {
			diags = append(diags, Diagnostic{
				Source:  src.Name,
				Line:    prop.Line,
				Col:     prop.Col,
				Message: fmt.Sprintf("cannot assign to read-only property '%s' on type '%s'", prop.Name, prop.Receiver),
			})
		}
	}

	for _, b := range p.BinOps {
		if _, ok := checkBinOp(b.Op, b.Left, b.Right); !ok {
			diags = append(diags, Diagnostic{
				Source:  src.Name,
				Line:    b.Line,
				Col:     b.Col,
				Message: fmt.Sprintf("`%s` not supported between `%s` and `%s`", b.Op, b.Left, b.Right),
			})
		}
	}
	for _, rc := range p.ReturnChecks {
		if !types.IsCompatible(rc.Got, rc.Expected) {
			diags = append(diags, Diagnostic{
				Source:  src.Name,
				Line:    rc.Line,
				Col:     rc.Col,
				Message: fmt.Sprintf("closure return type mismatch: expected %s, got %s", rc.Expected, rc.Got),
			})
		}
	}
	for _, err := range p.Errors {
		diags = append(diags, Diagnostic{
			Source:  src.Name,
			Line:    err.Line,
			Col:     err.Col,
			Message: err.Message,
		})
	}
	for _, inst := range p.TypeInsts {
		// Wrap-only types cannot be instantiated directly.
		if ifaces.WPOTypes != nil {
			if _, isWPO := ifaces.WPOTypes[inst.Name]; isWPO {
				diags = append(diags, Diagnostic{
					Source:  src.Name,
					Line:    inst.Line,
					Col:     inst.Col,
					Message: fmt.Sprintf("cannot instantiate wrap-only type '%s' directly (use .wrap('%s') instead)", inst.Name, inst.Name),
				})
				continue
			}
		}

		// Regular type: validate field names against typ.Fields.
		if ifaces.Types != nil {
			if typ, ok := ifaces.Types[inst.Name]; ok && typ.Fields != nil {
				for _, k := range inst.Keys {
					if typ.IDField != "" && k.Name == typ.IDField {
						diags = append(diags, Diagnostic{
							Source:  src.Name,
							Line:    k.Line,
							Col:     k.Col,
							Message: fmt.Sprintf("cannot set id field '%s' on type '%s' directly", k.Name, inst.Name),
						})
						continue
					}
					if _, exists := typ.Fields[k.Name]; !exists {
						diags = append(diags, Diagnostic{
							Source:  src.Name,
							Line:    k.Line,
							Col:     k.Col,
							Message: fmt.Sprintf("unknown field '%s' on type '%s'", k.Name, inst.Name),
						})
					}
				}
				continue
			}
		}

		// Enum: validate member names against en.Members.
		if ifaces.Enums != nil {
			if en, ok := ifaces.Enums[inst.Name]; ok && en.Members != nil {
				for _, k := range inst.Keys {
					if _, exists := en.Members[k.Name]; !exists {
						diags = append(diags, Diagnostic{
							Source:  src.Name,
							Line:    k.Line,
							Col:     k.Col,
							Message: fmt.Sprintf("unknown member '%s' on enum '%s'", k.Name, inst.Name),
						})
					}
				}
				continue
			}
		}
	}
	for _, call := range p.Calls {
		var fn *schema.Callable
		if call.IsMethod {
			if call.Name == "wrap" && len(call.Args) > 0 && call.Args[0].Literal != "" {
				target := call.Args[0].Literal
				if lookupTypeDef(ifaces, target) == nil {
					diags = append(diags, Diagnostic{
						Source:  src.Name,
						Line:    call.Line,
						Col:     call.Col,
						Message: fmt.Sprintf("unknown wrap target type '%s'", target),
					})
				}
			}
			if call.Receiver == "" || call.Receiver == "any" {
				continue // unknown receiver type; skip method lookup to avoid false positives
			}
			fn = lookupMethod(ifaces, call.Receiver, call.Name)
			if fn == nil {
				diags = append(diags, Diagnostic{
					Source:  src.Name,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("unknown method '%s' on type '%s'", call.Name, call.Receiver),
				})
				continue
			}
		} else {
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
				diags = append(diags, Diagnostic{
					Source:  src.Name,
					Line:    call.Line,
					Col:     call.Col,
					Message: fmt.Sprintf("unknown function '%s'", call.Name),
				})
				continue
			}
		}
		params := fn.Params
		if call.IsMethod && isCustomTypeOrEnum(ifaces, call.Receiver) && len(params) > 0 {
			params = params[1:]
		}
		minArgs, maxArgs := paramArity(params)

		argCount := len(call.Args)

		hasMax := maxArgs >= 0
		if argCount < minArgs || (hasMax && argCount > maxArgs) {
			var expected string
			if !hasMax {
				expected = fmt.Sprintf("at least %d", minArgs)
			} else if minArgs == maxArgs {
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
				paramIdx := i
				if paramIdx >= len(params) {
					paramIdx = len(params) - 1 // clamp to the variadic param
				}

				expected := specializeElemType(call.Receiver, call.Name, params[paramIdx].Type)
				if !types.IsCompatible(arg.Type, expected) {
					diags = append(diags, Diagnostic{
						Source: src.Name,
						Line:   call.Line,
						Col:    call.Col,
						Message: fmt.Sprintf("'%s' argument %d (%s): expected %s, got %s",
							call.Name, i+1, params[paramIdx].Name, expected, arg.Type),
					})
				}
			}
		}
	}

	hasAnyWSE := false
	for _, call := range p.Calls {
		if call.InFuture {
			continue
		}
		fn, isBuiltin := lookupCallable(ifaces, call)
		if fn == nil || !fn.WSE {
			continue
		}
		// Built-in list/set/dict mutators on a plain var (arr.push(1)) are NOT WSE.
		if isBuiltin && isBuiltinCollectionMutator(call) && !call.IsChained {
			continue
		}
		if call.HasBang || isBuiltin {
			hasAnyWSE = true
			break
		}
	}

	// Pass 2: Validate each call's WSE rules.
	for _, call := range p.Calls {
		if call.InFuture {
			continue // future(|| { ... }) starts its own async change
		}
		fn, isBuiltin := lookupCallable(ifaces, call)
		if fn == nil || !fn.WSE {
			continue
		}
		// Built-ins never require '!'.
		if isBuiltin {
			continue
		}
		// Custom procedure or method:
		if isCallable && !isWSE && !hasAnyWSE {
			diags = append(diags, Diagnostic{
				Source: src.Name,
				Line:   call.Line,
				Col:    call.Col,
				Message: fmt.Sprintf(
					"cannot call wse '%s' inside non-wse %s (append '!' to make it a wse)",
					call.Name,
					src.Name,
				),
			})
		} else if !call.HasBang && !hasAnyWSE {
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

func lookupMethod(ifaces *schema.Interfaces, recv, name string) *schema.Callable {
	if recv == "" {
		return nil
	}
	// Strip generic parameters if present (e.g. "list<int>" -> "list")
	base := recv
	if idx := strings.IndexByte(recv, '<'); idx >= 0 {
		base = recv[:idx]
	}

	if ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
		if bt, ok := ifaces.Builtins.Types[base]; ok && bt.Methods != nil {
			if m, ok := bt.Methods[name]; ok {
				return m
			}
		}
	}
	if typ := lookupTypeDef(ifaces, base); typ != nil && typ.Methods != nil {
		if m, ok := typ.Methods[name]; ok {
			return m
		}
	}
	if ifaces.Enums != nil {
		if en, ok := ifaces.Enums[base]; ok && en.Methods != nil {
			if m, ok := en.Methods[name]; ok {
				return m
			}
		}
	}
	return nil
}

func rootReceiverName(root *schema.Root) string {
	if root == nil {
		return ""
	}
	if root.Kind == "type" && root.Name != "" {
		return root.Name
	}
	if root.Kind == "thing" {
		return "$root"
	}
	return ""
}

func lookupProp(ifaces *schema.Interfaces, recv, name string) (string, bool) {
	if recv == "" {
		return "", false
	}
	if recv == "$root" && ifaces.Root != nil && ifaces.Root.Kind == "thing" {
		// Restricted thing: any key is valid, value has the restricted type.
		if ifaces.Root.Type != "" {
			return ifaces.Root.Type, true
		}
		// Normal thing: only known keys are valid.
		if ifaces.Root.Keys != nil {
			fieldType, exists := ifaces.Root.Keys[name]
			return fieldType, exists
		}
		return "", false
	}
	base := recv
	if idx := strings.IndexByte(recv, '<'); idx >= 0 {
		base = recv[:idx]
	}
	typ := lookupTypeDef(ifaces, base)
	if typ == nil || typ.Fields == nil {
		return "", false
	}
	fieldType, exists := typ.Fields[name]
	return fieldType, exists
}

func sourceMeta(ifaces *schema.Interfaces, src schema.Source) (expectedReturn string, initVars map[string]string, isWSE bool, isCallable bool) {
	if src.IsFile {
		return "", nil, false, false
	}
	initVars = map[string]string{}

	addParams := func(params []schema.Param) {
		for _, param := range params {
			if param.Name != "" && param.Type != "" {
				initVars[param.Name] = param.Type
			}
		}
	}

	switch {
	case strings.HasPrefix(src.Name, "procedure:"):
		name := strings.TrimPrefix(src.Name, "procedure:")
		if ifaces.Procedures != nil {
			if proc, ok := ifaces.Procedures[name]; ok {
				addParams(proc.Params)
				return proc.Returns, initVars, proc.WSE, true
			}
		}
	case strings.HasPrefix(src.Name, "type:"):
		rest := strings.TrimPrefix(src.Name, "type:")
		owner, name, ok := strings.Cut(rest, ".")
		if ok {
			if typ := lookupTypeDef(ifaces, owner); typ != nil && typ.Methods != nil {
				if m, ok := typ.Methods[name]; ok {
					initVars["this"] = owner
					addParams(m.Params)
					return m.Returns, initVars, m.WSE, true
				}
			}
		}
	case strings.HasPrefix(src.Name, "enum:"):
		rest := strings.TrimPrefix(src.Name, "enum:")
		owner, name, ok := strings.Cut(rest, ".")
		if ok && ifaces.Enums != nil {
			if en, ok := ifaces.Enums[owner]; ok && en.Methods != nil {
				if m, ok := en.Methods[name]; ok {
					initVars["this"] = owner
					addParams(m.Params)
					return m.Returns, initVars, m.WSE, true
				}
			}
		}
	}
	return "", nil, false, false
}

func lookupTypeDef(ifaces *schema.Interfaces, name string) *schema.TypeDef {
	if ifaces.Types != nil {
		if typ, ok := ifaces.Types[name]; ok {
			return typ
		}
	}
	if ifaces.WPOTypes != nil {
		if typ, ok := ifaces.WPOTypes[name]; ok {
			return typ
		}
	}
	return nil
}

func paramArity(params []schema.Param) (minArgs, maxArgs int) {
	maxArgs = len(params)
	for _, p := range params {
		if !p.Optional {
			minArgs++
		}
		if p.Variadic {
			maxArgs = -1 // unbounded
		}
	}
	return minArgs, maxArgs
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

func checkBinOp(op, left, right string) (string, bool) {
	// Skip when either side is unknown or dynamic.
	if left == "" || right == "" || left == "any" || right == "any" {
		return "any", true
	}

	isNum := func(t string) bool { return t == "int" || t == "float" }
	isSet := func(t string) bool {
		base, _ := parser.SplitGeneric(t)
		return base == "set"
	}

	switch op {
	case "+":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		if left == "str" && right == "str" {
			return "str", true
		}
		if left == "bytes" && right == "bytes" {
			return "bytes", true
		}
		return "", false

	case "-":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		if isSet(left) && isSet(right) {
			return left, true
		}
		return "", false

	case "*":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		if (left == "str" && right == "int") || (left == "int" && right == "str") {
			return "str", true
		}
		return "", false

	case "/":
		if isNum(left) && isNum(right) {
			return "float", true
		}
		return "", false

	case "%":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isNum(left) && isNum(right) {
			return "float", true
		}
		return "", false

	case "|", "&", "^":
		if left == "int" && right == "int" {
			return "int", true
		}
		if isSet(left) && isSet(right) {
			if left == right {
				return left, true
			}
			return "set", true
		}
		return "", false

	case "<<", ">>":
		if left == "int" && right == "int" {
			return "int", true
		}
		return "", false

	case "<=", "<", ">=", ">":
		if isNum(left) && isNum(right) {
			return "bool", true
		}
		if left == "str" && right == "str" {
			return "bool", true
		}
		if left == "bytes" && right == "bytes" {
			return "bool", true
		}
		if isSet(left) && isSet(right) {
			return "bool", true
		}
		return "", false

	case "==", "!=", "&&", "||":
		return "bool", true

	case "<=>":
		return "int", true
	}

	return "any", true
}

func isCustomTypeOrEnum(ifaces *schema.Interfaces, recv string) bool {
	if recv == "" || recv == "$root" {
		return false
	}
	base, _ := parser.SplitGeneric(recv)
	if ifaces.Types != nil {
		if _, ok := ifaces.Types[base]; ok {
			return true
		}
	}
	if ifaces.Enums != nil {
		if _, ok := ifaces.Enums[base]; ok {
			return true
		}
	}
	return false
}

func isBuiltinCollectionMutator(call parser.Call) bool {
	if !call.IsMethod {
		return false
	}
	base, _ := parser.SplitGeneric(call.Receiver)
	return base == "list" || base == "set" || base == "dict"
}

func lookupCallable(ifaces *schema.Interfaces, call parser.Call) (*schema.Callable, bool) {
	if call.IsMethod {
		if call.Receiver == "" || call.Receiver == "any" {
			return nil, false
		}
		base, _ := parser.SplitGeneric(call.Receiver)
		if ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
			if bt, ok := ifaces.Builtins.Types[base]; ok && bt.Methods != nil {
				if m, ok := bt.Methods[call.Name]; ok {
					return m, true
				}
			}
		}
		if typ := lookupTypeDef(ifaces, base); typ != nil && typ.Methods != nil {
			if m, ok := typ.Methods[call.Name]; ok {
				return m, false
			}
		}
		if ifaces.Enums != nil {
			if en, ok := ifaces.Enums[base]; ok && en.Methods != nil {
				if m, ok := en.Methods[call.Name]; ok {
					return m, false
				}
			}
		}
		return nil, false
	}

	if ifaces.Builtins != nil && ifaces.Builtins.Functions != nil {
		if f, ok := ifaces.Builtins.Functions[call.Name]; ok {
			return f, true
		}
	}
	if ifaces.Procedures != nil {
		if proc, ok := ifaces.Procedures[call.Name]; ok {
			return proc, false
		}
	}
	return nil, false
}

func isReadOnlyProp(ifaces *schema.Interfaces, recv, name string) bool {
	if recv == "" || recv == "$root" {
		return false
	}
	base, _ := parser.SplitGeneric(recv)
	typ := lookupTypeDef(ifaces, base)
	if typ == nil {
		return false
	}
	for _, ro := range typ.ROFields {
		if ro == name {
			return true
		}
	}
	return false
}
