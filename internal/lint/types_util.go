package lint

import (
	"fmt"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/internal/schema"
)

func substituteGeneric(recv, ret string) string {
	base, args := parser.SplitGeneric(recv)
	switch base {
	case "list":
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "T", args[0])
		}
	case "set":
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "T", args[0])
		}
	case "dict":
		if len(args) == 2 {
			if args[0] != "" {
				ret = replaceTypeParam(ret, "K", args[0])
			}
			if args[1] != "" {
				ret = replaceTypeParam(ret, "V", args[1])
			}
		}
	}
	return ret
}

// replaceTypeParam replaces whole-word type parameters like T, K, V in "V" or "(V | nil)".
func replaceTypeParam(typ, param, replacement string) string {
	if typ == param {
		return replacement
	}
	// Handle simple union/paren wrappers without mangling identifiers like "Value".
	var b strings.Builder
	for i := 0; i < len(typ); {
		if typ[i] == param[0] &&
			(i == 0 || !isIdentChar(typ[i-1])) &&
			(i+1 == len(typ) || !isIdentChar(typ[i+1])) {
			b.WriteString(replacement)
			i++
			continue
		}
		b.WriteByte(typ[i])
		i++
	}
	return b.String()
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func parseClosureSig(sig string) *schema.Callable {
	if sig == "closure" {
		return &schema.Callable{
			Returns: "any",
			Params: []schema.Param{
				{Name: "args", Type: "any", Optional: true, Variadic: true},
			},
		}
	}
	if !strings.HasPrefix(sig, "closure(") {
		return nil
	}
	rest := strings.TrimPrefix(sig, "closure(")
	paramStr, ret, ok := strings.Cut(rest, ")->")
	if !ok {
		return nil
	}
	var params []schema.Param
	if strings.TrimSpace(paramStr) != "" {
		for i, pt := range strings.Split(paramStr, ",") {
			params = append(params, schema.Param{
				Name: fmt.Sprintf("arg%d", i+1),
				Type: strings.TrimSpace(pt),
			})
		}
	}
	return &schema.Callable{
		Returns: ret,
		Params:  params,
	}
}

// parseInlineThingProp looks up prop in an inline thing shape like
// "{day: int, hour: int, year: int}".
func parseInlineThingProp(t, prop string) (string, bool) {
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return "", false
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if inner == "" {
		return "", false
	}
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		idx := strings.IndexByte(entry, ':')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(entry[:idx])
		val := strings.TrimSpace(entry[idx+1:])
		if key == prop {
			return val, true
		}
	}
	return "", false
}
