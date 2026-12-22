package parser

import "strings"

// unwrapUnion returns the member types if t is a parenthesized union like
// "(int | str | bytes)". Otherwise it returns nil, false.
func UnwrapUnion(t string) ([]string, bool) {
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "(") || !strings.HasSuffix(t, ")") {
		return nil, false
	}
	inner := t[1 : len(t)-1]
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '(', '<', '{', '[':
			depth++
		case ')', '>', '}', ']':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				if p := strings.TrimSpace(inner[start:i]); p != "" {
					parts = append(parts, p)
				}
				start = i + 1
			}
		}
	}
	if p := strings.TrimSpace(inner[start:]); p != "" {
		parts = append(parts, p)
	}
	if len(parts) <= 1 {
		return nil, false
	}
	return parts, true
}
