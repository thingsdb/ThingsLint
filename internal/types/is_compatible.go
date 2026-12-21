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

	// Unwrap parenthesized unions: (A | B | C)
	if isParenUnion(expected) {
		for _, part := range splitTopLevel(expected[1:len(expected)-1], '|') {
			if IsCompatible(got, part) {
				return true
			}
		}
		return false
	}
	if isParenUnion(got) {
		for _, part := range splitTopLevel(got[1:len(got)-1], '|') {
			if !IsCompatible(part, expected) {
				return false
			}
		}
		return true
	}

	// Inline thing shape: {day: int, hour: int, ...}
	if isInlineThing(expected) {
		// An untyped thing literal (e.g. {}) or generic thing is compatible.
		if got == "thing" {
			return true
		}
		if isInlineThing(got) {
			return isInlineThingCompatible(got, expected)
		}
		return false
	}
	if isInlineThing(got) && expected == "thing" {
		return true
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

func isInlineThing(s string) bool {
	return len(s) >= 2 && s[0] == '{' && s[len(s)-1] == '}'
}

func isInlineThingCompatible(got, expected string) bool {
	gotFields := parseInlineThingFields(got)
	expFields := parseInlineThingFields(expected)
	for k, expType := range expFields {
		gotType, ok := gotFields[k]
		if !ok || !IsCompatible(gotType, expType) {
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
	for _, entry := range splitTopLevel(inner, ',') {
		key, val, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		fields[strings.TrimSpace(key)] = strings.TrimSpace(val)
	}
	return fields
}

func splitTopLevel(s string, sep byte) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '{', '[', '<':
			depth++
		case ')', '}', ']', '>':
			if depth > 0 {
				depth--
			}
		case sep:
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if start < len(s) {
		parts = append(parts, strings.TrimSpace(s[start:]))
	}
	return parts
}
