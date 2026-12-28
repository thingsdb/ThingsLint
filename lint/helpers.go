package lint

import (
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func isCustomType(ifaces *schema.Interfaces, name string) bool {
	if name == "" || name == "$root" || ifaces.Types == nil {
		return false
	}
	base, _ := parser.SplitGeneric(name)
	_, ok := ifaces.Types[base]
	return ok
}

func formatType(t string) string {
	t = strings.TrimSpace(t)
	if lt := strings.IndexByte(t, '<'); lt >= 0 && strings.HasSuffix(t, ">") {
		prefix := t[:lt]
		inner := t[lt+1 : len(t)-1]
		return prefix + "<" + formatType(inner) + ">"
	}
	if members, ok := parser.UnwrapUnion(t); ok {
		var out []string
		seen := make(map[string]bool, len(members))
		var add func(string)
		add = func(member string) {
			formatted := formatType(member)
			if formatted == "" {
				return
			}
			if nested, ok := parser.UnwrapUnion(formatted); ok {
				for _, n := range nested {
					add(n)
				}
				return
			}
			if !seen[formatted] {
				seen[formatted] = true
				out = append(out, formatted)
			}
		}
		for _, m := range members {
			add(m)
		}
		if len(out) == 0 {
			return ""
		}
		if len(out) == 1 {
			return out[0]
		}
		return "(" + strings.Join(out, " | ") + ")"
	}
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") && strings.Contains(t, "|") {
		inner := t[1 : len(t)-1]
		parts := strings.Split(inner, "|")
		first := strings.TrimSpace(parts[0])
		allSame := first != ""
		for _, p := range parts[1:] {
			if strings.TrimSpace(p) != first {
				allSame = false
				break
			}
		}
		if allSame {
			return formatType(first)
		}
	}
	return t
}
