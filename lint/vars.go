package lint

import (
	"encoding/json"
	"strings"
)

func inferJSONType(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case bool:
		return "bool"
	case string:
		return "str"
	case json.Number:
		s := x.String()
		if !strings.ContainsAny(s, ".eE") {
			return "int"
		}
		return "float"
	case []any:
		if len(x) == 0 {
			return "list"
		}
		elem := inferJSONType(x[0])
		for _, item := range x[1:] {
			if inferJSONType(item) != elem {
				return "list"
			}
		}
		return "list<" + elem + ">"
	case map[string]any:
		return "thing"
	default:
		return "any"
	}
}
