package parser

import (
	"slices"
	"strings"
)

// IterTypes returns the (first, second) callback/loop variable types for an iterable.
// - list<T>        -> (T, int)
// - set<T>         -> (T, int)          // T is thing, a custom type, or (thing | typed)
// - dict<K:V>      -> (K, V)            // K defaults to any (mixed); V defaults to any
// - {k: V, ...}    -> (str, V)          // field name, union of field value types
// - thing / typed  -> (str, any)        // field name, field value
func IterTypes(iterType string) (first, second string, ok bool) {
	iterType = strings.TrimSpace(iterType)
	// Unwrap outer parentheses, e.g. "(list<str>)" -> "list<str>"
	for strings.HasPrefix(iterType, "(") && strings.HasSuffix(iterType, ")") {
		iterType = strings.TrimSpace(iterType[1 : len(iterType)-1])
	}

	// Inline thing literal, e.g. "{a: 1, b: 2}" -> (str, int)
	if fields, ok := ParseInlineThingFields(iterType); ok {
		if len(fields) == 0 {
			return "str", "any", true
		}
		vals := make([]string, 0, len(fields))
		for _, v := range fields {
			vals = append(vals, v)
		}
		slices.Sort(vals) // deterministic order across map iterations
		vals = slices.Compact(vals)
		return "str", joinUnion(vals), true
	}

	base, args := SplitGeneric(iterType)
	switch base {
	case "list":
		elem := "any"
		if len(args) == 1 && args[0] != "" {
			elem = args[0]
		}
		return elem, "int", true

	case "set":
		elem := "(thing | typed)"
		if len(args) == 1 && args[0] != "" {
			elem = args[0]
		}
		return elem, "int", true

	case "dict":
		keyType, valType := "(uuid | int | str)", "any"
		if len(args) == 2 {
			if args[0] != "" {
				keyType = args[0]
			}
			if args[1] != "" {
				valType = args[1]
			}
		}
		return keyType, valType, true

	case "thing", "typed":
		return "str", "any", true
	}

	return "", "", false
}
