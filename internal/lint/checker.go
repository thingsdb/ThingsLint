package lint

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
	"github.com/thingsdb/ThingsLint/internal/types"
)

const (
	CodeSyntaxError        = "syntax-error"
	CodeUnknownProperty    = "unknown-property"
	CodeReadOnlyAssign     = "readonly-assign"
	CodeInvalidBinOp       = "invalid-binop"
	CodeReturnTypeMismatch = "return-type-mismatch"
	CodeWPOInstantiate     = "wpo-instantiate"
	CodeIDFieldAssign      = "id-field-assign"
	CodeEmptyEnum          = "empty-enum"
	CodeUnknownEnumMember  = "unknown-enum-member"
	CodeUnknownType        = "unknown-type"
	CodeUnknownWrapTarget  = "unknown-wrap-target"
	CodeUnknownFunction    = "unknown-function"
	CodeUnknownMethod      = "unknown-method"
	CodeWrongArity         = "wrong-arity"
	CodeTypeMismatch       = "type-mismatch"
	CodeWSEInNonWSE        = "wse-in-non-wse"
	CodeWSEMissingBang     = "wse-missing-bang"
	CodeUnknownVar         = "unknown-var"
	CodeUnionMemberAccess  = "union-member-access"
)

type Diagnostic struct {
	Code    string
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
		if ifaces.Types != nil {
			if _, ok := ifaces.Types[name]; ok {
				return name
			}
		}
		if strings.HasPrefix(name, "{") && strings.HasSuffix(name, "}") {
			return name
		}
		if ifaces.Enums != nil {
			if _, ok := ifaces.Enums[name]; ok {
				return name
			}
		}
		return ""
	}

	var lookupMethodReturn func(recv, name string) string
	lookupMethodReturn = func(recv, name string) string {
		if members, ok := parser.UnwrapUnion(recv); ok {
			for _, m := range members {
				if c := lookupMethodReturn(m, name); c != "" {
					return c
				}
			}
			return ""
		}
		base, args := parser.SplitGeneric(recv)
		if len(args) == 1 {
			switch base {
			case "list":
				switch name {
				case "find":
					return args[0]
				case "filter", "sort", "reverse", "unique":
					return recv
				}
			case "set":
				switch name {
				case "find":
					return args[0]
				case "filter":
					return recv
				}
			}
		}
		if len(args) == 2 && base == "dict" {
			switch name {
			case "del", "get":
				return args[1]
			}
		}

		if m := lookupMethod(ifaces, recv, name); m != nil {
			ret := types.SubstituteSelf(m.Returns, recv)
			return substituteGeneric(recv, ret)
		}
		return ""
	}

	expectedRet, initVars, isWSE, isCallable := sourceMeta(ifaces, src)

	var closureDefaults []string
	if strings.HasPrefix(src.Name, "task:") {
		closureDefaults = append([]string{"task"}, src.Args...)
	}

	modules := make(map[string]bool, len(ifaces.Modules))
	for name := range ifaces.Modules {
		modules[name] = true
	}

	p, _ := parser.ParseWithOptions(src.Code, parser.Options{
		ReturnTypeFn:       lookupReturn,
		MethodReturnTypeFn: lookupMethodReturn,
		PropTypeFn: func(recv, name string) string {
			typ, _ := lookupProp(ifaces, recv, name)
			return typ
		},
		ExpectedReturn:  expectedRet,
		InitialVars:     initVars,
		RootType:        rootReceiverName(ifaces.Root),
		ClosureDefaults: closureDefaults,
		Modules:         modules,
	})

	for _, uv := range p.UnknownVars {
		diags = append(diags, Diagnostic{
			Code:    CodeUnknownVar,
			Source:  src.Name,
			Line:    uv.Line,
			Col:     uv.Col,
			Message: fmt.Sprintf("variable `%s` is undefined", uv.Name),
		})
	}

	for _, prop := range p.Props {
		if prop.Receiver == "$root" {
			if _, ok := lookupProp(ifaces, prop.Receiver, prop.Name); !ok {
				diags = append(diags, Diagnostic{
					Code:    CodeUnknownProperty,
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
		isKnown := lookupTypeDef(ifaces, base) != nil
		if !isKnown {
			if strings.HasPrefix(prop.Receiver, "{") && strings.HasSuffix(prop.Receiver, "}") {
				isKnown = true
			} else if members, ok := parser.UnwrapUnion(prop.Receiver); ok {
				isKnown = true
				for _, m := range members {
					if m == "any" || m == "thing" {
						isKnown = false
						break
					}
				}
			}
		}
		if !isKnown {
			continue
		}
		if _, ok := lookupProp(ifaces, prop.Receiver, prop.Name); !ok {
			diags = append(diags, Diagnostic{
				Code:    CodeUnknownProperty,
				Source:  src.Name,
				Line:    prop.Line,
				Col:     prop.Col,
				Message: fmt.Sprintf("unknown property '%s' on type '%s'", prop.Name, prop.Receiver),
			})
		} else if prop.IsAssign && isReadOnlyProp(ifaces, prop.Receiver, prop.Name) {
			diags = append(diags, Diagnostic{
				Code:    CodeReadOnlyAssign,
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
				Code:    CodeInvalidBinOp,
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
				Code:    CodeReturnTypeMismatch,
				Source:  src.Name,
				Line:    rc.Line,
				Col:     rc.Col,
				Message: fmt.Sprintf("closure return type mismatch: expected %s, got %s", rc.Expected, rc.Got),
			})
		}
	}
	for _, err := range p.Errors {
		diags = append(diags, Diagnostic{
			Code:    CodeSyntaxError,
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
					Code:    CodeWPOInstantiate,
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
			if typ, ok := ifaces.Types[inst.Name]; ok {
				if typ.Fields != nil {
					for _, k := range inst.Keys {
						if typ.IDField != "" && k.Name == typ.IDField {
							diags = append(diags, Diagnostic{
								Code:    CodeIDFieldAssign,
								Source:  src.Name,
								Line:    k.Line,
								Col:     k.Col,
								Message: fmt.Sprintf("cannot set id field '%s' on type '%s' directly", k.Name, inst.Name),
							})
							continue
						}
						if _, exists := typ.Fields[k.Name]; !exists {
							diags = append(diags, Diagnostic{
								Code:    CodeUnknownProperty,
								Source:  src.Name,
								Line:    k.Line,
								Col:     k.Col,
								Message: fmt.Sprintf("unknown property '%s' on type '%s'", k.Name, inst.Name),
							})
						}
					}
				}
				continue
			}
		}

		// Enum: validate member names against en.Members.
		if ifaces.Enums != nil {
			if en, ok := ifaces.Enums[inst.Name]; ok {
				if len(inst.Keys) == 0 {
					diags = append(diags, Diagnostic{
						Code:    CodeEmptyEnum,
						Source:  src.Name,
						Line:    inst.Line,
						Col:     inst.Col,
						Message: fmt.Sprintf("enum '%s' requires a member name (use %s{MEMBER} or %s() for default)", inst.Name, inst.Name, inst.Name),
					})
					continue
				}
				if en.Members != nil {
					for _, k := range inst.Keys {
						if _, exists := en.Members[k.Name]; !exists {
							diags = append(diags, Diagnostic{
								Code:    CodeUnknownEnumMember,
								Source:  src.Name,
								Line:    k.Line,
								Col:     k.Col,
								Message: fmt.Sprintf("unknown member '%s' on enum '%s'", k.Name, inst.Name),
							})
						}
					}
				}
				continue
			}
		}

		// Neither a known type, wrap-only type, nor enum.
		diags = append(diags, Diagnostic{
			Code:    CodeUnknownType,
			Source:  src.Name,
			Line:    inst.Line,
			Col:     inst.Col,
			Message: fmt.Sprintf("unknown type or enum '%s'", inst.Name),
		})
	}
	for _, call := range p.Calls {
		if call.IsMethod {
			diags = append(diags, checkTypeMethod(ifaces, src.Name, call)...)
			if call.Receiver == "" || call.Receiver == "any" {
				continue
			}
		}
		fn, isBuiltin := lookupCallable(ifaces, call)
		if fn == nil {
			code := CodeUnknownFunction
			msg := fmt.Sprintf("unknown function '%s'", call.Name)
			if call.IsMethod {
				code = CodeUnknownMethod
				msg = fmt.Sprintf("unknown method '%s' on type '%s'", call.Name, call.Receiver)
			}
			diags = append(diags, Diagnostic{
				Code:    code,
				Source:  src.Name,
				Line:    call.Line,
				Col:     call.Col,
				Message: msg,
			})
			continue
		}

		params := fn.Params
		if call.IsMethod && !isBuiltin && isCustomTypeOrEnum(ifaces, call.Receiver) && len(params) > 0 {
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
				Code:    CodeWrongArity,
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
				expected = substituteGeneric(call.Receiver, expected)
				if !types.IsCompatible(arg.Type, expected) {
					diags = append(diags, Diagnostic{
						Code:   CodeTypeMismatch,
						Source: src.Name,
						Line:   call.Line,
						Col:    call.Col,
						Message: fmt.Sprintf("'%s' argument %d (%s): expected %s, got %s",
							call.Name, i+1, params[paramIdx].Name, expected, arg.Type),
					})
				}
			}
		}

		if call.IsMethod && isBuiltin {
			diags = append(diags, checkBuiltinMethod(src.Name, call)...)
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
				Code:   CodeWSEInNonWSE,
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
				Code:    CodeWSEMissingBang,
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
	if members, ok := parser.UnwrapUnion(recv); ok {
		for _, m := range members {
			if c := lookupMethod(ifaces, m, name); c != nil {
				return c
			}
		}
		return nil
	}
	m, _ := lookupCallable(ifaces, parser.Call{
		IsMethod: true,
		Receiver: recv,
		Name:     name,
	})
	return m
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
	if members, ok := parser.UnwrapUnion(recv); ok {
		for _, m := range members {
			if typ, found := lookupProp(ifaces, m, name); found {
				return typ, true
			}
		}
		return "", false
	}
	if strings.HasPrefix(recv, "{") && strings.HasSuffix(recv, "}") {
		return parseInlineThingProp(recv, name)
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
	if src.Vars == nil {
		initVars = make(map[string]string, 0)
	} else {
		initVars = make(map[string]string, len(src.Vars))
		for k, v := range src.Vars {
			initVars[k] = inferJSONType(v)
		}
	}

	if src.IsFile {
		return "", initVars, false, false
	}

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
					return types.SubstituteSelf(m.Returns, owner), initVars, m.WSE, true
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
					return types.SubstituteSelf(m.Returns, owner), initVars, m.WSE, true
				}
			}
		}
	case strings.HasPrefix(src.Name, "module:"):
		rest := strings.TrimPrefix(src.Name, "module:")
		owner, name, ok := strings.Cut(rest, ".")
		if ok && ifaces.Modules != nil {
			if en, ok := ifaces.Modules[owner]; ok && en.Methods != nil {
				if m, ok := en.Methods[name]; ok {
					addParams(m.Params)
					return types.SubstituteSelf(m.Returns, owner), initVars, m.WSE, true
				}
			}
		}
	case strings.HasPrefix(src.Name, "task:"):
		// Task closures always receive a `task` as their first argument.
		// If the closure is written `|task, user| { ... }`, the parser's
		// own closure parameter scope handles the parameter names, and
		// seeding `task` helps when it's referenced directly.
		initVars["task"] = "task"
		return "", initVars, true, true
	}

	return "", initVars, false, false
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

	if members, ok := parser.UnwrapUnion(left); ok {
		for _, m := range members {
			if res, ok := checkBinOp(op, m, right); ok {
				return res, true
			}
		}
		return "", false
	}
	if members, ok := parser.UnwrapUnion(right); ok {
		for _, m := range members {
			if res, ok := checkBinOp(op, left, m); ok {
				return res, true
			}
		}
		return "", false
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
		if members, ok := parser.UnwrapUnion(call.Receiver); ok {
			for _, m := range members {
				sub := call
				sub.Receiver = m
				if c, found := lookupCallable(ifaces, sub); found {
					return c, true
				}
			}
			return nil, false
		}
		if call.Receiver == "" || call.Receiver == "any" {
			return nil, false
		}
		if modName, ok := strings.CutPrefix(call.Receiver, "module:"); ok {
			if ifaces.Modules != nil {
				if mod, exists := ifaces.Modules[modName]; exists && mod.Methods != nil {
					if m, exists := mod.Methods[call.Name]; exists {
						return m, false
					}
				}
			}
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
		if ifaces.Types != nil {
			if typ, ok := ifaces.Types[base]; ok {
				// Built-in "typed" methods win over custom methods on the type.
				if ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
					if bt, ok := ifaces.Builtins.Types["typed"]; ok && bt.Methods != nil {
						if m, ok := bt.Methods[call.Name]; ok {
							return m, true
						}
					}
				}
				if typ.Methods != nil {
					if m, ok := typ.Methods[call.Name]; ok {
						return m, false
					}
				}
			}
		}
		if ifaces.Enums != nil {
			if en, ok := ifaces.Enums[base]; ok {
				// Built-in "enum" methods win over custom methods on the enum.
				if ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
					if bt, ok := ifaces.Builtins.Types["enum"]; ok && bt.Methods != nil {
						if m, ok := bt.Methods[call.Name]; ok {
							return m, true
						}
					}
				}
				if en.Methods != nil {
					if m, ok := en.Methods[call.Name]; ok {
						return m, false
					}
				}
			}
		}
		return nil, false
	}

	if fn := parseClosureSig(call.VarType); fn != nil {
		return fn, true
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

	// Type and enum constructors/casts, e.g. User() or Role()
	if ifaces.Types != nil {
		if _, ok := ifaces.Types[call.Name]; ok {
			return &schema.Callable{
				Returns: call.Name,
				Params: []schema.Param{
					{Name: "value", Type: "(thing | int)", Optional: true},
				},
			}, true
		}
	}
	if ifaces.Enums != nil {
		if _, ok := ifaces.Enums[call.Name]; ok {
			return &schema.Callable{
				Returns: call.Name,
				Params: []schema.Param{
					{Name: "value", Type: "(int | float | str | bytes | thing)", Optional: true},
				},
			}, true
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

func parseClosureSig(sig string) *schema.Callable {
	if sig == "closure" {
		return &schema.Callable{
			Returns: "any",
			Params: []schema.Param{
				{Name: "args", Type: "any", Optional: true, Variadic: true},
			},
		}
	}
	if !strings.HasPrefix(sig, "closure(") {
		return nil
	}
	rest := strings.TrimPrefix(sig, "closure(")
	paramStr, ret, ok := strings.Cut(rest, ")->")
	if !ok {
		return nil
	}
	var params []schema.Param
	if strings.TrimSpace(paramStr) != "" {
		for i, pt := range strings.Split(paramStr, ",") {
			params = append(params, schema.Param{
				Name: fmt.Sprintf("arg%d", i+1),
				Type: strings.TrimSpace(pt),
			})
		}
	}
	return &schema.Callable{
		Returns: ret,
		Params:  params,
	}
}

// parseInlineThingProp looks up prop in an inline thing shape like
// "{day: int, hour: int, year: int}".
func parseInlineThingProp(t, prop string) (string, bool) {
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return "", false
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if inner == "" {
		return "", false
	}
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		idx := strings.IndexByte(entry, ':')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(entry[:idx])
		val := strings.TrimSpace(entry[idx+1:])
		if key == prop {
			return val, true
		}
	}
	return "", false
}

func substituteGeneric(recv, ret string) string {
	base, args := parser.SplitGeneric(recv)
	switch base {
	case "list":
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "T", args[0])
		}
	case "set":
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "T", args[0])
		}
	case "dict":
		if len(args) == 2 {
			if args[0] != "" {
				ret = replaceTypeParam(ret, "K", args[0])
			}
			if args[1] != "" {
				ret = replaceTypeParam(ret, "V", args[1])
			}
		}
	}
	return ret
}

// replaceTypeParam replaces whole-word type parameters like T, K, V in "V" or "(V | nil)".
func replaceTypeParam(typ, param, replacement string) string {
	if typ == param {
		return replacement
	}
	// Handle simple union/paren wrappers without mangling identifiers like "Value".
	var b strings.Builder
	for i := 0; i < len(typ); {
		if typ[i] == param[0] &&
			(i == 0 || !isIdentChar(typ[i-1])) &&
			(i+1 == len(typ) || !isIdentChar(typ[i+1])) {
			b.WriteString(replacement)
			i++
			continue
		}
		b.WriteByte(typ[i])
		i++
	}
	return b.String()
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func checkTypeMethod(ifaces *schema.Interfaces, srcName string, call parser.Call) []Diagnostic {
	switch call.Name {
	case "wrap":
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
	return nil
}

func checkBuiltinMethod(srcName string, call parser.Call) []Diagnostic {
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
	}
	return nil
}
