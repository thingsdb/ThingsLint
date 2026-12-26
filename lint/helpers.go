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
	if lt := strings.IndexByte(t, '<'); lt >= 0 && strings.HasSuffix(t, ">") {
		prefix := t[:lt]
		inner := t[lt+1 : len(t)-1]
		return prefix + "<" + formatType(inner) + ">"
	}
	if members, ok := parser.UnwrapUnion(t); ok {
		out := make([]string, len(members))
		for i, m := range members {
			out[i] = formatType(m)
		}
		return "(" + strings.Join(out, " | ") + ")"
	}
	return t
}
