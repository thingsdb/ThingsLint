package parser

import (
	"strconv"
	"strings"
)

func ParseInlineThingFields(s string) (map[string]string, bool) {
	s = strings.TrimSpace(s)
	if !IsInlineThing(s) {
		return nil, false
	}
	raw := parseInlineThingFields(s)
	fields := make(map[string]string, len(raw))
	for k, v := range raw {
		fields[strings.TrimSuffix(k, "?")] = v
	}
	return fields, true
}

func parseInlineThingFields(s string) map[string]string {
	fields := make(map[string]string)
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return fields
	}
	for _, entry := range SplitOnTopLevel(inner, ',') {
		key, val, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		fields[strings.TrimSpace(key)] = strings.TrimSpace(val)
	}
	return fields
}

func SubstituteSelf(typeExpr, selfType string) string {
	if selfType == "" || !strings.Contains(typeExpr, "self") {
		return typeExpr
	}
	var b strings.Builder
	b.Grow(len(typeExpr))
	for i := 0; i < len(typeExpr); {
		if isIdentStart(typeExpr[i]) {
			start := i
			i++
			for i < len(typeExpr) && isIdentPart(typeExpr[i]) {
				i++
			}
			word := typeExpr[start:i]
			if word == "self" {
				b.WriteString(selfType)
			} else {
				b.WriteString(word)
			}
			continue
		}
		b.WriteByte(typeExpr[i])
		i++
	}
	return b.String()
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func unquoteTypeLiteral(lit string) string {
	lit = strings.TrimSpace(lit)
	if len(lit) >= 2 && ((lit[0] == '\'' && lit[len(lit)-1] == '\'') || (lit[0] == '"' && lit[len(lit)-1] == '"')) {
		if unquoted, err := strconv.Unquote(lit); err == nil {
			return unquoted
		}
		return lit[1 : len(lit)-1]
	}
	return lit
}
