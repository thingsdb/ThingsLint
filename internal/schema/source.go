// internal/schema/source.go
package schema

type Source struct {
	Name   string            // e.g. "query.ti", "procedure:add_one", "type:T.to_upper", "enum:E.set_color"
	Code   string            // raw ThingsDB code
	IsFile bool              // true for .ti files, false for procedures/methods
	Args   []string          // inferred parameter types for closures (e.g. tasks)
	Vars   map[string]string // initial variable (query vars etc.)
}
