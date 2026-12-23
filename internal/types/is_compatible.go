package types

import (
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
)

func IsCompatible(got, expected string) bool {
	got = strings.TrimSpace(got)
	expected = strings.TrimSpace(expected)

	if got == "" || expected == "" || got == "any" || expected == "any" {
		return true
	}

	if got == expected {
		return true
	}

	gotBase, _ := parser.SplitGeneric(got)
	if gotBase == expected {
		return true
	}

	// Unwrap parenthesized unions: (A | B | C)
	if isParenUnion(got) {
		for _, part := range parser.SplitOnTopLevel(got[1:len(got)-1], '|') {
			if !IsCompatible(part, expected) {
				return false
			}
		}
		return true
	}
	if isParenUnion(expected) {
		for _, part := range parser.SplitOnTopLevel(expected[1:len(expected)-1], '|') {
			if IsCompatible(got, part) {
				return true
			}
		}
		return false
	}

	// Literals
	if isStringLiteralType(expected) {
		return got == expected || got == "str"
	}
	if isStringLiteralType(got) {
		return expected == "str" || expected == "any"
	}
	if isIntLiteralType(expected) {
		return got == expected || got == "int"
	}
	if isIntLiteralType(got) {
		return expected == "int" || expected == "any"
	}
	// Inline thing shape: {day: int, hour: int, ...}
	if IsInlineThing(expected) {
		// An untyped thing literal (e.g. {}) or generic thing is compatible.
		if got == "thing" {
			return true
		}
		if IsInlineThing(got) {
			return isInlineThingCompatible(got, expected)
		}
		return false
	}
	if IsInlineThing(got) {
		if expected == "thing" {
			return true
		}
		if expBase, expArgs := parser.SplitGeneric(expected); expBase == "thing" && len(expArgs) == 1 {
			for _, valType := range parseInlineThingFields(got) {
				if !IsCompatible(valType, expArgs[0]) {
					return false
				}
			}
			return true
		}
	}

	// Tuple/pair shape: [(int | str | uuid), any]
	if isInlineArr(expected) {
		if got == "list" || got == "tuple" {
			return true
		}
		if isInlineArr(got) {
			return isInlineArrCompatible(got, expected)
		}
		// Inline literals like [uuid(), "Iris"] are currently inferred as
		// list<(uuid | str)>. Check that the element type is compatible with
		// the expected union of tuple element types.
		if base, args := parser.SplitGeneric(got); (base == "list" || base == "tuple") && len(args) == 1 {
			expElems := parser.SplitOnTopLevel(expected[1:len(expected)-1], ',')
			if len(expElems) == 0 {
				return true
			}
			expUnion := "(" + strings.Join(expElems, " | ") + ")"
			return IsCompatible(args[0], expUnion)
		}
		return false
	}

	if expected == "closure" && strings.HasPrefix(got, "closure(") {
		return true
	}

	gotBase, gotArgs := parser.SplitGeneric(got)
	expBase, expArgs := parser.SplitGeneric(expected)
	if gotBase == expBase && len(expArgs) > 0 {
		// Untyped container (e.g. "list") is compatible with "list<int>".
		if len(gotArgs) == 0 {
			return true
		}
		if len(gotArgs) == len(expArgs) {
			for i := range expArgs {
				if !IsCompatible(gotArgs[i], expArgs[i]) {
					return false
				}
			}
			return true
		}
	}

	return false
}

func isParenUnion(s string) bool {
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return false
	}
	depth := 0
	for i := 0; i < len(s)-1; i++ {
		switch s[i] {
		case '(', '{', '[', '<':
			depth++
		case ')', '}', ']', '>':
			depth--
		}
		if depth == 0 && i > 0 {
			// The opening '(' closed before the end, e.g. "(int) | str"
			return false
		}
	}
	return true
}

func IsInlineThing(s string) bool {
	return len(s) >= 2 && s[0] == '{' && s[len(s)-1] == '}'
}
func LookupInlineThingField(s, field string) (string, bool) {
	fields := parseInlineThingFields(strings.TrimSpace(s))
	t, ok := fields[field]
	return t, ok
}
func isInlineThingCompatible(got, expected string) bool {
	gotFields := parseInlineThingFields(got)
	expFields := parseInlineThingFields(expected)
	for k, expType := range expFields {
		optional := strings.HasSuffix(k, "?")
		k = strings.TrimSuffix(k, "?")
		gotType, ok := gotFields[k]
		if !ok {
			if optional {
				continue
			}
			return false
		}
		if !IsCompatible(gotType, expType) {
			return false
		}
	}
	return true
}

func parseInlineThingFields(s string) map[string]string {
	fields := make(map[string]string)
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return fields
	}
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		key, val, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		fields[strings.TrimSpace(key)] = strings.TrimSpace(val)
	}
	return fields
}

func isInlineArr(s string) bool {
	return len(s) >= 2 && s[0] == '[' && s[len(s)-1] == ']'
}

func isInlineArrCompatible(got, expected string) bool {
	gotElems := parser.SplitOnTopLevel(strings.TrimSpace(got[1:len(got)-1]), ',')
	expElems := parser.SplitOnTopLevel(strings.TrimSpace(expected[1:len(expected)-1]), ',')
	if len(gotElems) != len(expElems) {
		return false
	}
	for i := range expElems {
		if !IsCompatible(gotElems[i], expElems[i]) {
			return false
		}
	}
	return true
}

func isStringLiteralType(s string) bool {
	return len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\''
}

func isIntLiteralType(s string) bool {
	return intLiteralRe.MatchString(s)
}

func HasStringLiteral(t string) bool {
	return hasLiteralMember(t, isStringLiteralType)
}

func HasIntLiteral(t string) bool {
	return hasLiteralMember(t, isIntLiteralType)
}

func hasLiteralMember(t string, pred func(string) bool) bool {
	t = strings.TrimSpace(t)
	if isParenUnion(t) {
		for _, part := range parser.SplitOnTopLevel(t[1:len(t)-1], '|') {
			if hasLiteralMember(part, pred) {
				return true
			}
		}
		return false
	}
	return pred(t)
}
