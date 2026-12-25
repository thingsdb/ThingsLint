package lint

import "github.com/thingsdb/ThingsLint/internal/parser"

func checkBinOp(op, left, right string) (string, bool) {
	// Skip when either side is unknown or dynamic.
	if left == "" || right == "" || left == "any" || right == "any" {
		return "any", true
	}

	if members, ok := parser.UnwrapUnion(left); ok {
		for _, m := range members {
			if res, ok := checkBinOp(op, m, right); ok {
				return res, true
			}
		}
		return "", false
	}
	if members, ok := parser.UnwrapUnion(right); ok {
		for _, m := range members {
			if res, ok := checkBinOp(op, left, m); ok {
				return res, true
			}
		}
		return "", false
	}

	isNum := func(t string) bool { return t == "int" || t == "float" }
	isSet := func(t string) bool {
		base, _ := parser.SplitGeneric(t)
		return base == "set"
	}

	switch op {
	case "+":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }
		isStrOrBytes := func(t string) bool { return t == "str" || t == "bytes" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		if isStrOrBytes(left) && isStrOrBytes(right) {
			if left == "bytes" && right == "bytes" {
				return "bytes", true
			}
			// In ThingsDB, ti_raw_cat creates a TI_VAL_STR whenever either side is a str/name
			return "str", true
		}
		return "", false

	case "-":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		if isSet(left) && isSet(right) {
			return left, true
		}
		return "", false

	case "*":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		return "", false

	case "/":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isNumOrBool(left) && isNumOrBool(right) {
			return "float", true
		}
		return "", false

	case "%":
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }

		if isNumOrBool(left) && isNumOrBool(right) {
			return "int", true
		}
		return "", false

	case "|", "&", "^":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		if isSet(left) && isSet(right) {
			if left == right {
				return left, true
			}
			return "set", true
		}
		return "", false

	case "<<", ">>":
		isIntLike := func(t string) bool { return t == "int" || t == "bool" }

		if isIntLike(left) && isIntLike(right) {
			return "int", true
		}
		return "", false

	case "<=", "<", ">=", ">", "<=>":
		isNumOrBool := func(t string) bool { return isNum(t) || t == "bool" }
		isStrOrBytes := func(t string) bool { return t == "str" || t == "bytes" }
		isDateTime := func(t string) bool { return t == "datetime" || t == "timeval" }

		if isNumOrBool(left) && isNumOrBool(right) {
			return "bool", true
		}
		if isStrOrBytes(left) && isStrOrBytes(right) {
			return "bool", true
		}
		if isDateTime(left) && isDateTime(right) {
			return "bool", true
		}
		if isSet(left) && isSet(right) {
			return "bool", true
		}
		if left == "uuid" && right == "uuid" {
			return "bool", true
		}
		return "", false

	case "==", "!=", "&&", "||":
		return "bool", true
	}

	return "any", true
}
