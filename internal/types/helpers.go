package types

import "strings"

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
