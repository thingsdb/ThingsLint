package lint

import (
	"slices"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func isInlineThingType(t string) bool {
	s := strings.TrimSpace(t)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")
}

func lookupCallable(ifaces *schema.Interfaces, call parser.Call, stubModules map[string]bool) (*schema.Callable, bool) {
	if call.IsMethod {
		if members, ok := parser.UnwrapUnion(call.Receiver); ok {
			for _, m := range members {
				sub := call
				sub.Receiver = m
				if c, isBuiltin := lookupCallable(ifaces, sub, stubModules); c != nil {
					return c, isBuiltin
				}
			}
			return nil, false
		}
		if call.Receiver == "" || call.Receiver == "any" || call.Receiver == "(any)" {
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
			if stubModules[modName] {
				return &schema.Callable{
					Kind:    "module_func",
					Name:    call.Name,
					Returns: "any",
					Params: []schema.Param{
						{Name: "args", Type: "any", Optional: true, Variadic: true},
					},
				}, true
			}
			return nil, false
		}
		base, _ := parser.SplitGeneric(call.Receiver)
		if base == "$root" {
			// Built-in methods on plain `thing` (e.g. to_type, get, set, del, ...)
			if ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
				if bt, ok := ifaces.Builtins.Types["thing"]; ok && bt.Methods != nil {
					if m, ok := bt.Methods[call.Name]; ok {
						return m, true
					}
				}
			}
			// Callable/closure properties on the root thing itself
			if ifaces.Root != nil && ifaces.Root.Kind == "thing" {
				if ifaces.Root.Keys != nil {
					if fieldType, exists := ifaces.Root.Keys[call.Name]; exists {
						if fn := parseClosureSig(fieldType); fn != nil {
							return fn, true
						}
					}
				} else if ifaces.Root.Type != "" {
					if fn := parseClosureSig(ifaces.Root.Type); fn != nil {
						return fn, true
					}
				}
			}
			return nil, false
		}
		if ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
			if bt, ok := ifaces.Builtins.Types[base]; ok && bt.Methods != nil {
				if m, ok := bt.Methods[call.Name]; ok {
					return m, true
				}
			}
		}
		if isInlineThingType(base) && ifaces.Builtins != nil && ifaces.Builtins.Types != nil {
			if bt, ok := ifaces.Builtins.Types["thing"]; ok && bt.Methods != nil {
				if m, ok := bt.Methods[call.Name]; ok {
					return m, true
				}
			}
		}
		if ifaces.Types != nil {
			if typ, ok := ifaces.Types[base]; ok {
				// Built-in "typed" methods win over custom methods and fields on the type.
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
				if typ.Fields != nil {
					if fieldType, ok := typ.Fields[call.Name]; ok {
						if fieldType == "closure" {
							return &schema.Callable{
								Name:    call.Name,
								Returns: "any",
								Params: []schema.Param{
									{Name: "args", Type: "any", Optional: true, Variadic: true},
								},
							}, true
						}
						if fn := parseClosureSig(fieldType); fn != nil {
							return fn, true
						}
					}
				}
			}
		}
		// Plain "thing" or unknown "typed" allows arbitrary dynamic methods,
		// with built-in methods having already taken precedence above.
		if base == "thing" || base == "typed" {
			return &schema.Callable{
				Kind:    "method",
				Name:    call.Name,
				Returns: "any",
				Params: []schema.Param{
					{Name: "args", Type: "any", Optional: true, Variadic: true},
				},
			}, true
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
		if base == "thing" || base == "typed" || isInlineThingType(base) {
			return &schema.Callable{
				Kind:    "method",
				Name:    call.Name,
				Returns: "any",
				Params: []schema.Param{
					{Name: "args", Type: "any", Optional: true, Variadic: true},
				},
			}, true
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
	if ifaces.Funcs != nil {
		if proc, ok := ifaces.Funcs[call.Name]; ok {
			return proc, false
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
	}, nil)
	return m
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
	if recv == "$root" && ifaces.Root != nil {
		if ifaces.Root.Kind == "type" && ifaces.Root.Name != "" {
			if typ := lookupTypeDef(ifaces, ifaces.Root.Name); typ != nil && typ.Fields != nil {
				fieldType, exists := typ.Fields[name]
				return fieldType, exists
			}
			return "", false
		}
		if ifaces.Root.Kind == "thing" {
			// Restricted thing: any key is valid, value has the restricted type.
			if ifaces.Root.Type != "" {
				return ifaces.Root.Type, true
			}
			// Normal thing: check Keys first, then Fields.
			if ifaces.Root.Keys != nil {
				if fieldType, exists := ifaces.Root.Keys[name]; exists {
					return fieldType, true
				}
			}
			if ifaces.Root.Keys != nil {
				if fieldType, exists := ifaces.Root.Keys[name]; exists {
					return fieldType, true
				}
			}
			return "", false
		}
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

func lookupTypeDef(ifaces *schema.Interfaces, name string) *schema.TypeDef {
	if ifaces.Types != nil {
		if typ, ok := ifaces.Types[name]; ok {
			return typ
		}
	}
	if slices.Contains(ifaces.WPONames, name) {
		return &schema.TypeDef{Name: name, Kind: "wpo_type"}
	}
	return nil
}

func sourceMeta(ifaces *schema.Interfaces, src schema.Source) (expectedReturn string, initVars map[string]string, isWSE bool, isCallable bool) {

	initVars = make(map[string]string, len(src.Vars))
	if ifaces.Builtins != nil && ifaces.Builtins.Constants != nil {
		for k, typ := range ifaces.Builtins.Constants {
			initVars[k] = typ
		}
	}
	for k, v := range src.Vars {
		initVars[k] = inferJSONType(v)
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
	case strings.HasPrefix(src.Name, "func:"):
		name := strings.TrimPrefix(src.Name, "func:")
		if ifaces.Funcs != nil {
			if proc, ok := ifaces.Funcs[name]; ok {
				addParams(proc.Params)
				return proc.Returns, initVars, proc.WSE, true
			}
		}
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
					return parser.SubstituteSelf(m.Returns, owner), initVars, m.WSE, true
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
					return parser.SubstituteSelf(m.Returns, owner), initVars, m.WSE, true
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
					return parser.SubstituteSelf(m.Returns, owner), initVars, m.WSE, true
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

func isCustomTypeOrEnum(ifaces *schema.Interfaces, recv string) bool {
	if recv == "" || recv == "$root" {
		return false
	}
	if members, ok := parser.UnwrapUnion(recv); ok {
		for _, m := range members {
			if isCustomTypeOrEnum(ifaces, m) {
				return true
			}
		}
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

func lookupTypedRootProp(ifaces *schema.Interfaces, name string) (string, bool) {
	if ifaces == nil || ifaces.Root == nil {
		return "", false
	}
	if ifaces.Root.Kind != "type" || ifaces.Root.Name == "" {
		return "", false
	}
	typ := lookupTypeDef(ifaces, ifaces.Root.Name)
	if typ == nil || typ.Fields == nil {
		return "", false
	}
	fieldType, exists := typ.Fields[name]
	return fieldType, exists
}
