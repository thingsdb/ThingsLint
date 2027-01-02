package lint

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

const (
	CodeUnsupportedSchema    = "unsupported-schema"
	CodeSyntaxError          = "syntax-error"
	CodeUnknownProperty      = "unknown-property"
	CodeReadOnlyAssign       = "readonly-assign"
	CodeInvalidBinOp         = "invalid-binop"
	CodeReturnTypeMismatch   = "return-type-mismatch"
	CodeWPOInstantiate       = "wpo-instantiate"
	CodeIDFieldAssign        = "id-field-assign"
	CodeEmptyEnum            = "empty-enum"
	CodeUnknownEnumMember    = "unknown-enum-member"
	CodeUnknownType          = "unknown-type"
	CodeUnknownWrapTarget    = "unknown-wrap-target"
	CodeUnknownFunction      = "unknown-function"
	CodeUnknownMethod        = "unknown-method"
	CodeWrongArity           = "wrong-arity"
	CodeTypeMismatch         = "type-mismatch"
	CodeWSEInNonWSE          = "wse-in-non-wse"
	CodeWSEMissingBang       = "wse-missing-bang"
	CodeUnknownVar           = "unknown-var"
	CodeUnionMemberAccess    = "union-member-access"
	CodeClosureArityMismatch = "closure-arity-mismatch"
	CodeDeprecated           = "deprecated"
	CodeModTypeSchema        = "mod-type-schema"
	CodePreferDirectSyntax   = "prefer-direct-syntax"
	CodeInvalidName          = "invalid-name"
	CodeInvalidRegex         = "invalid-regex"
	CodeNonMsgpackInput      = "non-msgpack-input"
)

type Diagnostic struct {
	Code    string
	Source  string
	Line    int
	Col     int
	Message string
}

func CheckAll(ifaces *schema.Interfaces, sources []schema.Source) []Diagnostic {
	if ifaces != nil && ifaces.Schema != 0 && ifaces.Schema != schema.SupportedSchemaVersion {
		return []Diagnostic{{
			Code:    CodeUnsupportedSchema,
			Message: fmt.Sprintf("unsupported schema version %d (expected %d)", ifaces.Schema, schema.SupportedSchemaVersion),
		}}
	}

	var diags []Diagnostic
	for _, src := range sources {
		shadow := cloneInterfaces(ifaces)
		diags = append(diags, checkSource(shadow, src)...)
	}
	return diags
}

func checkSource(ifaces *schema.Interfaces, src schema.Source) []Diagnostic {
	var diags []Diagnostic
	dirs := parseDirectives(src.Code)
	rootWasThing := ifaces.Root == nil || ifaces.Root.Kind == "thing"
	prescanSchema(ifaces, src.Code)
	isCustomTypeFn := func(name string) bool {
		return isCustomType(ifaces, name)
	}
	lookupReturn := func(name string) string {
		if name == "root" {
			if !strings.HasPrefix(ifaces.Scope, "@collection:") {
				return "nil"
			}
			if ifaces.Root != nil {
				if ifaces.Root.Kind == "type" && ifaces.Root.Name != "" {
					return ifaces.Root.Name
				}
				if ifaces.Root.Type != "" {
					return ifaces.Root.Type
				}
			}
			return "thing"
		}
		if ifaces.Builtins != nil {
			if f, ok := ifaces.Builtins.Functions[name]; ok {
				return f.Returns
			}
		}
		if ifaces.Funcs != nil {
			if proc, ok := ifaces.Funcs[name]; ok {
				return proc.Returns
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
			case "mpdata":
				if name == "load" {
					return args[0]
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
			ret := parser.SubstituteSelf(m.Returns, recv)
			out := substituteGeneric(recv, ret)
			return out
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

	stubModules := make(map[string]bool, len(dirs.Modules))
	if len(dirs.Modules) > 0 {
		for _, m := range dirs.Modules {
			// Real installed modules always take precedence.
			if !modules[m] {
				stubModules[m] = true
			}
		}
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
		StubModules:     stubModules,
		IsCustomTypeFn: func(name string) bool {
			return isCustomType(ifaces, name)
		},
	})

	for _, rx := range p.Regexes {
		if err := validateRegex(rx.Pattern); err != nil {
			diags = append(diags, Diagnostic{
				Code:    CodeInvalidRegex,
				Source:  src.Name,
				Line:    rx.Line,
				Col:     rx.Col,
				Message: fmt.Sprintf("invalid regex pattern /%s/: %v", rx.Pattern, err),
			})
		}
	}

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
		if prop.Receiver == "nil" || prop.Receiver == "bool" {
			if prop.Optional && prop.Receiver == "nil" {
				continue
			}
			diags = append(diags, Diagnostic{
				Code:    CodeUnknownProperty,
				Source:  src.Name,
				Line:    prop.Line,
				Col:     prop.Col,
				Message: fmt.Sprintf("cannot access property '%s' on %s", prop.Name, prop.Receiver),
			})
			continue
		}
		propType, ok := lookupProp(ifaces, prop.Receiver, prop.Name)
		var methodOwner string
		switch {
		case strings.HasPrefix(src.Name, "type:"):
			methodOwner, _, _ = strings.Cut(strings.TrimPrefix(src.Name, "type:"), ".")
		case strings.HasPrefix(src.Name, "enum:"):
			methodOwner, _, _ = strings.Cut(strings.TrimPrefix(src.Name, "enum:"), ".")
		}
		isMethodRootAccess := methodOwner != "" && prop.Receiver == methodOwner
		if !ok && isMethodRootAccess && !prop.IsAssign {
			if rootType, rootOK := lookupTypedRootProp(ifaces, prop.Name); rootOK {
				propType, ok = rootType, true
			}
		}

		if prop.Receiver == "$root" {
			if !ok {
				isNormalRootThing := ifaces.Root != nil && ifaces.Root.Kind == "thing" && ifaces.Root.Type == ""
				if !prop.IsAssign || !isNormalRootThing {
					diags = append(diags, Diagnostic{
						Code:    CodeUnknownProperty,
						Source:  src.Name,
						Line:    prop.Line,
						Col:     prop.Col,
						Message: fmt.Sprintf("unknown property '%s' on root thing", prop.Name),
					})
				}
			} else if prop.IsAssign && prop.ValueType != "" && propType != "" && !parser.IsCompatibleWithTypes(prop.ValueType, propType, isCustomTypeFn) {
				diags = append(diags, Diagnostic{
					Code:    CodeTypeMismatch,
					Source:  src.Name,
					Line:    prop.Line,
					Col:     prop.Col,
					Message: fmt.Sprintf("cannot assign %s to property '%s' (expected %s) on root thing", formatType(prop.ValueType), prop.Name, formatType(propType)),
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
			if isMethodRootAccess && !ok && !prop.IsAssign {
				if ifaces.Root != nil && ifaces.Root.Kind == "type" && ifaces.Root.Name != "" {
					diags = append(diags, Diagnostic{
						Code:    CodeUnknownProperty,
						Source:  src.Name,
						Line:    prop.Line,
						Col:     prop.Col,
						Message: fmt.Sprintf("unknown property '%s' on type '%s'", prop.Name, ifaces.Root.Name),
					})
				} else {
					diags = append(diags, Diagnostic{
						Code:    CodeUnknownProperty,
						Source:  src.Name,
						Line:    prop.Line,
						Col:     prop.Col,
						Message: fmt.Sprintf("unknown property '%s' on root thing", prop.Name),
					})
				}
			}
			continue
		}

		if !ok {
			diags = append(diags, Diagnostic{
				Code:    CodeUnknownProperty,
				Source:  src.Name,
				Line:    prop.Line,
				Col:     prop.Col,
				Message: fmt.Sprintf("unknown property '%s' on type '%s'", prop.Name, formatType(prop.Receiver)),
			})
		} else if prop.IsAssign {
			if isReadOnlyProp(ifaces, prop.Receiver, prop.Name) {
				diags = append(diags, Diagnostic{
					Code:    CodeReadOnlyAssign,
					Source:  src.Name,
					Line:    prop.Line,
					Col:     prop.Col,
					Message: fmt.Sprintf("cannot assign to read-only property '%s' on type '%s'", prop.Name, formatType(prop.Receiver)),
				})
			} else if prop.ValueType != "" && propType != "" && !parser.IsCompatibleWithTypes(prop.ValueType, propType, isCustomTypeFn) {
				diags = append(diags, Diagnostic{
					Code:    CodeTypeMismatch,
					Source:  src.Name,
					Line:    prop.Line,
					Col:     prop.Col,
					Message: fmt.Sprintf("cannot assign %s to property '%s' (expected %s) on type '%s'", formatType(prop.ValueType), prop.Name, formatType(propType), formatType(prop.Receiver)),
				})
			}
		}
	}

	for _, b := range p.BinOps {
		if _, ok := parser.CheckBinOp(b.Op, b.Left, b.Right); !ok {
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
		if !parser.IsCompatibleWithTypes(rc.Got, rc.Expected, isCustomTypeFn) {
			diags = append(diags, Diagnostic{
				Code:    CodeReturnTypeMismatch,
				Source:  src.Name,
				Line:    rc.Line,
				Col:     rc.Col,
				Message: fmt.Sprintf("closure return type mismatch: expected %s, got %s", rc.Expected, formatType(rc.Got)),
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
		if slices.Contains(ifaces.WPONames, inst.Name) {
			diags = append(diags, Diagnostic{
				Code:    CodeWPOInstantiate,
				Source:  src.Name,
				Line:    inst.Line,
				Col:     inst.Col,
				Message: fmt.Sprintf("cannot instantiate wrap-only type '%s' directly (use .wrap('%s') instead)", inst.Name, inst.Name),
			})
			continue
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
						expected, exists := typ.Fields[k.Name]
						if !exists {
							diags = append(diags, Diagnostic{
								Code:    CodeUnknownProperty,
								Source:  src.Name,
								Line:    k.Line,
								Col:     k.Col,
								Message: fmt.Sprintf("unknown property '%s' on type '%s'", k.Name, inst.Name),
							})
							continue
						}
						if k.ValueType != "" && expected != "" && !parser.IsCompatibleWithTypes(k.ValueType, expected, isCustomTypeFn) {
							diags = append(diags, Diagnostic{
								Code:    CodeTypeMismatch,
								Source:  src.Name,
								Line:    k.Line,
								Col:     k.Col,
								Message: fmt.Sprintf("cannot assign %s to property '%s' (expected %s) on type '%s'", formatType(k.ValueType), k.Name, formatType(expected), inst.Name),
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
					if inst.ReturnType != "" {
						if inst.ReturnType != "any" && inst.ReturnType != "str" {
							diags = append(diags, Diagnostic{
								Code:    CodeTypeMismatch,
								Source:  src.Name,
								Line:    inst.Line,
								Col:     inst.Col,
								Message: fmt.Sprintf("enum '%s' dynamic lookup closure must return str, got %s", inst.Name, inst.ReturnType),
							})
						}
						continue
					}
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
		if call.IsMethod && (call.Receiver == "" || call.Receiver == "any" || call.Receiver == "(any)") {
			continue
		}
		var fn *schema.Callable
		var isBuiltin bool
		if rootWasThing && call.IsMethod && call.Name == "to_type" &&
			ifaces.Root != nil && call.Receiver == ifaces.Root.Name {
			thingCall := call
			thingCall.Receiver = "thing"
			fn, isBuiltin = lookupCallable(ifaces, thingCall, p.StubModules)
		} else {
			fn, isBuiltin = lookupCallable(ifaces, call, p.StubModules)
		}
		if fn == nil {
			if !call.IsMethod && (call.VarType == "any" || call.VarType == "closure") {
				continue
			}
			code := CodeUnknownFunction
			msg := fmt.Sprintf("unknown function '%s'", call.Name)
			if call.IsMethod {
				if isAnyOrNilOnlyUnion(call.Receiver) {
					continue
				}
				code = CodeUnknownMethod
				msg = fmt.Sprintf("unknown method '%s' on type '%s'", call.Name, formatType(call.Receiver))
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

		if !call.IsMethod && isBuiltin && call.Name == "future" {
			diags = append(diags, Diagnostic{
				Code:    CodeDeprecated,
				Source:  src.Name,
				Line:    call.Line,
				Col:     call.Col,
				Message: "'future' is deprecated; use 'fut(callback, [args])' instead",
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
				// checkThingSearch validates partial options, unknown keys, and value parser.
				if call.IsMethod && isBuiltin && call.Name == "search" && i == 1 && strings.HasPrefix(arg.Type, "{") {
					continue
				}
				paramIdx := i
				if paramIdx >= len(params) {
					paramIdx = len(params) - 1 // clamp to the variadic param
				}

				expected := specializeElemType(call.Receiver, call.Name, params[paramIdx].Type)
				expected = substituteGeneric(call.Receiver, expected)

				argType := arg.Type
				if arg.Type == "str" && arg.Literal != "" && parser.HasStringLiteral(expected) {
					argType = "'" + arg.Literal + "'"
				} else if arg.Type == "int" && arg.Literal != "" && parser.HasIntLiteral(expected) {
					argType = arg.Literal
				}
				if valid := lookupParamOptions(ifaces, call, i); len(valid) > 0 && strings.HasPrefix(argType, "{") {
					diags = append(diags, checkOptionsMap(src.Name, call, i, params[paramIdx].Name, valid, isCustomTypeFn)...)
					continue
				}
				if !parser.IsCompatibleWithTypes(argType, expected, isCustomTypeFn) {
					diags = append(diags, Diagnostic{
						Code:   CodeTypeMismatch,
						Source: src.Name,
						Line:   call.Line,
						Col:    call.Col,
						Message: fmt.Sprintf("'%s' argument %d (%s): expected %s, got %s",
							call.Name, i+1, params[paramIdx].Name, formatType(expected), formatType(argType)),
					})
				}
			}
		}

		if call.IsMethod && isBuiltin {
			diags = append(diags, checkBuiltinMethod(ifaces, src.Name, call, isCustomTypeFn)...)
		}
		if !call.IsMethod && isBuiltin {
			diags = append(diags, checkBuiltinFunc(ifaces, src.Name, call, isCustomTypeFn)...)
		}
	}

	hasAnyWSE := false
	for _, call := range p.Calls {
		if call.InFuture {
			continue
		}
		fn, isBuiltin := lookupCallable(ifaces, call, p.StubModules)
		if !callNeedsWSE(call.Name, fn, len(call.Args)) {
			if call.IsMethod && call.IsChained && call.Receiver == "" && isCollectionMutatorName(call.Name) {
				hasAnyWSE = true
				break
			}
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
		fn, isBuiltin := lookupCallable(ifaces, call, p.StubModules)
		if !callNeedsWSE(call.Name, fn, len(call.Args)) {
			continue
		}
		// Built-ins never require '!'.
		if isBuiltin {
			continue
		}
		// Custom procedure, func or method:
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
		} else if !isWSE && !call.HasBang && !hasAnyWSE {
			diags = append(diags, Diagnostic{
				Code:    CodeWSEMissingBang,
				Source:  src.Name,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' has side-effects (wse); missing '!'", call.Name),
			})
		}
	}
	if len(dirs.Disabled) > 0 {
		if dirs.Disabled["all"] {
			return nil
		}
		filtered := diags[:0]
		for _, d := range diags {
			if !dirs.Disabled[d.Code] {
				filtered = append(filtered, d)
			}
		}
		return filtered
	}
	return diags
}

func checkOptionsMap(srcName string, call parser.Call, argIdx int, label string, valid map[string]string, isCustomTypeFn func(name string) bool) []Diagnostic {
	if len(call.Args) <= argIdx {
		return nil
	}
	t := strings.TrimSpace(call.Args[argIdx].Type)
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return nil
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if inner == "" {
		return nil
	}

	var diags []Diagnostic
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		key, val, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		expectedType, ok := valid[key]
		if !ok {
			keys := make([]string, 0, len(valid))
			for k := range valid {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			diags = append(diags, Diagnostic{
				Code:    CodeUnknownProperty,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' unknown %s '%s' on %s (expected one of: %s)", call.Name, label, key, call.Receiver, strings.Join(keys, ", ")),
			})
			continue
		}
		val = strings.TrimSpace(val)
		if val != "" && !parser.IsCompatibleWithTypes(val, expectedType, isCustomTypeFn) {
			diags = append(diags, Diagnostic{
				Code:    CodeTypeMismatch,
				Source:  srcName,
				Line:    call.Line,
				Col:     call.Col,
				Message: fmt.Sprintf("'%s' %s '%s' on %s: expected %s, got %s", call.Name, label, key, call.Receiver, formatType(expectedType), formatType(val)),
			})
		}
	}
	return diags
}

func lookupParamOptions(ifaces *schema.Interfaces, call parser.Call, argIdx int) map[string]string {
	var params []schema.Param
	if call.IsMethod {
		if m := lookupMethod(ifaces, call.Receiver, call.Name); m != nil {
			params = m.Params
		}
	} else if fn := ifaces.Builtins.Functions[call.Name]; fn != nil {
		params = fn.Params
	}
	if len(params) <= argIdx {
		return nil
	}
	fields, ok := parser.ParseInlineThingFields(params[argIdx].Type)
	if !ok {
		return nil
	}
	return fields
}

func callNeedsWSE(name string, fn *schema.Callable, nArgs int) bool {
	if fn == nil || !fn.WSE {
		return false
	}
	if name == "task" {
		// 0 or 1 args returns an existing task (read-only);
		// 2 or 3 args creates a task (requires WSE).
		return nArgs >= 2
	}
	return true
}
