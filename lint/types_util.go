package lint

import (
	"errors"
	"fmt"
	"regexp/syntax"
	"strings"

	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func substituteGeneric(recv, ret string) string {
	base, args := parser.SplitGeneric(recv)
	switch {
	case base == "list":
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "T", args[0])
		} else {
			ret = replaceTypeParam(ret, "T", "any")
		}
	case base == "set":
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "T", args[0])
		} else {
			ret = replaceTypeParam(ret, "T", "any")
		}
	case base == "dict":
		if len(args) == 2 && args[0] != "" {
			ret = replaceTypeParam(ret, "K", args[0])
		} else {
			ret = replaceTypeParam(ret, "K", "any")
		}
		if len(args) == 2 && args[1] != "" {
			ret = replaceTypeParam(ret, "V", args[1])
		} else {
			ret = replaceTypeParam(ret, "V", "any")
		}
	case base == "thing" || isInlineThingType(recv):
		if len(args) == 1 && args[0] != "" {
			ret = replaceTypeParam(ret, "V", args[0])
		} else if vals := parseInlineThingValues(recv); len(vals) > 0 {
			vType := vals[0]
			if len(vals) > 1 {
				vType = "(" + strings.Join(vals, " | ") + ")"
			}
			ret = replaceTypeParam(ret, "V", vType)
		} else {
			ret = replaceTypeParam(ret, "V", "any")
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

func splitTopLevelCommas(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '{', '[', '<':
			depth++
		case ')', '}', ']', '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if last := strings.TrimSpace(s[start:]); last != "" {
		parts = append(parts, last)
	}
	return parts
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
		for i, pt := range splitTopLevelCommas(paramStr) {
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

// validateRegex checks a ThingsDB (PCRE2) regex pattern using Go's RE2 parser,
// skipping errors that are valid in PCRE2 but unsupported in RE2.
func validateRegex(pat string) error {
	_, err := syntax.Parse(pat, syntax.Perl)
	if err == nil {
		return nil
	}
	var synErr *syntax.Error
	if errors.As(err, &synErr) {
		switch synErr.Code {
		case syntax.ErrInvalidPerlOp:
			// RE2 rejects valid PCRE2 lookarounds (?=...), (?!...), (?<=...), (?<!...),
			// atomic groups (?>...), named/conditional groups, etc.
			return nil
		case syntax.ErrInvalidEscape:
			// Allow PCRE2 backreferences (\1..\9) and common PCRE2 escapes (\K, \R, \h, \v, \X).
			if looksLikePCRE2Escape(synErr.Expr) {
				return nil
			}
		case syntax.ErrInvalidRepeatOp:
			// RE2 rejects possessive quantifiers like *+, ++, ?+, {n,m}+.
			if strings.HasSuffix(synErr.Expr, "+") {
				return nil
			}
		}
	}
	return err
}

func looksLikePCRE2Escape(expr string) bool {
	if len(expr) < 2 || expr[0] != '\\' {
		return false
	}
	c := expr[1]
	if c >= '1' && c <= '9' {
		return true
	}
	switch c {
	case 'K', 'R', 'h', 'H', 'v', 'V', 'X', 'z', 'Z', 'G':
		return true
	}
	return false
}

func parseInlineThingValues(t string) []string {
	t = strings.TrimSpace(t)
	if len(t) >= 2 && t[0] == '(' && t[len(t)-1] == ')' {
		t = strings.TrimSpace(t[1 : len(t)-1])
	}
	if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
		return nil
	}
	inner := strings.TrimSpace(t[1 : len(t)-1])
	if inner == "" {
		return nil
	}
	var vals []string
	seen := make(map[string]bool)
	for _, entry := range parser.SplitOnTopLevel(inner, ',') {
		idx := strings.IndexByte(entry, ':')
		if idx < 0 {
			continue
		}
		val := strings.TrimSpace(entry[idx+1:])
		if val == "" || seen[val] {
			continue
		}
		seen[val] = true
		vals = append(vals, val)
	}
	return vals
}
