package lint

import (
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
